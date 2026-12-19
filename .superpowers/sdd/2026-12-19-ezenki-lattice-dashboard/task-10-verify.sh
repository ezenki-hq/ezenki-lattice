#!/usr/bin/env bash
set -euo pipefail
repo=/workspace
cd "$repo/dashboard"
/usr/local/go/bin/go mod tidy
format="$(/usr/local/go/bin/gofmt -l .)"
if [[ -n "$format" ]]; then printf '%s\n' "$format"; exit 1; fi
/usr/local/go/bin/go test -count=1 ./...
/usr/local/go/bin/go test -race -count=1 ./...
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test -count=1 ./examples/...
/usr/local/go/bin/go build -o /tmp/lattice-dashboard-example-final ./examples/server
npm ci
npm run build
npm run build:example
sha256sum static/dist/dashboard.css static/dist/runtime.js static/dist/dashboard.js examples/components/assets/reports/app.css > /tmp/lattice-dashboard-assets-a.sha
npm run build
npm run build:example
sha256sum static/dist/dashboard.css static/dist/runtime.js static/dist/dashboard.js examples/components/assets/reports/app.css > /tmp/lattice-dashboard-assets-b.sha
diff -u /tmp/lattice-dashboard-assets-a.sha /tmp/lattice-dashboard-assets-b.sha
./scripts/verify-go-only.sh
npm run test:browser
sha256sum browser/screenshots/desktop.png browser/screenshots/mobile.png
file browser/screenshots/desktop.png browser/screenshots/mobile.png
cd "$repo/admin"
/usr/local/go/bin/go mod tidy
format="$(/usr/local/go/bin/gofmt -l .)"
if [[ -n "$format" ]]; then printf '%s\n' "$format"; exit 1; fi
/usr/local/go/bin/go test -count=1 ./...
/usr/local/go/bin/go test -race -count=1 ./...
/usr/local/go/bin/go vet ./...
cd "$repo/core"
/usr/local/go/bin/go test -count=1 ./...
cd "$repo/http"
/usr/local/go/bin/go test -count=1 ./...
/usr/local/go/bin/go test -race -count=1 ./...
cd "$repo/data"
/usr/local/go/bin/go test -count=1 ./...
cd "$repo/event"
/usr/local/go/bin/go test -count=1 ./...
cd "$repo"
git diff --check
