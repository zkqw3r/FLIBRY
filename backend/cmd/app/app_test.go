package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/zkqw3r/FLIBRY/internal/config"
	"github.com/zkqw3r/FLIBRY/internal/db"
	"github.com/zkqw3r/FLIBRY/internal/services"
)

func testConfig() *config.Config {
	return &config.Config{
		SessionSecret: strings.Repeat("x", 64),
		TemplatesPath: "../../../frontentd/templates",
		PublicURL:     "http://localhost:8080",
	}
}

func TestPrivateRoutes(t *testing.T) {
	handler := router(testConfig(), &Handlers{})
	for _, path := range []string{"/search?q=abc", "/cover/42", "/cover-by-id/1", "/reader/1", "/download/1", "/profile", "/library", "/api/books/1/epub"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 401 {
			t.Errorf("%s returned %d", path, rec.Code)
		}
	}
}

type catalogTransport struct{ downloads int }

func (catalog *catalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	switch req.URL.Path {
	case "/opds/search":
		body = `<feed><entry><title>Тестовая книга</title><link href="/b/42/fb2"/></entry></feed>`
		switch req.URL.Query().Get("searchTerm") {
		case "offline":
			return nil, errors.New("catalog transport unavailable")
		case "empty":
			body = "<feed/>"
		case "pdfonly":
			body = `<feed><entry><title>Скан</title><link href="/b/241/download" type="application/pdf"/></entry></feed>`
		case "unsupported":
			body = `<feed><entry><id>tag:author:8</id><title>Автор</title></entry></feed>`
		case "multi":
			body = `<feed>
				<entry><title>Первая</title><id>tag:book:900</id></entry>
				<entry><title>Вторая</title><link href="/b/100/fb2"/></entry>
				<entry><title>Повтор</title><link href="/b/900/epub"/></entry>
			</feed>`
		}
	case "/b/42/fb2":
		catalog.downloads++
		body = `<FictionBook><body><section><p>Раз</p></section><section><p>Два</p></section></body></FictionBook>`
	default:
		return nil, fmt.Errorf("unexpected path %q", req.URL.Path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type testMailbox struct {
	token  string
	failed bool
}

func (m *testMailbox) SendVerificationEmail(_ context.Context, _ string, token string) error {
	if m.failed {
		return errors.New("delivery unavailable")
	}
	m.token = token
	return nil
}

func testSchema(t *testing.T) string {
	t.Helper()
	var ddl strings.Builder
	for _, name := range []string{"001_init.sql", "002_library_index.sql"} {
		part, err := os.ReadFile(filepath.Join("../../db/migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		ddl.Write(part)
		ddl.WriteByte('\n')
	}
	return ddl.String()
}

// Use a temporary schema inside a transaction. No existing FLIBRY tables,
// external catalog, email account or Redis instance are needed.
func TestReaderFlow(t *testing.T) {
	dsn := os.Getenv("FLIBRY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set FLIBRY_TEST_DATABASE_URL to run with PostgreSQL")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "CREATE SCHEMA flibry_test; SET LOCAL search_path TO flibry_test; "+testSchema(t)); err != nil {
		t.Fatal(err)
	}

	q := db.New(tx)
	dir := t.TempDir()
	catalog := &catalogTransport{}
	h := &Handlers{queries: q, userService: services.NewUserService(q, nil),
		bookService: services.NewBookService(q, &http.Client{Transport: catalog}, "https://books.example", dir, nil)}
	handler := router(testConfig(), h)
	var session *http.Cookie
	var pageAccount string
	var browserForm bool
	var htmx bool
	do := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if htmx {
			req.Header.Set("HX-Request", "true")
		}
		if pageAccount != "" {
			req.Header.Set("X-Flibry-Account", pageAccount)
		}
		if browserForm {
			req.Header.Set("Accept", "text/html")
		}
		if session != nil {
			req.AddCookie(session)
		}
		if strings.HasPrefix(body, "{") {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, path, rec.Code, want)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == "flibusta_session" {
				if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
					t.Fatal("session cookie missing flags")
				}
				session = c
				if c.MaxAge < 0 {
					session = nil
				}
			}
		}
		return rec.Body.String()
	}
	signup := func(name string) {
		t.Helper()
		form := url.Values{"username": {name}, "email": {name + "@example.org"}, "password": {"some long passphrase"}}.Encode()
		if !strings.Contains(do("POST", "/register", form, 200), `"verification_required":false`) {
			t.Fatal("expected local registration")
		}
		do("POST", "/login", form, 200)
		if session == nil {
			t.Fatal("no session")
		}
	}
	signup("alice")
	if !strings.Contains(do("GET", "/search?q=empty", "", 200), "Ничего не найдено") {
		t.Fatal("empty catalog result should be displayed")
	}
	htmx = true
	if body := do("GET", "/search?q=pdfonly", "", 200); !strings.Contains(body, "FB2 или EPUB") || strings.Contains(body, "/reader/") {
		t.Fatal("expected a format hint for PDF-only results")
	}
	if body := do("GET", "/search?q=unsupported", "", 502); !strings.Contains(body, "прочитать список книг") || !strings.Contains(body, `"error"`) {
		t.Fatal("missing invalid catalog message")
	}
	if body := do("GET", "/search?q=offline", "", 502); !strings.Contains(body, "через Tor") || strings.Contains(body, "offline") {
		t.Fatal("incorrect or unsafe catalog error")
	}
	htmx = false
	if !strings.Contains(do("GET", "/search?q=book", "", 200), "/reader/1") {
		t.Fatal("missing search result")
	}
	results := do("GET", "/search?q=multi", "", 200)
	if strings.Count(results, `class="book-card"`) != 2 || !strings.Contains(results, "Первая") ||
		strings.Index(results, "Первая") >= strings.Index(results, "Вторая") || strings.Contains(results, "Повтор") {
		t.Fatal("duplicate book or incorrect catalog order")
	}
	if !strings.Contains(do("GET", "/reader/1", "", 200), `data-start="1"`) {
		t.Fatal("a new book did not start at chapter one")
	}
	do("GET", "/download/1", "", 200)
	if catalog.downloads != 1 {
		t.Error("download was not reused")
	}
	if err := os.Remove(filepath.Join(dir, "42.fb2")); err != nil {
		t.Fatal(err)
	}
	do("GET", "/reader/1", "", 200)
	if catalog.downloads != 2 {
		t.Error("missing file was not replaced")
	}

	const progress = "/api/library/1/progress"
	const toggle = "/api/library/1/toggle"
	do("POST", progress, `{"chapter":3,"total":2}`, 400)
	do("POST", progress, `{"chapter":2,"total":2}`, 200)
	if strings.Contains(do("GET", "/library", "", 200), "Тестовая книга") {
		t.Fatal("reading added a favorite")
	}
	for range 2 {
		do("POST", toggle+"?favorite=true", "", 200)
	}
	if !strings.Contains(do("GET", "/library", "", 200), "100%") {
		t.Fatal("progress not displayed")
	}
	if !strings.Contains(do("GET", "/search?q=book", "", 200), "/api/library/1/toggle?favorite=false") {
		t.Fatal("search lost the favorite")
	}
	do("POST", toggle+"?favorite=false", "", 200)
	if !strings.Contains(do("GET", "/reader/1", "", 200), `data-start="2"`) {
		t.Fatal("progress lost")
	}
	do("POST", toggle+"?favorite=true", "", 200)
	do("POST", "/logout", "", 200)
	do("GET", "/library", "", 401)
	signup("bob")
	if !strings.Contains(do("GET", "/search?q=book", "", 200), "/api/library/1/toggle?favorite=true") {
		t.Fatal("favorite leaked between users")
	}
	// The first user's old tab must not update the second user's state.
	pageAccount = "1"
	do("POST", progress, `{"chapter":2,"total":2}`, 409)
	do("POST", toggle+"?favorite=true", "", 409)
	pageAccount = ""
	do("POST", "/logout", "account=1", 409)
	if !strings.Contains(do("GET", "/reader/1", "", 200), `data-start="1"`) {
		t.Fatal("chapter leaked between users")
	}
	do("GET", "/reader/4294967297", "", 400)
	do("GET", "/reader/999", "", 404)

	browserForm = true
	if page := do("GET", "/?q=book", "", 200); !strings.Contains(page, "/reader/1") || !strings.Contains(page, "search-form") {
		t.Fatal("missing full search page")
	}
	do("POST", toggle+"?favorite=true", "account=2&q=book", 303)
	if !strings.Contains(do("GET", "/library", "", 200), "Тестовая книга") {
		t.Fatal("HTML favorite was not saved")
	}
	do("GET", "/library?page=0", "", 400)
	do("GET", "/library?page=2147483648", "", 400)
	if _, err := tx.Exec(ctx, `
		WITH added AS (
			INSERT INTO books (title, flibusta_id)
			SELECT 'Extra ' || n, 'extra-' || n FROM generate_series(1, $1::integer) AS series(n)
			RETURNING id
		)
		INSERT INTO user_books (user_id, book_id, is_favorite)
		SELECT 2, id, true FROM added`, libraryPageSize); err != nil {
		t.Fatal(err)
	}
	firstPage := do("GET", "/library", "", 200)
	lastPage := do("GET", "/library?page=2", "", 200)
	if strings.Count(firstPage, `class="book-card"`) != libraryPageSize || !strings.Contains(firstPage, `rel="next"`) ||
		strings.Contains(firstPage, `id="book-1"`) || strings.Count(lastPage, `class="book-card"`) != 1 ||
		!strings.Contains(lastPage, `id="book-1"`) || !strings.Contains(lastPage, `src="/cover/42"`) || strings.Contains(lastPage, `rel="next"`) {
		t.Fatal("unexpected library pagination or cover link")
	}
	do("POST", toggle+"?favorite=false", "account=2&page=1", 303)
	if strings.Contains(do("GET", "/library", "", 200), `rel="next"`) {
		t.Fatal("empty final page still linked")
	}
	do("POST", "/logout", "account=2", 303)
	if !strings.Contains(do("POST", "/login", "username=bob&password=incorrect", 401), "Неверное имя") {
		t.Fatal("missing HTML error")
	}
	do("POST", "/login", "username=bob&password=some+long+passphrase", 303)
	browserForm = false

	mailbox := &testMailbox{failed: true}
	h.userService = services.NewUserService(q, mailbox)
	form := url.Values{"username": {"verified"}, "email": {"verify@example.org"}, "password": {"new user password"}}.Encode()
	do("POST", "/register", form, 502)
	do("POST", "/login", form, 401)
	mailbox.failed = false
	do("POST", "/register", form, 200)
	if len(mailbox.token) != 64 {
		t.Fatal("verification email not sent")
	}
	user, err := q.GetUserByUsername(ctx, "verified")
	if err != nil || !user.VerificationToken.Valid || user.VerificationToken.String == mailbox.token {
		t.Fatal("invalid persisted token")
	}
	if _, err := tx.Exec(ctx, "UPDATE users SET created_at=NOW()-INTERVAL '25 hours' WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	do("POST", "/verify", "token="+mailbox.token, 400)
	do("POST", "/register", form, 200)
	do("GET", "/verify?token="+mailbox.token, "", 200)
	do("POST", "/login", form, 401)
	do("POST", "/verify", "token="+mailbox.token, 303)
	do("POST", "/verify", "token="+mailbox.token, 400)
	do("POST", "/login", form, 200)
}
