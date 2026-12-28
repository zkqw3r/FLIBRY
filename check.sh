#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

umask 077
mkdir -p test-results
report=$(mktemp test-results/check-XXXXXXXX.log)
exec > >(tee "$report") 2>&1
printf 'Лог проверки — %s/%s\n' "$PWD" "$report"
./setup.sh
docker compose config --quiet
docker compose -f docker-compose.test.yml config --quiet

if command -v node >/dev/null; then
    for testfile in frontentd/tests/*.test.js; do
        node "$testfile"
    done
else
    echo "Node.js не найден, тесты интерфейса пропущены."
fi
docker info --format 'Docker {{.ServerVersion}}'

# Use a different project and a throwaway password. Only that project is removed.
(
    project="flibry-check-$(date +%s)-$$"
    DB_PASSWORD=$(openssl rand -hex 32)
    export DB_PASSWORD
    tests=(docker compose -p "$project" -f docker-compose.test.yml)
    trap '"${tests[@]}" down --volumes' EXIT
    echo "Проверяю backend и нагрузку на временной базе PostgreSQL."
    "${tests[@]}" up --build --abort-on-container-exit --exit-code-from tests
)
echo "Запускаю FLIBRY."
docker compose up --build -d --wait
docker compose ps
if command -v curl >/dev/null; then
    curl --noproxy '*' --fail --silent --show-error --max-time 5 http://127.0.0.1:8080/healthz
fi
echo "FLIBRY доступен по адресу http://localhost:8080"
