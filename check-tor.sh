#!/usr/bin/env bash
# Run a cache-free catalog check on the running FLIBRY network.
set -euo pipefail
cd "$(dirname "$0")"
if [[ $# -gt 1 || ( $# -eq 1 && "$1" != "--rebuild" ) ]]; then
    echo "Usage: ./check-tor.sh [--rebuild]" >&2
    exit 2
fi
umask 077
mkdir -p test-results
report=$(mktemp test-results/tor-XXXXXXXX.log)
exec > >(tee "$report") 2>&1
printf 'Лог проверки — %s/%s\n' "$PWD" "$report"
if [[ ${1:-} == "--rebuild" ]]; then
    echo "Обновляю только backend. Tor и база продолжат работать."
    docker compose up -d --wait --no-deps --build backend
fi
docker compose ps -a tor backend
tor_id=$(docker compose ps -aq tor)
if [[ -z "$tor_id" ]]; then
    echo "Контейнер Tor не создан. Сначала запусти docker compose up -d."
    exit 1
fi
since=$(docker inspect -f '{{.State.StartedAt}}' "$tor_id")
# Keep the latest bootstrap state and problem categories. Don't print bridge addresses.
docker compose logs --no-color --since "$since" tor | awk '
    match($0, /Bootstrapped [0-9]+%/) {boot=substr($0,RSTART,RLENGTH)}
    /Problem bootstrapping/ {problems++}
    /[Tt]ransport.*(failed|exited|not found|terminated)|[Ll]yrebird.*(exit|failed)/ {transport++}
    /[Cc]onnection refused/ {refused++}
    /[Tt]imed out|[Tt]imeout/ {timeouts++}
    /clock skew|Clock skew/ {clock++}
    END {
      print "Tor", (boot ? boot : "bootstrap status unavailable")
      printf "bootstrap warnings=%d, transport failures=%d, refused=%d, timeouts=%d, clock warnings=%d\n",problems,transport,refused,timeouts,clock
    }'
if [[ $(docker inspect -f '{{.State.Status}}' "$tor_id") != running ]]; then
    echo "Tor не запущен."
    exit 1
fi
TOR_PROXY=$(docker compose exec -T backend sh -c 'printf "%s" "$TOR_PROXY"')
FLIBUSTA_URL=$(docker compose exec -T backend sh -c 'printf "%s" "$FLIBUSTA_URL"')
export TOR_PROXY FLIBUSTA_URL
echo "Проверяю OPDS и скачивание через Tor. Первая компиляция может занять минуту."
docker compose -f docker-compose.yml -f - run --rm -T --no-deps --build torcheck <<'COMPOSE'
services:
  torcheck:
    build:
      context: .
      dockerfile: backend/Dockerfile
      target: dependencies
    working_dir: /src/backend
    volumes:
      - ./backend:/src/backend:ro
    environment:
      - TOR_PROXY
      - FLIBUSTA_URL
      - FLIBRY_LIVE_TOR=1
    command: ["go", "test", "-count=1", "-v", "-timeout=9m", "-run", "^TestLiveTor", "./internal/bookfiles"]
COMPOSE
