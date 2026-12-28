#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ -e .env ] || [ -L .env ]; then
    echo "Keeping existing .env"
    exit 0
fi
umask 077
db_password=$(openssl rand -hex 32)
session_secret=$(openssl rand -hex 32)
set -C
cat >.env <<EOF_ENV
DB_PASSWORD=$db_password
SESSION_SECRET=$session_secret
PUBLIC_URL=http://localhost:8080
EMAIL_VERIFICATION=false
APP_UID=$(id -u)
APP_GID=$(id -g)
EOF_ENV
echo "Created .env"
