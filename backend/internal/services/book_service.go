package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zkqw3r/FLIBRY/internal/bookfiles"
	"github.com/zkqw3r/FLIBRY/internal/cache"
	"github.com/zkqw3r/FLIBRY/internal/db"
	"github.com/zkqw3r/FLIBRY/internal/flibusta"
)

type BookService struct {
	queries    *db.Queries
	torClient  *http.Client
	baseURL    string
	redisCache *cache.RedisCache
	files      *bookfiles.Store
}

func NewBookService(queries *db.Queries, torClient *http.Client, baseURL, storagePath string, redisCache *cache.RedisCache) *BookService {
	return &BookService{
		queries: queries, torClient: torClient, baseURL: baseURL, redisCache: redisCache,
		files: bookfiles.New(storagePath, baseURL, torClient, redisCache),
	}
}

func (s *BookService) SearchBooks(ctx context.Context, query string) ([]db.SearchBooksRow, error) {
	query = strings.TrimSpace(query)
	key := "search:v3:" + strings.ToLower(query)
	var cached []db.SearchBooksRow
	if s.redisCache.Get(ctx, key, &cached) {
		return cached, nil
	}

	const resultLimit = 20
	literal := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(query)
	books, err := s.queries.SearchBooks(ctx, db.SearchBooksParams{
		Column1: pgtype.Text{String: literal, Valid: true}, Limit: resultLimit,
	})
	if err != nil {
		return nil, err
	}
	if len(books) >= 5 {
		s.redisCache.Set(ctx, key, books, time.Hour)
		return books, nil
	}

	searchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	feed, err := flibusta.SearchBooks(searchCtx, s.torClient, s.baseURL, query)
	if err != nil {
		if len(books) > 0 {
			return books, nil
		}
		return nil, err
	}
	seen := make(map[string]bool)
	for _, book := range books {
		seen[book.FlibustaID.String] = true
	}
	entries := feed.CatalogBooks(s.baseURL, seen, resultLimit-len(books))
	if len(books) == 0 && len(feed.Entries) > 0 && len(entries) == 0 {
		for _, entry := range feed.Entries {
			if entry.UnsupportedOnly(s.baseURL) {
				return nil, flibusta.ErrUnsupportedFormat
			}
		}
		return nil, flibusta.ErrInvalidFeed
	}
	if len(entries) != 0 {
		payload, err := json.Marshal(entries)
		if err != nil {
			return nil, err
		}
		rows, err := s.queries.UpsertCatalogBooks(searchCtx, payload)
		if err != nil {
			if len(books) > 0 {
				return books, nil
			}
			return nil, err
		}
		// PostgreSQL may return rows in a different order than the OPDS feed.
		byID := make(map[string]db.SearchBooksRow, len(rows))
		for _, row := range rows {
			byID[row.FlibustaID.String] = db.SearchBooksRow(row)
		}
		for _, entry := range entries {
			if book, ok := byID[entry.FlibustaID]; ok {
				books = append(books, book)
			}
		}
	}
	if len(books) > 0 {
		s.redisCache.Set(ctx, key, books, 2*time.Hour)
	}
	return books, nil
}

func (s *BookService) Cover(ctx context.Context, id string) []byte {
	if !flibusta.ValidID(id) {
		return nil
	}
	key := "cover:v2:" + id
	if data, ok := s.redisCache.GetBytes(ctx, key); ok && flibusta.CoverType(data) != "" {
		return data
	}
	cover, err := s.queries.GetCoverURL(ctx, pgtype.Text{String: id, Valid: true})
	if err != nil || !cover.Valid {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, err := flibusta.FetchCover(ctx, s.torClient, s.baseURL, cover.String)
	if err != nil {
		return nil
	}
	s.redisCache.SetBytes(ctx, key, data, 7*24*time.Hour)
	return data
}

func (s *BookService) BookFile(ctx context.Context, book db.GetBookByIDRow) (bookfiles.File, error) {
	if !book.FlibustaID.Valid {
		return bookfiles.File{}, errors.New("missing catalog ID")
	}
	file, err := s.files.Open(ctx, book.FlibustaID.String, book.FilePath.String)
	if err != nil {
		return bookfiles.File{}, err
	}
	if !book.FilePath.Valid || book.FilePath.String != file.Path {
		err = s.queries.UpdateBookFilePath(ctx, db.UpdateBookFilePathParams{
			ID: book.ID, FilePath: pgtype.Text{String: file.Path, Valid: true},
		})
	}
	return file, err
}

func (s *BookService) EPUB(ctx context.Context, book db.GetBookByIDRow) (string, error) {
	if !book.FlibustaID.Valid {
		return "", errors.New("missing catalog ID")
	}
	file, err := s.files.EPUB(ctx, book.FlibustaID.String)
	return file.Path, err
}
