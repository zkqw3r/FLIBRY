package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zkqw3r/FLIBRY/internal/bookfiles"
	"github.com/zkqw3r/FLIBRY/internal/db"
	"github.com/zkqw3r/FLIBRY/internal/ebook"
	"github.com/zkqw3r/FLIBRY/internal/flibusta"
)

func int4(id int32) pgtype.Int4 { return pgtype.Int4{Int32: id, Valid: true} }

func bookID(c *gin.Context) (int32, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil || id <= 0 {
		c.AbortWithStatus(http.StatusBadRequest)
		return 0, false
	}
	return int32(id), true
}

func dbError(c *gin.Context, err error) {
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "23503") {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "Книга не найдена"})
		return
	}
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "База данных недоступна"})
}

func (h *Handlers) book(c *gin.Context) (db.GetBookByIDRow, bool) {
	id, ok := bookID(c)
	if !ok {
		return db.GetBookByIDRow{}, false
	}
	b, err := h.queries.GetBookByID(c.Request.Context(), id)
	if err != nil {
		dbError(c, err)
		return db.GetBookByIDRow{}, false
	}
	return b, true
}

func (h *Handlers) Search(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	userID := c.GetInt("user_id")
	page := "book_card.html"
	data := gin.H{"AccountID": userID}
	if c.Request.URL.Path == "/" {
		page = "index.html"
		if query == "" {
			c.HTML(http.StatusOK, page, data)
			return
		}
	}
	data["searched"] = true
	if n := utf8.RuneCountInString(query); n < 3 || n > 100 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		data["hint"] = "Введите от 3 до 100 символов"
		c.HTML(http.StatusOK, page, data)
		return
	}
	data["Query"] = query
	ctx := c.Request.Context()
	books, err := h.bookService.SearchBooks(ctx, query)
	if err != nil {
		// Avoid echoing transport errors, which can include URLs and search terms.
		status := http.StatusBadGateway
		message := "Поиск временно недоступен. Попробуйте позже."
		var upstream flibusta.CatalogStatus
		var network *url.Error
		var dbFailure *pgconn.PgError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			status, message = http.StatusGatewayTimeout, "Истекло время ожидания поиска. Попробуйте ещё раз."
		case errors.As(err, &dbFailure):
			status, message = http.StatusServiceUnavailable, "Не удалось выполнить запрос к базе книг."
		case errors.As(err, &upstream):
			message = "Каталог вернул HTTP " + strconv.Itoa(int(upstream)) + ". Попробуйте позже."
		case errors.As(err, &network):
			message = "Не удалось связаться с каталогом через Tor."
		case errors.Is(err, flibusta.ErrUnsupportedFormat):
			data["hint"] = "В каталоге есть совпадения, но для чтения нужны FB2 или EPUB."
			c.HTML(http.StatusOK, page, data)
			return
		case errors.Is(err, flibusta.ErrInvalidFeed):
			message = "Каталог ответил, но FLIBRY не смог прочитать список книг."
		}
		if c.GetHeader("HX-Request") == "true" {
			c.JSON(status, gin.H{"error": message})
			return
		}
		data["hint"] = message
		c.HTML(status, page, data)
		return
	}
	if len(books) == 0 {
		c.HTML(http.StatusOK, page, data)
		return
	}
	ids := make([]int32, len(books))
	for i, book := range books {
		ids[i] = book.ID
	}
	saved, err := h.queries.GetFavoriteIDs(ctx, db.GetFavoriteIDsParams{
		UserID: int4(int32(userID)), Candidates: ids,
	})
	if err != nil {
		dbError(c, err)
		return
	}
	favorites := make(map[int32]bool, len(saved))
	for _, id := range saved {
		if id.Valid {
			favorites[id.Int32] = true
		}
	}
	type card struct {
		db.SearchBooksRow
		Favorite  bool
		AccountID int
		Query     string
	}
	cards := make([]card, len(books))
	for i, book := range books {
		cards[i] = card{SearchBooksRow: book, Favorite: favorites[book.ID], AccountID: userID, Query: query}
	}
	data["books"] = cards
	c.HTML(http.StatusOK, page, data)
}

