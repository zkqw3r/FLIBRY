# FLIBRY — Private Flibusta OPDS Reader

<p align="center">
  <img src="https://img.shields.io/badge/Go_1.23+-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Gin-0088CC?style=for-the-badge&logo=go&logoColor=white" alt="Gin" />
  <img src="https://img.shields.io/badge/PostgreSQL_16-336791?style=for-the-badge&logo=postgresql&logoColor=white" alt="PostgreSQL" />
  <img src="https://img.shields.io/badge/Redis-DC382D?style=for-the-badge&logo=redis&logoColor=white" alt="Redis" />
  <img src="https://img.shields.io/badge/Tor_Network-7D4698?style=for-the-badge&logo=tor-project&logoColor=white" alt="Tor" />
  <img src="https://img.shields.io/badge/HTMX-336699?style=for-the-badge&logo=htmx&logoColor=white" alt="HTMX" />
  <img src="https://img.shields.io/badge/Docker-2496ED?style=for-the-badge&logo=docker&logoColor=white" alt="Docker" />
  <img src="https://img.shields.io/badge/PWA-5A0FC8?style=for-the-badge&logo=pwa&logoColor=white" alt="PWA" />
</p>

<div align="center">
  <img src="demonstration.gif" width="80%"></img>
  <p><i>Demonstration of application interface</i></p>
</div>

---

## Features

- **Built-in Tor Proxy Integration** — Routes requests via Tor + Lyrebird (obfs4) to access `.onion` OPDS catalogs without external VPNs or proxy setups.
- **Redis In-Memory Caching** — Caches OPDS search results, cover image binaries, and parsed book structures to eliminate Tor network latency and reduce CPU overhead.
- **Web Reader** — Custom FB2 and EPUB parser extracting chapters and formatting text for in-browser reading.
- **HTMX-Driven UI** — Fast, server-side rendered dynamic interface without heavy client-side JavaScript frameworks.
- **Personal Library & Progress Tracking** — Enables users to bookmark books and track reading progress (chapter position and percentage).
- **Authentication & Verification** — Argon2id password hashing with optional Gmail OAuth email verification.
- **Concurrency & File Safety** — Utilizes Go `singleflight` to prevent duplicate concurrent downloads and atomic file operations to prevent file corruption.
- **Progressive Web App (PWA)** — Installable on desktop and mobile platforms with full offline service worker support.

---

## Technical Stack

### Backend

| Technology            | Role                                               |
| :-------------------- | :------------------------------------------------- |
| **Go 1.23+**          | Application runtime, HTTP routes, OPDS parsing     |
| **Gin**               | Web framework and routing middleware               |
| **sqlc**              | Type-safe SQL code generation                      |
| **pgx/v5**            | PostgreSQL driver and connection pooling           |
| **go-redis/v9**       | Redis client for search, cover, and structure cache|
| **golang.org/x/sync** | `singleflight` request deduplication               |
| **Gmail API / OAuth** | Email verification service                         |

### Frontend

| Technology       | Role                                              |
| :--------------- | :------------------------------------------------ |
| **HTML5 & CSS3** | Custom responsive Glassmorphism design            |
| **HTMX**         | Dynamic AJAX interactions and HTML fragment swap  |
| **Vanilla JS**   | Reader UI state management (font adjustment)      |
| **PWA Manifest** | Web app installation manifest & Service Worker    |

### Infrastructure

| Technology           | Role                                           |
| :------------------- | :--------------------------------------------- |
| **PostgreSQL 16**    | Relational storage for users, library & state  |
| **Redis 7**          | In-memory key-value caching layer              |
| **Docker & Compose** | Multi-container environment orchestration      |
| **Tor + Lyrebird**   | SOCKS5 proxy routing requests to `.onion` URLs |

---

## System Architecture

