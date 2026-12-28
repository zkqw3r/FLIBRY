// Package bookfiles owns the on-disk files shared by the reader and downloads.
package bookfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/zkqw3r/FLIBRY/internal/ebook"
	"github.com/zkqw3r/FLIBRY/internal/flibusta"
	"golang.org/x/sync/singleflight"
)

type Cache interface {
	Get(context.Context, string, any) bool
	Set(context.Context, string, any, time.Duration) error
}

type File struct {
	Path      string
	Structure *ebook.Book
}

type Store struct {
	dir        string
	baseURL    string
	client     *http.Client
	cache      Cache
	requests   singleflight.Group
	parseSlots chan struct{}
	downloads  chan struct{}
}

func New(dir, baseURL string, client *http.Client, cache Cache) *Store {
	return &Store{
		dir: dir, baseURL: baseURL, client: client, cache: cache,
		parseSlots: make(chan struct{}, 2), downloads: make(chan struct{}, 8),
	}
}

var errBusy = errors.New("too many book downloads")

// Open prefers files already on disk, including downloads completed after
// their requesting browser closed. A database path is only a format hint.
func (s *Store) Open(ctx context.Context, id, preferred string) (File, error) {
	if !flibusta.ValidID(id) {
		return File{}, errors.New("invalid catalog ID")
	}
	first, second := ".fb2", ".epub"
	epubPath := filepath.Join(s.dir, id+".epub")
	if info, err := os.Lstat(epubPath); err == nil && info.Mode().IsRegular() {
		_, fb2Err := os.Lstat(filepath.Join(s.dir, id+".fb2"))
		if preferred == epubPath || os.IsNotExist(fb2Err) {
			first, second = second, first
		}
	}
	// Leave time to send the result before the server's write deadline.
	ctx, cancel := context.WithTimeout(ctx, 390*time.Second)
	defer cancel()
	var failures []error
	for _, ext := range []string{first, second, ".download"} {
		file, err := s.load(ctx, id, ext)
		if err == nil || ctx.Err() != nil || errors.Is(err, errBusy) {
			return file, err
		}
		failures = append(failures, fmt.Errorf("%s: %w", ext, err))
	}
	return File{}, errors.Join(failures...)
}

func (s *Store) EPUB(ctx context.Context, id string) (File, error) {
	if !flibusta.ValidID(id) {
		return File{}, errors.New("invalid catalog ID")
	}
	file, err := s.load(ctx, id, ".epub")
	if err == nil && filepath.Ext(file.Path) != ".epub" {
		return File{}, errors.New("catalog did not return EPUB")
	}
	return file, err
}

func (s *Store) load(ctx context.Context, id, ext string) (File, error) {
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	path := filepath.Join(s.dir, id+ext)
	// Every waiter owns its own cancellation. The shared operation is bounded
	// independently of the first request and can populate the local file cache.
	result := s.requests.DoChan(path, func() (any, error) {
		work, cancel := context.WithTimeout(context.Background(), 195*time.Second)
		defer cancel()
		// The generic acquisition route never names a local file.
		if ext != ".download" {
			if file, ok := s.local(work, path); ok {
				return file, nil
			}
		}
		return s.download(work, id, ext)
	})
	select {
	case <-ctx.Done():
		return File{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return File{}, r.Err
		}
		return r.Val.(File), nil
	}
}

func (s *Store) local(ctx context.Context, path string) (File, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > ebook.MaxFileSize {
		return File{}, false
	}
	key := structureKey(path, info)
	var cached ebook.Book
	if s.cache != nil && s.cache.Get(ctx, key, &cached) && len(cached.Chapters) > 0 {
		return File{path, &cached}, true
	}
	ext := filepath.Ext(path)
	parsed, format, err := s.parse(ctx, path, ext)
	if err != nil || ext != format {
		return File{}, false
	}
	s.remember(ctx, key, parsed)
	return File{path, parsed}, true
}

func structureKey(path string, info os.FileInfo) string {
	return fmt.Sprintf("structure:v3:%s:%d:%d", path, info.Size(), info.ModTime().UnixNano())
}

func (s *Store) remember(ctx context.Context, key string, book *ebook.Book) {
	if s.cache != nil {
		s.cache.Set(ctx, key, book, 24*time.Hour)
	}
}

func (s *Store) parse(ctx context.Context, path, ext string) (*ebook.Book, string, error) {
	select {
	case s.parseSlots <- struct{}{}:
		defer func() { <-s.parseSlots }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	return ebook.ParseDownload(path, ext)
}

func (s *Store) download(ctx context.Context, id, ext string) (File, error) {
	select {
	case s.downloads <- struct{}{}:
		defer func() { <-s.downloads }()
	default:
		return File{}, errBusy
	}
	url := fmt.Sprintf("%s/b/%s/%s", s.baseURL, id, ext[1:])
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return File{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return File{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > ebook.MaxFileSize {
		return File{}, errors.New("book unavailable or too large")
	}
	if err := os.MkdirAll(s.dir, 0750); err != nil {
		return File{}, err
	}
	tmp, err := os.CreateTemp(s.dir, ".book-*")
	if err != nil {
		return File{}, err
	}
	defer os.Remove(tmp.Name())
	n, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, ebook.MaxFileSize+1))
	closeErr := tmp.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return File{}, err
	}
	if n > ebook.MaxFileSize {
		return File{}, errors.New("book exceeds size limit")
	}
	parsed, format, err := s.parse(ctx, tmp.Name(), ext)
	if err != nil {
		return File{}, err
	}
	path := filepath.Join(s.dir, id+format)
	// A redirected EPUB request must not replace an already readable FB2.
	if format != ext {
		if file, ok := s.local(ctx, path); ok {
			return file, nil
		}
	}
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return File{}, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return File{}, err
	}
	s.remember(ctx, structureKey(path, info), parsed)
	return File{path, parsed}, nil
}
