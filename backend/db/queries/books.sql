-- name: GetCoverURL :one
SELECT cover_url FROM books
WHERE flibusta_id = $1
LIMIT 1;

-- name: GetBookByID :one
SELECT id, flibusta_id, file_path FROM books
WHERE id = $1
LIMIT 1;

-- name: GetReaderBook :one
SELECT b.id, b.title, b.author, b.flibusta_id, b.file_path, ub.reading_progress
FROM books b
LEFT JOIN user_books ub ON ub.book_id = b.id AND ub.user_id = $2
WHERE b.id = $1
LIMIT 1;

-- name: UpsertCatalogBooks :many
INSERT INTO books (title, author, flibusta_id, cover_url, description)
SELECT item->>'title', item->>'author', item->>'flibusta_id',
       item->>'cover_url', item->>'description'
FROM jsonb_array_elements(sqlc.arg('entries')::jsonb) AS incoming(item)
ORDER BY item->>'flibusta_id'
ON CONFLICT (flibusta_id) DO UPDATE
SET title = EXCLUDED.title,
    author = EXCLUDED.author,
    cover_url = COALESCE(EXCLUDED.cover_url, books.cover_url),
    description = EXCLUDED.description
RETURNING id, title, author, flibusta_id;

-- name: UpdateBookFilePath :exec
UPDATE books
SET file_path = $1
WHERE id = $2;

-- name: SearchBooks :many
SELECT id, title, author, flibusta_id FROM books
WHERE title ILIKE '%' || $1 || '%'
   OR author ILIKE '%' || $1 || '%'
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: ListBooks :many
SELECT * FROM books
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;
