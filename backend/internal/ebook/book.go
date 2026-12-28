// Package ebook extracts plain text in reading order. Archive entries are never
// written to disk. The download and the expanded text have separate budgets.
package ebook

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode"
)

const (
	MaxFileSize = 50 << 20
	MaxChapters = 10000
	maxExpanded = 64 << 20
	maxFiles    = 10000
)

type Chapter struct {
	Index   int    `json:"index"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

type Book struct {
	Chapters []Chapter `json:"chapters"`
}

func (b *Book) add(title, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if len(b.Chapters) >= MaxChapters {
		return errors.New("too many chapters")
	}
	n := len(b.Chapters) + 1
	title = shortTitle(title)
	if title == "" {
		title = fmt.Sprintf("Глава %d", n)
	}
	b.Chapters = append(b.Chapters, Chapter{Index: n, Title: title, Content: text})
	return nil
}

// Bound title memory even when a malformed file puts body text in a heading.
func shortTitle(raw string) string {
	var result []rune
	space := false
	for _, r := range raw {
		if unicode.IsSpace(r) {
			space = len(result) > 0
			continue
		}
		if space {
			result = append(result, ' ')
			space = false
		}
		if len(result) >= 100 {
			return string(result[:100]) + "…"
		}
		result = append(result, r)
	}
	return string(result)
}

func Parse(filename, format string) (*Book, error) {
	book, actual, err := ParseDownload(filename, format)
	if err == nil && actual != format {
		return nil, errors.New("book format does not match extension")
	}
	return book, err
}

// ParseDownload inspects the payload because a format-specific URL can
// redirect to a book in its original format. Parse before naming the file.
func ParseDownload(filename, requested string) (*Book, string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		return nil, "", errors.New("invalid book size or type")
	}
	var b Book
	format := ".fb2"
	a, err := openArchive(file, info.Size())
	switch {
	case errors.Is(err, zip.ErrFormat):
		err = b.parseFB2(file)
	case err != nil:
		return nil, "", err
	case a.files["META-INF/container.xml"] != nil:
		format, err = ".epub", b.epub(a)
	default:
		if name := a.fb2Name(); name != "" {
			var data []byte
			data, err = a.read(name, maxExpanded)
			if err == nil {
				err = b.parseFB2(bytes.NewReader(data))
			}
		} else if requested == ".epub" {
			// Preserve legacy HTML-only EPUB exports on the EPUB route.
			format, err = ".epub", b.epub(a)
		} else {
			return nil, "", errors.New("archive contains neither FB2 nor EPUB")
		}
	}
	if err != nil {
		return nil, "", err
	}
	if len(b.Chapters) == 0 {
		return nil, "", errors.New("book has no readable chapters")
	}
	return &b, format, nil
}

type archive struct {
	files     map[string]*zip.File
	remaining int64
}

func openArchive(file io.ReaderAt, size int64) (*archive, error) {
	z, err := zip.NewReader(file, size)
	if err != nil {
		return nil, err
	}
	if len(z.File) > maxFiles {
		return nil, errors.New("too many archive entries")
	}
	a := &archive{files: make(map[string]*zip.File), remaining: maxExpanded}
	for _, f := range z.File {
		a.files[path.Clean(f.Name)] = f
	}
	return a, nil
}

func (a *archive) read(name string, limit int64) ([]byte, error) {
	f := a.files[name]
	if f == nil {
		return nil, fmt.Errorf("archive entry missing: %s", name)
	}
	limit = min(limit, a.remaining)
	if f.UncompressedSize64 > uint64(limit) {
		return nil, errors.New("expanded book exceeds limit")
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("expanded book exceeds limit")
	}
	a.remaining -= int64(len(data))
	return data, nil
}
