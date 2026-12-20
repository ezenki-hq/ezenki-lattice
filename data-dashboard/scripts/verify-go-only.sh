#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
go_bin=/usr/local/go/bin/go
tmp_root="$(mktemp -d)"
trap 'rm -rf "$tmp_root"' EXIT
consumer="$tmp_root/consumer"
limited_path="$tmp_root/bin"
mkdir -p "$consumer" "$limited_path"
ln -s "$go_bin" "$limited_path/go"
for tool in gcc cc ar; do
  tool_path="$(command -v "$tool" || true)"
  if [[ -n "$tool_path" ]]; then ln -s "$tool_path" "$limited_path/$tool"; fi
done
cat > "$consumer/go.mod" <<EOF2
module consumer

go 1.27.0

require github.com/ezenki-hq/ezenki-lattice/data-dashboard v0.0.0

replace github.com/ezenki-hq/ezenki-lattice/data-dashboard => $repo_root/data-dashboard
replace github.com/ezenki-hq/ezenki-lattice/admin => $repo_root/admin
replace github.com/ezenki-hq/ezenki-lattice/core => $repo_root/core
replace github.com/ezenki-hq/ezenki-lattice/data => $repo_root/data
replace github.com/ezenki-hq/ezenki-lattice/dashboard => $repo_root/dashboard
replace github.com/ezenki-hq/ezenki-lattice/event => $repo_root/event
replace github.com/ezenki-hq/ezenki-lattice/http => $repo_root/http
EOF2
cat > "$consumer/main.go" <<'EOF2'
package main

import (
	"fmt"
	"io/fs"

	"github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
)

func main() {
	mod, err := datadashboard.New(datadashboard.Config{})
	if err != nil { panic(err) }
	provider, ok := mod.(interface { GetDashboardComponents() []dashboard.Component })
	if !ok { panic("module does not provide components") }
	components := provider.GetDashboardComponents()
	if len(components) != 1 { panic("expected one data component") }
	resources, ok := components[0].(dashboard.ResourceProvider)
	if !ok { panic("component does not provide embedded resources") }
	provided := resources.DashboardResources()
	for _, name := range append(append([]string{}, provided.Stylesheets...), provided.Scripts...) {
		body, err := fs.ReadFile(provided.Assets, name)
		if err != nil || len(body) == 0 { panic(fmt.Sprintf("embedded asset %s is unavailable", name)) }
	}
	fmt.Println("embedded Data Dashboard resources available")
}
EOF2
if PATH="$limited_path" command -v node >/dev/null 2>&1 || PATH="$limited_path" command -v npm >/dev/null 2>&1 || PATH="$limited_path" command -v npx >/dev/null 2>&1; then
  echo "limited PATH unexpectedly contains Node tooling" >&2
  exit 1
fi
(
  cd "$consumer"
  PATH="$limited_path" "$go_bin" build -mod=mod -o "$tmp_root/consumer-app" .
  PATH="$limited_path" "$tmp_root/consumer-app"
)
