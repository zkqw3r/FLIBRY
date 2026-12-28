-- name: AddBookToUser :one
INSERT INTO user_books (
    user_id,
    book_id,
    is_favorite
) VALUES (
    $1, $2, COALESCE(sqlc.narg('is_favorite')::boolean, TRUE)
)
ON CONFLICT (user_id, book_id)
DO UPDATE SET is_favorite = COALESCE(
    sqlc.narg('is_favorite')::boolean,
    NOT COALESCE(user_books.is_favorite, FALSE)
)
RETURNING *;

-- name: UpdateReadingProgress :exec
INSERT INTO user_books (
    reading_progress, progress_percent, user_id, book_id, is_favorite, last_read_at
) VALUES ($1, $2, $3, $4, FALSE, NOW())
ON CONFLICT (user_id, book_id) DO UPDATE
SET reading_progress = EXCLUDED.reading_progress,
    progress_percent = EXCLUDED.progress_percent,
    last_read_at = NOW();

-- name: GetFavoriteIDs :many
SELECT book_id FROM user_books
WHERE user_id = $1 AND is_favorite IS TRUE
  AND book_id = ANY(sqlc.arg('candidates')::integer[]);

-- name: GetUserBooks :many
SELECT b.id, b.title, b.author, b.flibusta_id, ub.progress_percent
FROM user_books ub
JOIN books b ON b.id = ub.book_id
WHERE ub.user_id = $1 AND ub.is_favorite IS TRUE
ORDER BY ub.last_read_at DESC NULLS LAST, ub.book_id DESC
LIMIT $2 OFFSET $3;

-- name: RemoveBookFromUser :exec
DELETE FROM user_books
WHERE user_id = $1 AND book_id = $2;
