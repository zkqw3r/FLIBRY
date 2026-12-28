-- name: CreateUser :one
INSERT INTO users (
    username, email, password_hash, verification_token, is_verified
) VALUES (
    $1, $2, $3, $4, $5
)
ON CONFLICT (username) DO UPDATE
SET verification_token = EXCLUDED.verification_token,
    is_verified = EXCLUDED.is_verified,
    created_at = NOW()
WHERE users.is_verified IS FALSE
  AND users.email = EXCLUDED.email
  AND users.password_hash = EXCLUDED.password_hash
RETURNING *;

-- name: GetUserByUsername :one
SELECT * FROM users
WHERE username = $1
LIMIT 1;

-- name: GetUserByID :one
SELECT id, username, is_verified, created_at FROM users
WHERE id = $1
LIMIT 1;

-- name: VerifyUser :one
UPDATE users
SET is_verified = true, verification_token = NULL
WHERE verification_token = $1
  AND is_verified IS FALSE
  AND created_at >= NOW() - INTERVAL '24 hours'
RETURNING *;