```text
┌──────────────┐         HTTP / HTMX        ┌──────────────────┐
│              │◄──────────────────────────►│                  │
│   Browser    │                            │   Go Server      │
│   (Client)   │         Media (FB2)        │   (Gin)          │
│              │◄───────────────────────────┤   :8080          │
└──────────────┘                            └──┬───┬───┬───┬───┘
                                               │   │   │   │
             ┌─────────────────────────────────┘   │   │   └──────────────────────┐
             │ Google API                          │   │ SQL (sqlc + pgx)     │ Cache (go-redis)
             ▼                                     │   ▼                      ▼
┌──────────────┐                                   │┌──────────────────┐  ┌──────────────────┐
│              │                                   ││                  │  │                  │
│  Gmail API   │                                   ││   PostgreSQL     │  │     Redis 7      │
│ (Auth/Verify)│                                   ││   :5432          │  │     :6379        │
│              │                                   ││                  │  │                  │
└──────────────┘                                   │└──────────────────┘  └──────────────────┘
                                                   │
                                                   │ SOCKS5 (x/net/proxy)
                                                   ▼
                                          ┌──────────────────┐
                                          │                  │
                                          │   Tor Proxy      │
                                          │   (obfs4)        │
                                          │   :9050          │
                                          └──┬───────────────┘
                                             │
                                             │ .onion routing
                                             ▼
                                          ┌──────────────────┐
                                          │                  │
                                          │  Flibusta OPDS   │
                                          │                  │
                                          └──────────────────┘
```

---

## Redis Caching Implementation

To minimize latency caused by onion routing and eliminate repetitive CPU-heavy parsing, an in-memory **Redis 7** cache is integrated into the service layer:

1. **OPDS Search Results (`search:<query>`)**
   - *Problem*: Queries to the Flibusta OPDS catalog over Tor require 5–30 seconds to complete.
   - *Solution*: Search responses are cached with a TTL of 1–2 hours. Subsequent identical queries return in sub-millisecond time.

2. **Parsed Book Structure (`structure:<filePath>`)**
   - *Problem*: Extracting FB2/EPUB archives, parsing XML/HTML markup, and building section trees on every page load consumes unnecessary CPU cycles.
   - *Solution*: The serialized `BookStructure` object is stored in Redis with a 24-hour TTL.

3. **Cover Image Data (`cover:<flibustaID>`)**
   - *Problem*: Fetching individual book covers over Tor delays rendering catalog card grids.
   - *Solution*: Cover binary data and Content-Type headers are cached in Redis with a 7-day TTL.

4. **Fault Tolerance & Fallback**
   - Redis initialization errors do not stop application startup. If Redis is offline, the service logs a warning and falls back to querying PostgreSQL and Tor directly.

---

## Installation & Deployment

### Prerequisites

- **Docker** and **Docker Compose**
- Google Cloud Platform OAuth 2.0 Credentials (`credentials.json`) for email functionality

### Step 1: Clone Repository

```bash
git clone https://github.com/zkqw3r/FLIBRY.git
cd FLIBRY
```

### Step 2: Environment Configuration

1. Copy `.env.example` to `.env` and set environment variables.
2. Place `credentials.json` in the root directory for Gmail API verification.

### Step 3: Run Containers

```bash
docker-compose up --build -d
```

### Service Access Points

| Service      | Endpoint              |
| :----------- | :-------------------- |
| **Web Interface** | http://localhost:8080 |
| **PostgreSQL**    | `localhost:5432`      |
| **Redis**         | `localhost:6379`      |

---

## Directory Structure

```text
FLIBRY/
├── backend/
│   ├── cmd/
│   │   └── app/
│   │       └── main.go              # Application entrypoint and HTTP routes
│   ├── db/
│   │   ├── migrations/              # Database migration SQL files
│   │   └── queries/                 # SQL queries for sqlc code generation
│   ├── internal/
│   │   ├── cache/                   # Redis caching layer wrapper
│   │   ├── config/                  # Configuration loader
│   │   ├── db/                      # Generated sqlc DB interfaces
│   │   ├── flibusta/                # OPDS XML parser
│   │   ├── services/                # Business logic (Book, User, Email)
│   │   └── torclient/               # SOCKS5 HTTP client wrapper
│   └── sqlc.yaml                    # sqlc tool configuration
├── frontend/
│   ├── static/
│   │   └── css/                     # Application styling
│   ├── templates/                   # Go HTML templates & HTMX partials
│   ├── manifest.json                # PWA manifest
│   └── sw.js                        # Service Worker
├── storage/
│   └── books/                       # Local book storage directory
├── tor/
│   ├── Dockerfile                   # Tor proxy container image definition
│   └── torrc                        # Tor daemon configuration
├── docker-compose.yml               # Docker Compose orchestration
└── README.md
```

<div align="center">
  <sub>Made with ❤️ by <b>zkqw3r</b></sub>
</div>
