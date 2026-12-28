package flibusta

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const catalog = "https://books.example"

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCatalogLinks(t *testing.T) {
	for href, want := range map[string]string{
		"/cover/15.jpg":                catalog + "/cover/15.jpg",
		"pic.jpg":                      catalog + "/pic.jpg",
		"https://books.example/x":      catalog + "/x",
		"https://elsewhere.example/x":  "",
		"//elsewhere.example/x":        "",
		"http://books.example/x":       "",
		"https://name@books.example/x": "",
		"https://books.example:8080/x": "",
		"":                             "",
	} {
		if got := CatalogURL(catalog, href); got != want {
			t.Errorf("%q => %q", href, got)
		}
	}
}

func TestOPDSSearch(t *testing.T) {
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("searchTerm") != "Лев & мир" {
			t.Error(req.URL)
		}
		body := `<feed><entry><link href="/b/42/fb2"/><link rel="http://opds-spec.org/image" href="/img/42"/></entry><entry><link href="https://books.example/b/43/epub"/></entry></feed>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	feed, err := SearchBooks(t.Context(), client, catalog, "Лев & мир")
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Entries) != 2 || feed.Entries[0].BookID(catalog) != "42" || feed.Entries[1].BookID(catalog) != "43" || feed.Entries[0].CoverURL(catalog) != catalog+"/img/42" {
		t.Fatal(feed)
	}
}

func TestRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() == nil {
			t.Fatal("request did not inherit cancellation")
		}
		return nil, r.Context().Err()
	})}
	_, err := SearchBooks(ctx, c, catalog, "query")
	if !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestCoverChecksBodyAndStatus(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n"
	for _, test := range []struct {
		status int
		body   string
		valid  bool
	}{
		{200, png, true}, {404, png, false}, {200, "<html>error</html>", false}, {200, png + strings.Repeat("a", maxCoverSize), false},
	} {
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: test.status, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader(test.body))}, nil
		})}
		got, err := FetchCover(t.Context(), client, catalog, "/image")
		if (err == nil) != test.valid || test.valid && CoverType(got) != "image/png" {
			t.Errorf("status=%d size=%d err=%v", test.status, len(test.body), err)
		}
	}
}

func TestCatalogBooks(t *testing.T) {
	entry := func(id, title, author, cover string) OPDSEntry {
		return OPDSEntry{
			Title: title, Authors: []OPDSAuthor{{Name: author}},
			Links: []OPDSLink{{Href: "/b/" + id + "/fb2"}, {Rel: "http://opds-spec.org/image", Href: cover}},
		}
	}
	long := strings.Repeat("ж", 501)
	feed := OPDSFeed{Entries: []OPDSEntry{
		entry("1", "Локальная", "", ""),
		entry("3", " ", "", ""),
		entry("3", long, "", ""),
		entry("3", " Первая ", " Автор ", "/image/3"),
		entry("3", "Дубликат", "", ""),
		entry("2", strings.Repeat("ж", 500), long, "/"+strings.Repeat("x", 1000)),
		entry("4", "Лишняя", "", ""),
	}}
	got := feed.CatalogBooks(catalog, map[string]bool{"1": true}, 2)
	if len(got) != 2 || got[0].Title != "Первая" || got[0].FlibustaID != "3" ||
		got[0].Author != "Автор" || got[0].CoverURL != catalog+"/image/3" ||
		got[1].FlibustaID != "2" || got[1].Author != "Unknown" || got[1].CoverURL != "" {
		t.Fatalf("unexpected import: %+v", got)
	}
	if len(feed.CatalogBooks(catalog, nil, 0)) != 0 {
		t.Fatal("limit ignored")
	}
}

func TestAtomBookLinks(t *testing.T) {
	for _, tc := range []struct{ id, link, want string }{
		{"tag:book:4242", "", "4242"},
		{"tag:book:42", "https://mirror.example/b/17/fb2", "42"},
		{"tag:book:42", "/b/33/epub", "33"},
		{"tag:author:42", "", ""},
		{"tag:book:55/other", "", ""},
		{"", "/opds/b/72/fb2", "72"},
		{"", "/opds/b/98", "98"},
		{catalog + "/b/79", "", "79"},
		{"", "/b/108?view=short", "108"},
		{"", "https://mirror.example/b/17/fb2", ""},
		{"", "/a/45", ""},
		{"", "/b/4%2F9", ""},
	} {
		entry := OPDSEntry{ID: tc.id, Links: []OPDSLink{{Href: tc.link}}}
		if got := entry.BookID(catalog); got != tc.want {
			t.Errorf("ID=%q link=%q got %q want %q", tc.id, tc.link, got, tc.want)
		}
	}
}

func TestCatalogErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{503, CatalogStatus(503)},
		{200, ErrInvalidFeed},
	} {
		client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("<html>error</html>"))}, nil
		})}
		_, err := SearchBooks(t.Context(), client, catalog, "Каштанка")
		if !errors.Is(err, tc.want) {
			t.Errorf("status=%d: got %v, want %v", tc.status, err, tc.want)
		}
	}
}

func TestOPDSGenericDownloadLinks(t *testing.T) {
	const rel = "http://opds-spec.org/acquisition/open-access"
	scan := OPDSEntry{
		ID: "tag:book:20340c76f75e3b44bdd0a288e4517659", Title: "Скан",
		Links: []OPDSLink{{Href: "/b/13/download", Type: "application/pdf; charset=binary", Rel: rel}, {Href: "/b/13", Rel: "alternate"}},
	}
	if !scan.UnsupportedOnly(catalog) {
		t.Fatal("PDF only")
	}
	text := OPDSEntry{
		ID: "tag:book:12", Title: "Каштанка", Links: []OPDSLink{
			{Href: "/b/25", Rel: "alternate"}, {Href: "/b/99/download", Type: "application/fb2+zip", Rel: rel},
		},
	}
	both := scan
	both.Links = append(both.Links, OPDSLink{Href: "/b/13/epub", Type: "application/epub+zip", Rel: rel})
	if both.UnsupportedOnly(catalog) {
		t.Fatal("also has EPUB")
	}
	feed := OPDSFeed{Entries: []OPDSEntry{scan, text, both}}
	got := feed.CatalogBooks(catalog, nil, 20)
	if len(got) != 2 || got[0].FlibustaID != "99" || got[1].FlibustaID != "13" {
		t.Fatalf("unexpected books: %+v", got)
	}
}
