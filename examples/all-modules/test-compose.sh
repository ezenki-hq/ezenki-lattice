#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
project="lattice-example-test-$$"
compose=(docker compose -p "$project" -f "$root/compose.yaml")
tmp=$(mktemp -d)
cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then "${compose[@]}" logs --no-color || true; fi
  "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  if [[ $status -eq 0 ]]; then rm -rf "$tmp"; else echo "smoke artifacts: $tmp"; fi
  exit "$status"
}
trap cleanup EXIT INT TERM

"${compose[@]}" config --quiet
"${compose[@]}" up -d --build --wait --wait-timeout 180
base=http://127.0.0.1:8080
appcurl() { "${compose[@]}" exec -T app curl "$@"; }
for _ in $(seq 1 30); do
  if appcurl -fsS "$base/health" >/dev/null 2>&1; then break; fi
  sleep 1
done
appcurl -fsS -o /dev/null -w '%{http_code} %{redirect_url}\n' "$base/" >"$tmp/root-status"
grep -q '302 http://127.0.0.1:8080/admin/' "$tmp/root-status"
[[ $(appcurl -fsS "$base/health") == healthy ]]
[[ $(appcurl -fsS "$base/health/data") == healthy ]]
appcurl -sS -o /dev/null -w '%{http_code}\n' "$base/admin/components/data/" >"$tmp/unauth-status"
grep -Eq '^3[0-9][0-9]$' "$tmp/unauth-status"

login() {
  local password=$1 csrf
  appcurl -fsS -c /tmp/lattice-example-cookies "$base/admin/login" >"$tmp/login.html"
  csrf=$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$tmp/login.html" | head -n1 | sed 's/&#43;/+/g')
  [[ -n $csrf ]]
  appcurl -fsS -L -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -o - \
    --data-urlencode "csrf_token=$csrf" --data-urlencode 'return=/admin/overview' \
    --data-urlencode 'email=admin@example.test' --data-urlencode "password=$password" \
    "$base/admin/login" >"$tmp/overview.html"
  grep -q 'Lattice Example' "$tmp/overview.html"
}

login admin12345
appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/data/" >"$tmp/data.html"
grep -q 'Notes' "$tmp/data.html"
grep -q 'Task runs' "$tmp/data.html"
appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/health/" >"$tmp/health.html"
grep -qi 'health' "$tmp/health.html"
health_csrf=$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$tmp/health.html" | head -n1 | sed 's/&#43;/+/g')
appcurl -sS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $health_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/health/" -w '\nstatus:%{http_code}\n' --data-urlencode "csrf_token=$health_csrf" "$base/admin/components/health/check-all" >"$tmp/health-action-response"
grep -q 'status:200' "$tmp/health-action-response"
grep -q 'Healthy' "$tmp/health-action-response"

appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/data/?model=example.notes&drawer=create" >"$tmp/note-create.html"
data_csrf=$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$tmp/note-create.html" | head -n1 | sed 's/&#43;/+/g')
appcurl -fsS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $data_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/data/" -o /dev/null -w '%{http_code}' --data-urlencode "csrf_token=$data_csrf" \
  --data-urlencode 'target_model=example.notes' --data-urlencode 'field.Message=Smoke test note' \
  "$base/admin/components/data/records/create" >"$tmp/create-status"
grep -q '^303$' "$tmp/create-status"
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc "SELECT count(*) FROM notes WHERE message='Smoke test note'") == 1 ]]
appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/data/?model=example.notes" >"$tmp/note-row.html"
grep -q 'Smoke test note' "$tmp/note-row.html"
record=$(python3 - "$tmp/note-row.html" 'Smoke test note' <<'PYCODE'
import re, sys
html = open(sys.argv[1], encoding='utf-8').read()
rows = re.findall(r'<tr\b[^>]*>.*?</tr>', html)
row = next((candidate for candidate in rows if sys.argv[2] in candidate), None)
match = re.search(r'record=([^&\"]+)', row) if row else None
if not match:
    raise SystemExit('record token not found for ' + sys.argv[2])
print(match.group(1))
PYCODE
)
[[ -n $record ]]
appcurl -fsS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $data_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/data/" -o /dev/null -w '%{http_code}' --data-urlencode "csrf_token=$data_csrf" \
  --data-urlencode 'target_model=example.notes' --data-urlencode "record=$record" \
  --data-urlencode 'field.Message=Updated smoke note' "$base/admin/components/data/records/update" >"$tmp/update-status"
