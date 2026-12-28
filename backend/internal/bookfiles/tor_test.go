package bookfiles

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/zkqw3r/FLIBRY/internal/flibusta"
	"github.com/zkqw3r/FLIBRY/internal/torclient"
)

// This opt-in test only uses the configured onion catalog and Tor proxy.
// No application database, user credentials or pre-existing book files.
func TestLiveTor(t *testing.T) {
	if os.Getenv("FLIBRY_LIVE_TOR") != "1" {
		t.Skip("run ./check-tor.sh for the live catalog check")
	}
	base := strings.TrimRight(os.Getenv("FLIBUSTA_URL"), "/")
	origin, err := url.Parse(base)
	if err != nil || !strings.HasSuffix(origin.Hostname(), ".onion") || origin.User != nil ||
		origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || !torclient.SameOrigin(origin, origin) {
		t.Fatal("expected an onion catalog origin")
	}
	proxy := os.Getenv("TOR_PROXY")
	if proxy != "socks5h://tor:9050" && proxy != "socks5://tor:9050" {
		t.Fatal("expected the FLIBRY Tor service on port 9050")
	}
	tor, err := torclient.NewTorClient(proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer tor.CloseIdleConnections()
	// Keep three editions and their fallbacks under the live test deadline.
	client := &http.Client{Timeout: 42 * time.Second, CheckRedirect: tor.CheckRedirect}
	client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if !torclient.SameOrigin(origin, req.URL) {
			return nil, fmt.Errorf("unexpected catalog origin")
		}
		stage := "book"
		if req.URL.Path == "/opds/search" {
			stage = "OPDS"
		} else if strings.HasPrefix(req.URL.Path, "/b/") {
			stage += " " + filepath.Base(req.URL.Path)
		}
		start := time.Now()
		resp, err := tor.Transport.RoundTrip(req)
		elapsed := time.Since(start).Round(time.Millisecond)
		if err != nil {
			t.Logf("%s via Tor failed after %v: %v", stage, elapsed, err)
		} else {
			_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
			t.Logf("%s via Tor: HTTP %d, type %.70q, extension %.12q, size %d, headers in %v", stage, resp.StatusCode,
				resp.Header.Get("Content-Type"), filepath.Ext(params["filename"]), resp.ContentLength, elapsed)
		}
		return resp, err
	})
	store := New(t.TempDir(), base, client, nil)
	var feeds, downloads int
	for _, item := range []struct{ title, author, marker string }{
		{"Каштанка", "Чехов", "каштанк"},
		{"Шинель", "Гоголь", "акаки"},
		{"Муму", "Тургенев", "герасим"},
	} {
		t.Logf("Поиск «%s»", item.title)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		feed, err := flibusta.SearchBooks(ctx, client, base, item.title)
		cancel()
		if err != nil {
			t.Logf("OPDS search failed: %v", err)
			continue
		}
		feeds++
		books := feed.CatalogBooks(base, nil, 20)
		t.Logf("OPDS entries=%d, usable books=%d", len(feed.Entries), len(books))
		for _, book := range books {
			if !strings.EqualFold(book.Title, item.title) || !strings.Contains(book.Author, item.author) {
				continue
			}
			if downloads >= 3 {
				t.Fatal("none of the three matching editions could be read")
			}
			downloads++
			t.Logf("Скачиваю «%s», %s, ID=%s во временную папку", item.title, item.author, book.FlibustaID)
			for _, entry := range feed.Entries {
				if entry.BookID(base) != book.FlibustaID {
					continue
				}
				for _, link := range entry.Links[:min(16, len(entry.Links))] {
					if u, err := url.Parse(flibusta.CatalogURL(base, link.Href)); err == nil && strings.HasPrefix(u.Path, "/b/") {
						t.Logf("OPDS link %.85q, type %.60q", u.EscapedPath(), link.Type)
					}
				}
				break
			}
			f, err := store.Open(t.Context(), book.FlibustaID, "")
			if err != nil {
				t.Logf("download or parsing failed: %v", err)
				continue
			}
			info, err := os.Stat(f.Path)
			if err != nil {
				t.Fatal(err)
			}
			var chars int
			var matched bool
			for _, ch := range f.Structure.Chapters {
				chars += utf8.RuneCountInString(ch.Content)
				matched = matched || strings.Contains(strings.ToLower(ch.Content), item.marker)
			}
			if !matched || chars < 500 {
				t.Logf("unexpected book content, characters=%d", chars)
				continue
			}
			name := checkDownload(t, f.Path)
			t.Logf("TOR_OK «%s» %s, %d bytes, %d chapters, %d characters, HTTP attachment verified", item.title, name, info.Size(), len(f.Structure.Chapters), chars)
			return
		}
	}
	if feeds == 0 {
		t.Fatal("no OPDS response could be read from Tor")
	}
	if downloads > 0 {
		t.Fatalf("OPDS answered, but no matching edition could be read (%d tried)", downloads)
	}
	t.Fatal("OPDS answered, but no matching public-domain title and author were found")
}
