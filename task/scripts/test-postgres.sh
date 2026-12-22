#!/usr/bin/env bash
set -euo pipefail
container="lattice-task-test-$$"
port="${LATTICE_TASK_TEST_PORT:-55439}"
host="${LATTICE_TASK_TEST_HOST:-127.0.0.1}"
if [[ -z "${LATTICE_TASK_TEST_HOST:-}" && "${DOCKER_HOST:-}" == tcp://* ]]; then
  host="${DOCKER_HOST#tcp://}"
  host="${host%%:*}"
fi
cleanup() { docker rm -f "$container" >/dev/null 2>&1 || true; }
trap cleanup EXIT

docker run --rm -d --name "$container" -e POSTGRES_PASSWORD=task-test -e POSTGRES_USER=task-test -e POSTGRES_DB=task-test -p "${port}:5432" postgres:18 >/dev/null
for _ in $(seq 1 60); do
  if docker exec "$container" pg_isready -U task-test -d task-test >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$container" pg_isready -U task-test -d task-test >/dev/null
export LATTICE_TASK_POSTGRES_URL="postgres://task-test:task-test@${host}:${port}/task-test?sslmode=disable"
export LATTICE_TASK_REQUIRE_POSTGRES=1
cd "$(dirname "$0")/.."
PATH="/usr/local/go/bin:$PATH" go test "$@" ./...
cd ../data
PATH="/usr/local/go/bin:$PATH" go test "$@" ./...
