package flibusta

import (
	"strings"
	"unicode/utf8"
)

// CatalogBook contains the fields accepted by the catalog import query.
type CatalogBook struct {
	Title       string `json:"title"`
	Author      string `json:"author"`
	FlibustaID  string `json:"flibusta_id"`
	CoverURL    string `json:"cover_url,omitempty"`
	Description string `json:"description"`
}

// CatalogBooks keeps the feed order. A single upsert cannot update the same ID twice.
func (feed *OPDSFeed) CatalogBooks(base string, seen map[string]bool, limit int) []CatalogBook {
	if seen == nil {
		seen = make(map[string]bool)
	}
	var books []CatalogBook
	for _, entry := range feed.Entries {
		if len(books) >= limit {
			break
		}
		id := entry.BookID(base)
		title := strings.TrimSpace(entry.Title)
		if id == "" || seen[id] || title == "" || utf8.RuneCountInString(title) > 500 || entry.UnsupportedOnly(base) {
			continue
		}
		seen[id] = true
		var author string
		if len(entry.Authors) > 0 {
			author = strings.TrimSpace(entry.Authors[0].Name)
		}
		if author == "" || utf8.RuneCountInString(author) > 500 {
			author = "Unknown"
		}
		cover := entry.CoverURL(base)
		if len(cover) > 1000 {
			cover = ""
		}
		books = append(books, CatalogBook{
			Title: title, Author: author, FlibustaID: id, CoverURL: cover, Description: entry.Content,
		})
	}
	return books
}
