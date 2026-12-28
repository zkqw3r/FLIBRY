-- Match the filter and ordering of the personal library, including unread books.
CREATE INDEX IF NOT EXISTS user_books_favorites_by_read
ON user_books (user_id, last_read_at DESC NULLS LAST, book_id DESC)
WHERE is_favorite IS TRUE;
