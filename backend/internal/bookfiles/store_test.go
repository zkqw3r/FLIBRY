package bookfiles

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func response(data string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}
}
func fb2(content string) string {
	return "<FictionBook><body><p>" + content + "</p></body></FictionBook>"
}

func TestClosingFirstReaderDoesNotCancelSharedDownload(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-release:
			return response(fb2("готово")), nil
		}
	})}
	store := New(t.TempDir(), "https://books.example", client, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	first, leave := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := store.Open(first, "42", ""); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	leave()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("caller got %v", err)
		}
	case <-ctx.Done():
		close(release)
		t.Fatal("caller did not return after cancel")
	}
	close(release)
	file, err := store.Open(ctx, "42", "")
	if err != nil || file.Structure.Chapters[0].Content != "готово" || calls.Load() != 1 {
		t.Fatalf("file=%+v err=%v requests=%d", file, err, calls.Load())
	}
}

type memoryCache map[string][]byte

func (c memoryCache) Get(_ context.Context, key string, value any) bool {
	return json.Unmarshal(c[key], value) == nil
}
func (c memoryCache) Set(_ context.Context, key string, value any, _ time.Duration) error {
	data, err := json.Marshal(value)
	c[key] = data
	return err
}

func TestReplacedAndDamagedFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "7.fb2")
	var calls atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return response(fb2("исправлено")), nil
	})}
	store := New(dir, "https://books.example", client, memoryCache{})
	for _, step := range []struct{ data, want string }{
		{fb2("старое"), "старое"},
		{fb2("новое издание"), "новое издание"},
		{"<html>unavailable</html>", "исправлено"},
	} {
		if err := os.WriteFile(path, []byte(step.data), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := store.Open(t.Context(), "7", "/foreign/7.fb2")
		if err != nil || file.Path != path || file.Structure.Chapters[0].Content != step.want {
			t.Fatalf("unexpected file %v, %v", file, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("unexpected downloads: %d", calls.Load())
	}
}

func TestFallbackAndDirectEPUBReuseTheSameFile(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	chapter, err := w.Create("first.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(chapter, "<p>First</p>"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.URL.Path == "/b/7/epub" {
			return response(buf.String()), nil
		}
		return response("<html>error</html>"), nil
	})}
	dir := t.TempDir()
	store := New(dir, "https://books.example", client, nil)
	file, err := store.Open(t.Context(), "7", "")
	if err != nil || filepath.Ext(file.Path) != ".epub" {
		t.Fatalf("%v %v", file, err)
	}
	if _, err := store.EPUB(t.Context(), "7"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(t.Context(), "7", ""); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected requests: %d", calls.Load())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "7.epub" {
		t.Fatalf("leftovers: %v %v", entries, err)
	}
}

func TestConcurrentOpen(t *testing.T) {
	const readers, repeats = 32, 50
	content := strings.Repeat("Глава. ", 2500) + "Конец."
	body := fb2(content)
	var requests atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		return response(body), nil
	})}
	store := New(t.TempDir(), "https://books.example", client, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	start := make(chan struct{})
	done := make(chan error, readers)
	for range readers {
		go func() {
			<-start
			for range repeats {
				file, err := store.Open(ctx, "1", "")
				if err != nil {
					done <- err
					return
				}
				if file.Structure == nil || len(file.Structure.Chapters) != 1 || file.Structure.Chapters[0].Content != content {
					done <- errors.New("incomplete book")
					return
				}
			}
			done <- nil
		}()
	}
	began := time.Now()
	close(start)
	for range readers {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("made %d downloads, want exactly 1", requests.Load())
	}
	t.Logf("%d readers, %d opens, %d bytes, %d download, %v", readers, readers*repeats, len(body), requests.Load(), time.Since(began))
}

func TestCatalogReturnsOriginalFormat(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("book.FB2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, fb2("Герасим")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		route string
		want  int
	}{{"epub", 2}, {"download", 3}} {
		t.Run(tc.route, func(t *testing.T) {
			var calls atomic.Int32
			client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.URL.Path == "/b/7/"+tc.route {
					return response(buf.String()), nil
				}
				return nil, io.EOF
			})}
			dir := t.TempDir()
			store := New(dir, "https://books.example", client, nil)
			for range 2 {
				file, err := store.Open(t.Context(), "7", "")
				if err != nil || file.Path != filepath.Join(dir, "7.fb2") || file.Structure.Chapters[0].Content != "Герасим" {
					t.Fatalf("unexpected file %v, %v", file, err)
				}
			}
			if int(calls.Load()) != tc.want {
				t.Fatalf("got %d requests, want %d", calls.Load(), tc.want)
			}
			if _, err := store.EPUB(t.Context(), "7"); err == nil {
				t.Fatal("returned original FB2 from EPUB-only API")
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 || files[0].Name() != "7.fb2" {
				t.Fatalf("leftovers: %v %v", files, err)
			}
		})
	}
}

func TestCorruptDownloadIsNotPublished(t *testing.T) {
	dir := t.TempDir()
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return response("<html>error</html>"), nil
	})}
	if _, err := New(dir, "https://books.example", client, nil).Open(t.Context(), "18", ""); err == nil {
		t.Fatal("published error page as a book")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatalf("unexpected files: %v %v", files, err)
	}
}

func TestEPUBMismatchKeepsCachedFB2(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "45.fb2")
	if err := os.WriteFile(path, []byte(fb2("оригинал")), 0600); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return response(fb2("другое издание")), nil
	})}
	store := New(dir, "https://books.example", client, nil)
	if _, err := store.EPUB(t.Context(), "45"); err == nil {
		t.Fatal("expected an EPUB format error")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != fb2("оригинал") {
		t.Fatal("failed EPUB download replaced the cached FB2")
	}
}
