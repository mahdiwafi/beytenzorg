#!/usr/bin/env bash
# Run the store contract against a real Postgres (D115).
#
# The suite is skipped in a normal `go test ./...` because it needs a database.
# This script boots a throwaway Postgres in Docker, points the contract at it,
# and removes the container afterwards. Point TEST_DATABASE_URL at your own
# scratch database instead if you prefer: it is NEVER run against production,
# and the contract only inserts rows with unique ids, so it does not clean up
# after itself.
set -euo pipefail

CONTAINER=btz-contract-pg
PORT="${BTZ_CONTRACT_PORT:-55432}"
IMAGE=postgres:16-alpine

cleanup() {
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker info >/dev/null 2>&1 || {
  echo "docker is not running — start Docker Desktop, or set TEST_DATABASE_URL yourself:" >&2
  echo "  TEST_DATABASE_URL=postgres://user:pass@host:5432/scratch go test ./internal/platform/store/" >&2
  exit 1
}

cleanup
docker run -d --name "$CONTAINER" \
  -e POSTGRES_PASSWORD=contract -e POSTGRES_DB=beytenzorg_contract \
  -p "127.0.0.1:${PORT}:5432" "$IMAGE" >/dev/null

# Wait for the server, not just the port: the first connection can arrive before
# the init scripts have finished. If it never answers, say so and stop — running
# the suite against a half-started server would look like a contract failure.
ready=0
for _ in $(seq 1 60); do
  if docker exec "$CONTAINER" pg_isready -U postgres -d beytenzorg_contract >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 1
done
if [ "$ready" -ne 1 ]; then
  echo "postgres did not become ready in 60s — container logs:" >&2
  docker logs --tail 30 "$CONTAINER" >&2 || true
  exit 1
fi

cd "$(dirname "$0")/../backend"
TEST_DATABASE_URL="postgres://postgres:contract@127.0.0.1:${PORT}/beytenzorg_contract?sslmode=disable" \
  go test ./internal/platform/store/ -run 'TestPostgresStoreContract' -v
