# FLIBRY

FLIBRY is a self-hosted web reader for the Flibusta OPDS catalog. Its Go backend fetches search results, covers and books through Tor. You can read FB2 and EPUB files in the browser or download a copy for offline reading.

The interface is in Russian. Readers on the same server share a catalog and local book files. Each account keeps its own favorites and reading progress.


![FLIBRY search results and book reader](demonstration.gif)

## Quick start

You need Docker with Compose 2.20 or later and OpenSSL. Run these commands from the project root in a Unix shell.

```sh
./setup.sh
docker compose up --build -d --wait
docker compose ps
```

[setup.sh](setup.sh) creates a private `.env` with a database password, a session key and the current user's UID and GID. It leaves an existing `.env` unchanged. The default configuration publishes only the web server at [http://localhost:8080](http://localhost:8080).

1. [Register an account](http://localhost:8080/register) with a unique username and email address. The default setup activates the account immediately and sends no email.
2. [Sign in](http://localhost:8080/login) with your username and password. Search for `Каштанка` and choose an edition by `Чехов Антон Павлович`.
3. Select **Читать** to open the reader, **В библиотеку** to save a favorite or **Скачать** to download the book.

The first search may take longer while Tor connects. [GET /healthz](http://localhost:8080/healthz) returns `ok` when the HTTP server can reach PostgreSQL. To check the external catalog and download a book through Tor, run [the live catalog test](#live-catalog-test).

## Reading and downloads

The reader resumes at the last saved chapter, even if you remove the book from favorites. Progress is based on the chapter number, so opening chapter 2 of 5 shows 40%. The browser remembers the font size for each book.

| Format | Reader behavior | Download |
| --- | --- | --- |
| FB2 | Extracts text and headings from the XML body | `book.fb2` |
| Compressed FB2 | Reads the FB2 entry inside the ZIP archive | `book.fb2.zip` |
| EPUB | Follows the chapter order in the EPUB package when available | `book.epub` |

The web reader displays plain text and loads all chapters when a book opens. It requires JavaScript and a running server. For offline use, open the downloaded file in a compatible reader. FLIBRY skips catalog entries that offer only PDF or DjVu.

## Architecture

Docker Compose runs four services on a private network. The browser connects to the Go server on port 8080. Only the backend needs access to PostgreSQL, Redis and the Tor proxy.

| Component | Responsibility |
| --- | --- |
| Go, Gin and HTML templates | Serve pages, handle sessions and coordinate catalog requests |
| HTMX and JavaScript | Update search results and favorites, navigate chapters and save progress |
| PostgreSQL 16, pgx and sqlc | Store accounts, book metadata, favorites and reading progress |
| Redis 7 | Cache search results, cover images and parsed chapters |
| Tor and Lyrebird | Route requests to the onion catalog through SOCKS5 using obfs4 bridges |
| Local file storage | Keep validated book files in [storage/books](storage/books) for reuse |

### Search

FLIBRY accepts queries of 3 to 100 characters and returns up to 20 results. It checks Redis first, then searches local titles and authors in PostgreSQL. With fewer than five local matches, it queries the OPDS catalog through Tor and merges results by catalog ID. If the catalog is unavailable, search still returns local matches.

Catalog links and redirects must stay on the configured origin. The search timeout is 30 seconds. If the connection closes before the response starts, the client can retry the request up to three times within that limit.

### File handling

The reader and download handler reuse the same file. On the first request, FLIBRY tries FB2, then EPUB, then the original file from the catalog. A redirect can return a different format, so FLIBRY checks the contents before assigning an extension.

Concurrent requests for the same book and format share a download. FLIBRY writes to a temporary file and renames it after parsing succeeds. The download limit is 50 MiB, with a separate 64 MiB limit on the combined archive entries read during parsing.

### Data and privacy

Back up the PostgreSQL volume `postgres_data` and the host directory `storage/books` to preserve accounts, reading progress and downloaded files. Redis is optional. It caches search results for one or two hours, parsed chapters for one day and covers for seven days.

Tor handles catalog traffic. The browser loads HTMX directly from jsDelivr with an integrity check. If the script is unavailable, sign-in, registration, search and favorites still work through standard HTML forms. Optional email verification uses the Gmail API.

## Configuration

Compose reads settings from the root `.env`. See [.env.example](.env.example) for a template and [docker-compose.yml](docker-compose.yml) for internal addresses and volume mounts.

| Variable | Purpose | Default setup |
| --- | --- | --- |
| `DB_PASSWORD` | Password for the PostgreSQL role | Generated on first setup |
| `SESSION_SECRET` | Key for signing session cookies | Generated on first setup |
| `PUBLIC_URL` | Browser-facing origin for verification links and cookie settings | `http://localhost:8080` |
| `EMAIL_VERIFICATION` | Require confirmation before a new account can sign in | `false` |
| `APP_UID`, `APP_GID` | User and group that write to `storage/books` | IDs of the user running `setup.sh` |

FLIBRY hashes passwords with Argon2id and signs session cookies with `SESSION_SECRET`. Changing this key signs everyone out. Keep `.env`, `credentials.json` and `token.json` out of version control and shared archives.

For an existing PostgreSQL volume, `DB_PASSWORD` must match the database role's password. Editing `.env` alone does not change the password stored in PostgreSQL.

### Optional email verification

Place the Gmail OAuth client configuration in `credentials.json` and an authorized token with the Gmail send scope in `token.json` at the project root. Include a refresh token for continued delivery after the access token expires. The [Gmail override](docker-compose.gmail.yml) mounts both files read-only and enables verification.

```sh
docker compose -f docker-compose.yml -f docker-compose.gmail.yml up --build -d --wait
```

Use both Compose files for subsequent deployments in this mode. If you use a reverse proxy, set `PUBLIC_URL` to the external HTTPS origin without a path and forward the original `Host` header.

Verification links expire after 24 hours. Open the link and submit the confirmation form. To request a replacement for a pending account, register again with the same username, email address and password.

## Operations

Run these commands from the project root for the default local installation.

| Task | Command |
| --- | --- |
| Inspect service status | `docker compose ps` |
| Inspect startup errors | `docker compose logs --tail=80 backend postgres` |
| Rebuild only the backend while dependencies are running | `docker compose up -d --wait --no-deps --build backend` |
| Stop the services and keep the data | `docker compose stop` |
| Resume stopped services | `docker compose start` |

PostgreSQL applies the [schema migrations](backend/db/migrations) when it initializes a new volume. If your installation predates the favorites index, apply only the second migration to the running database.

```sh
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U flibusta_user -d flibusta_db < backend/db/migrations/002_library_index.sql
```

## Testing

### Local test suite

The [test script](check.sh) requires Bash and uses Node.js for the frontend tests when available.

```sh
./check.sh
```

The script validates the Compose files and runs `go vet`, Go tests with the race detector and an HTTP workload. Database tests use a temporary PostgreSQL instance. The script removes the test project and, if all checks pass, starts the application with the default Compose configuration. Logs go to `test-results/check-*.log`.

The [HTTP workload](backend/cmd/app/load_test.go) uses 10,000 synthetic books and 1,000 favorites. Eight clients issue 640 requests across search, library, reading and progress updates. The report shows requests per second, median latency and 95th percentile latency for each route. The workload excludes Redis, Tor and Gmail.

To run the backend checks without restarting the application, run the following commands after `./setup.sh`. This is also the preferred option when the Gmail override is active.

```sh
docker compose -f docker-compose.test.yml up --build --abort-on-container-exit --exit-code-from tests
docker compose -f docker-compose.test.yml down
```

Run the frontend tests separately with `node --test frontentd/tests/*.test.js`.

### Live catalog test

With the application running, use [check-tor.sh](check-tor.sh) to test the configured catalog independently of local files, accounts, PostgreSQL and Redis.

```sh
./check-tor.sh
```

The test uses the Go source in the working tree. In the default setup, `./check-tor.sh --rebuild` also rebuilds the backend before testing. Both modes save a log in `test-results/tor-*.log`.

| Log entry | Meaning |
| --- | --- |
| `Bootstrapped 100%` | Tor finished connecting to the network. |
| `OPDS entries` and `usable books` | The first count includes all records in the feed. The second counts books eligible for import. |
| `TOR_OK` | The test downloaded a public-domain story, checked its text and verified the name, media type and bytes returned by the HTTP handler. |

The test downloads to a temporary directory. To verify the browser download separately, select **Скачать** in the reader and open the saved file.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The backend fails to start | Read the backend and PostgreSQL logs. Check the credentials in the root `.env` against the existing database. |
| The server is healthy but a search fails | Run `./check-tor.sh`. A successful health check covers the server and database only. |
| The catalog request ends with `EOF` | The connection closed early. Check the Tor bootstrap status and retry the live test after the connection stabilizes. |
| A book appears in search but fails to open | Try another edition. Check that the backend can write to `storage/books` and that the file fits the size limits. |
| No confirmation email arrives | Check whether the [Gmail override](#optional-email-verification) is active. With verification enabled, repeat the pending registration to request a new link. |

## Development

The [Go module](backend/go.mod) requires Go 1.25.7 or later. The [Docker build](backend/Dockerfile) uses Go 1.26. To run the server directly, prepare a local PostgreSQL database with the project schema and a Tor SOCKS5 proxy. The default Compose network keeps their ports internal.

Copy [backend/.env.example](backend/.env.example) to `backend/.env` and set the service addresses, database credentials and a random session key of at least 32 bytes. Start the server from the backend directory.

```sh
cd backend
go run ./cmd/app
```

From `backend`, run `go vet ./...` and `go test -race ./...`. To include the PostgreSQL integration test, set `FLIBRY_TEST_DATABASE_URL` to a disposable database where the test role can create schemas. To run the workload directly, use `FLIBRY_LOAD=1 go test -count=1 -v -run '^TestLoad$' ./cmd/app` with the same database setting.

After editing SQL queries, run `sqlc generate` from [backend/db](backend/db) to regenerate the Go accessors.

### Source layout

| Path | Contents |
| --- | --- |
| [backend/cmd/app](backend/cmd/app) | Routes, handlers, sessions and integration tests |
| [backend/internal/services](backend/internal/services) | Registration, email delivery, search and caching |
| [backend/internal/flibusta](backend/internal/flibusta) and [backend/internal/torclient](backend/internal/torclient) | OPDS parsing, covers and Tor transport |
| [backend/internal/bookfiles](backend/internal/bookfiles) and [backend/internal/ebook](backend/internal/ebook) | File storage, downloads and chapter extraction |
| [backend/db](backend/db) and [backend/internal/db](backend/internal/db) | Migrations, queries and generated Go code |
| [frontentd](frontentd) | Templates, styles, JavaScript and frontend tests |
| [tor](tor) | Proxy image and bridge configuration |
