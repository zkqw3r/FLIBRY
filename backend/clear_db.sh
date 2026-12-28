#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} != --confirm ]]; then
    echo "This clears all FLIBRY users, books, progress and cached data. Use --confirm to proceed." >&2
    exit 1
fi
if [[ -L storage || -L storage/books || ! -d storage/books ]]; then
    echo "Expected a local storage/books directory." >&2
    exit 1
fi
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U flibusta_user -d flibusta_db \
    -c "TRUNCATE TABLE users, books, user_books;"
docker compose exec -T redis redis-cli FLUSHDB
find storage/books -maxdepth 1 -type f \( -name '*.fb2' -o -name '*.epub' \) -delete
echo "FLIBRY data cleared."
