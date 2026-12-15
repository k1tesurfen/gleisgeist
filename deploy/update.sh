#!/bin/sh
# Update a server checkout to the latest main and rebuild with the git version.
# Run on the server from anywhere: deploy/update.sh
set -eu
cd "$(dirname "$0")/.."
git pull --ff-only
GLEISGEIST_VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
export GLEISGEIST_VERSION
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d --build
docker image prune -f >/dev/null
echo "deployed $GLEISGEIST_VERSION"