grep -q '^303$' "$tmp/update-status"
appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/data/?model=example.notes" >"$tmp/note-row.html"
grep -q 'Updated smoke note' "$tmp/note-row.html"
record=$(python3 - "$tmp/note-row.html" 'Updated smoke note' <<'PYCODE'
import re, sys
html = open(sys.argv[1], encoding='utf-8').read()
rows = re.findall(r'<tr\b[^>]*>.*?</tr>', html)
row = next((candidate for candidate in rows if sys.argv[2] in candidate), None)
match = re.search(r'record=([^&\"]+)', row) if row else None
if not match:
    raise SystemExit('record token not found for ' + sys.argv[2])
print(match.group(1))
PYCODE
)
appcurl -fsS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $data_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/data/" -o /dev/null -w '%{http_code}' --data-urlencode "csrf_token=$data_csrf" \
  --data-urlencode 'target_model=example.notes' --data-urlencode "record=$record" \
  "$base/admin/components/data/records/delete" >"$tmp/delete-status"
grep -q '^303$' "$tmp/delete-status"

appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/admins/profile" >"$tmp/profile.html"
profile_csrf=$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$tmp/profile.html" | head -n1 | sed 's/&#43;/+/g')
appcurl -fsS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $profile_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/admins/profile" -o /dev/null -w '%{http_code}' --data-urlencode "csrf_token=$profile_csrf" \
  --data-urlencode current_password=admin12345 --data-urlencode password='updated-example-password' \
  --data-urlencode confirm_password='updated-example-password' \
  "$base/admin/components/admins/profile/password" >"$tmp/password-status"
grep -q '^303$' "$tmp/password-status"

for _ in $(seq 1 45); do
  runs=$("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM task_runs' 2>/dev/null || true)
  [[ ${runs:-0} -gt 0 ]] && break
  sleep 1
done
[[ ${runs:-0} -gt 0 ]]
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc "SELECT count(*) FROM notes WHERE seed_key='welcome'") == 1 ]]
"${compose[@]}" logs --no-color app | grep -q 'demo task completed task_id='
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM admin_admins') == 1 ]]
runs_before_restart=$runs

"${compose[@]}" restart app
"${compose[@]}" up -d --wait --wait-timeout 90
login updated-example-password
for _ in $(seq 1 45); do
  runs=$("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM task_runs')
  [[ $runs -gt $runs_before_restart ]] && break
  sleep 1
done
[[ $runs -gt $runs_before_restart ]]
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc "SELECT count(*) FROM notes WHERE seed_key='welcome'") == 1 ]]
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM admin_admins') == 1 ]]
"${compose[@]}" exec -T postgres psql -U lattice -d lattice -c "UPDATE notes SET message='Persisted smoke edit' WHERE seed_key='welcome'" >/dev/null
"${compose[@]}" down
"${compose[@]}" up -d --wait --wait-timeout 180
login updated-example-password
[[ $(appcurl -fsS "$base/health") == healthy ]]
[[ $(appcurl -fsS "$base/health/data") == healthy ]]
appcurl -fsS -b /tmp/lattice-example-cookies "$base/admin/components/health/" >"$tmp/recreated-health.html"
grep -qi health "$tmp/recreated-health.html"
recreated_csrf=$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$tmp/recreated-health.html" | head -n1 | sed 's/&#43;/+/g')
appcurl -sS -b /tmp/lattice-example-cookies -c /tmp/lattice-example-cookies -H "X-CSRF-Token: $recreated_csrf" -H "Origin: $base" -H "Referer: $base/admin/components/health/" -w '\nstatus:%{http_code}\n' --data-urlencode "csrf_token=$recreated_csrf" "$base/admin/components/health/check-all" >"$tmp/recreated-health-action.html"
grep -q 'status:200' "$tmp/recreated-health-action.html"
grep -q 'Healthy' "$tmp/recreated-health-action.html"
"${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc "SELECT message FROM notes WHERE seed_key='welcome'" | grep -q '^Persisted smoke edit$'
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM task_runs') -gt 0 ]]
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc 'SELECT count(*) FROM admin_admins') == 1 ]]
[[ $("${compose[@]}" exec -T postgres psql -U lattice -d lattice -Atc "SELECT count(*) FROM notes WHERE seed_key='welcome'") == 1 ]]
echo "Compose smoke test passed (project $project)."
