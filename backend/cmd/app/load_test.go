package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zkqw3r/FLIBRY/internal/db"
	"github.com/zkqw3r/FLIBRY/internal/services"
)

// Each pool connection uses the same disposable schema. Concurrent requests
// cannot share the single transaction used by TestReaderFlow.
func loadDatabase(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	schema := fmt.Sprintf("flibry_load_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg.MaxConns = 8
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, testSchema(t)); err != nil {
		t.Fatal(err)
	}
	return pool
}

// The only HTTP target is this test's local server. No Redis, Tor or Gmail.
func TestLoad(t *testing.T) {
	if os.Getenv("FLIBRY_LOAD") != "1" {
		t.Skip("set FLIBRY_LOAD=1 to run the HTTP workload")
	}
	dsn := os.Getenv("FLIBRY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("FLIBRY_TEST_DATABASE_URL must point to a test database")
	}
	pool := loadDatabase(t, dsn)
	dir := t.TempDir()
	path := filepath.Join(dir, "1.fb2")
	if err := os.WriteFile(path, []byte("<FictionBook><body><p>Fixture text</p></body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	h := &Handlers{queries: q, pingDB: pool.Ping, userService: services.NewUserService(q, nil),
		bookService: services.NewBookService(q, &http.Client{Transport: &catalogTransport{}}, "https://books.example", dir, nil)}
	server := httptest.NewServer(router(testConfig(), h))
	defer server.Close()
	client := server.Client()
	client.Timeout = 10 * time.Second
	client.Jar, _ = cookiejar.New(nil)
	form := url.Values{"username": {"load-reader"}, "email": {"load@example.org"}, "password": {"local test password"}}
	for _, endpoint := range []string{"/register", "/login"} {
		resp, err := client.PostForm(server.URL+endpoint, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s returned %d", endpoint, resp.StatusCode)
		}
	}
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO books (title, author, flibusta_id)
		SELECT 'Fixture ' || n, 'Author ' || n, n::text FROM generate_series(1,10000) AS series(n);
		INSERT INTO user_books (user_id,book_id,is_favorite)
		SELECT 1, id, true FROM books WHERE id <= 1000;
		ANALYZE books;
		ANALYZE user_books;`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE books SET file_path=$1 WHERE id=1", path); err != nil {
		t.Fatal(err)
	}
	t.Log("10000 books, 1000 favorites, 1 signed-in account, Redis disabled")
	for _, tc := range []struct {
		path, body, marker string
		count              int
	}{
		{"/search?q=fixture", "", `class="book-card"`, 20},
		{"/library", "", `class="book-card"`, libraryPageSize},
		{"/reader/1", "", "Fixture text", 1},
		{"/api/library/1/progress", `{"chapter":1,"total":1}`, "", 0},
	} {
		t.Run(tc.path, func(t *testing.T) {
			runWorkload(t, func() error {
				var resp *http.Response
				var err error
				if tc.body == "" {
					resp, err = client.Get(server.URL + tc.path)
				} else {
					resp, err = client.Post(server.URL+tc.path, "application/json", strings.NewReader(tc.body))
				}
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				if err != nil {
					return err
				}
				if resp.StatusCode != http.StatusOK {
					return fmt.Errorf("HTTP %d", resp.StatusCode)
				}
				if tc.marker != "" && bytes.Count(body, []byte(tc.marker)) != tc.count {
					return fmt.Errorf("expected %d occurrences of %q", tc.count, tc.marker)
				}
				return nil
			})
		})
	}
	var percent int
	if err := pool.QueryRow(ctx, "SELECT progress_percent FROM user_books WHERE user_id=1 AND book_id=1 AND is_favorite").Scan(&percent); err != nil || percent != 100 {
		t.Fatalf("progress after concurrent writes: %d (%v)", percent, err)
	}
}

func runWorkload(t *testing.T, request func() error) {
	t.Helper()
	const workers, requests = 8, 20
	latencies := make([]time.Duration, workers*requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			<-start
			for i := range requests {
				began := time.Now()
				if err := request(); err != nil {
					t.Error(err)
					return
				}
				latencies[worker*requests+i] = time.Since(began)
			}
		})
	}
	began := time.Now()
	close(start)
	wg.Wait()
	elapsed := time.Since(began)
	if t.Failed() {
		return
	}
	slices.Sort(latencies)
	n := len(latencies)
	t.Logf("%d clients, %d requests, %.1f req/s, p50=%v, p95=%v",
		workers, n, float64(n)/elapsed.Seconds(), latencies[n/2-1], latencies[95*n/100-1])
}