func (h *Handlers) Library(c *gin.Context) {
	page, ok := libraryPage(c.DefaultQuery("page", "1"))
	if !ok {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	userID := c.GetInt("user_id")
	books, err := h.queries.GetUserBooks(c.Request.Context(), db.GetUserBooksParams{
		UserID: int4(int32(userID)), Limit: libraryPageSize + 1, Offset: int32((page - 1) * libraryPageSize),
	})
	if err != nil {
		dbError(c, err)
		return
	}
	var next int
	if len(books) > libraryPageSize {
		books = books[:libraryPageSize]
		next = page + 1
	}
	c.HTML(http.StatusOK, "library.html", gin.H{
		"Books": books, "AccountID": userID, "Page": page, "Prev": page - 1, "Next": next,
	})
}

func (h *Handlers) ToggleLibrary(c *gin.Context) {
	id, ok := bookID(c)
	if !ok {
		return
	}
	// The UI sends the desired state. Old clients can still request a toggle.
	var favorite pgtype.Bool
	if raw, found := c.GetQuery("favorite"); found {
		state, err := strconv.ParseBool(raw)
		if err != nil {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		favorite = pgtype.Bool{Bool: state, Valid: true}
	}
	saved, err := h.queries.AddBookToUser(c.Request.Context(), db.AddBookToUserParams{
		UserID: int4(int32(c.GetInt("user_id"))), BookID: int4(id), IsFavorite: favorite,
	})
	if err != nil {
		dbError(c, err)
		return
	}
	query := strings.TrimSpace(c.PostForm("q"))
	if utf8.RuneCountInString(query) > 100 {
		query = ""
	}
	if wantsPage(c.Request) {
		target := "/library"
		if query != "" {
			target = "/?q=" + url.QueryEscape(query)
		} else if page, ok := libraryPage(c.PostForm("page")); ok && page > 1 {
			target = "/library?page=" + strconv.Itoa(page)
		}
		c.Redirect(http.StatusSeeOther, target)
		return
	}
	c.HTML(http.StatusOK, "library_button", gin.H{"ID": id, "Favorite": saved.IsFavorite.Bool, "AccountID": c.GetInt("user_id"), "Query": query})
}

func (h *Handlers) Reader(c *gin.Context) {
	id, ok := bookID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	book, err := h.queries.GetReaderBook(ctx, db.GetReaderBookParams{
		ID: id, UserID: int4(int32(c.GetInt("user_id"))),
	})
	if err != nil {
		dbError(c, err)
		return
	}
	file, err := h.bookService.BookFile(ctx, db.GetBookByIDRow{
		ID: book.ID, FlibustaID: book.FlibustaID, FilePath: book.FilePath,
	})
	if err != nil {
		c.HTML(http.StatusBadGateway, "reader.html", gin.H{"error": "Не удалось загрузить или прочитать книгу. Попробуйте позже."})
		return
	}
	chapter, err := strconv.Atoi(book.ReadingProgress.String)
	if err != nil || chapter < 1 || chapter > len(file.Structure.Chapters) {
		chapter = 1
	}
	c.HTML(http.StatusOK, "reader.html", gin.H{
		"AccountID": c.GetInt("user_id"), "bookID": book.ID, "book": book, "structure": file.Structure, "chapter": chapter,
	})
}

func (h *Handlers) SaveProgress(c *gin.Context) {
	id, ok := bookID(c)
	if !ok {
		return
	}
	if c.ContentType() != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	var p struct {
		Chapter int `json:"chapter"`
		Total   int `json:"total"`
	}
	dec := json.NewDecoder(c.Request.Body)
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.Chapter < 1 || p.Total < p.Chapter || p.Total > ebook.MaxChapters {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Неверный номер главы"})
		return
	}
	err := h.queries.UpdateReadingProgress(c.Request.Context(), db.UpdateReadingProgressParams{
		ReadingProgress: pgtype.Text{String: strconv.Itoa(p.Chapter), Valid: true},
		ProgressPercent: int4(int32(p.Chapter * 100 / p.Total)),
		UserID:          int4(int32(c.GetInt("user_id"))), BookID: int4(id),
	})
	if err != nil {
		dbError(c, err)
		return
	}
	c.Status(http.StatusOK)
}

func (h *Handlers) DownloadFile(c *gin.Context) {
	book, ok := h.book(c)
	if !ok {
		return
	}
	file, err := h.bookService.BookFile(c.Request.Context(), book)
	if err != nil {
		c.AbortWithStatus(http.StatusBadGateway)
		return
	}
	bookfiles.ServeDownload(c.Writer, c.Request, file.Path)
}

func (h *Handlers) DownloadEpubAPI(c *gin.Context) {
	book, ok := h.book(c)
	if !ok {
		return
	}
	path, err := h.bookService.EPUB(c.Request.Context(), book)
	if err != nil {
		c.AbortWithStatus(http.StatusBadGateway)
		return
	}
	bookfiles.ServeDownload(c.Writer, c.Request, path)
}

func (h *Handlers) GetCover(c *gin.Context) {
	data := h.bookService.Cover(c.Request.Context(), c.Param("flibustaID"))
	if mime := flibusta.CoverType(data); mime != "" {
		c.Data(http.StatusOK, mime, data)
		return
	}
	const placeholder = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 300"><rect width="200" height="300" fill="#181818"/></svg>`
	c.Data(http.StatusOK, "image/svg+xml", []byte(placeholder))
}

func (h *Handlers) GetCoverByID(c *gin.Context) {
	book, ok := h.book(c)
	if !ok {
		return
	}
	if !flibusta.ValidID(book.FlibustaID.String) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Redirect(http.StatusFound, "/cover/"+book.FlibustaID.String)
}
