#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
export API_PORT=18090 DB_HOST=db DB_PORT=0
project="gpb-accept-$(date +%s)-$$"
accept_compose() {
  docker compose -p "$project" -f compose.yaml -f deploy/local-full/accept.yaml "$@"
}
# Only resources created by this invocation belong to this disposable project.
trap 'accept_compose down --volumes' EXIT
accept_compose up -d --build
accept_compose run --rm --no-deps -T -v "$PWD/deploy/local-full/seed.py:/tmp/seed.py:ro" \
  --entrypoint python3 api /tmp/seed.py
node frontend/tests/browser-workspace.mjs
if [ -n "${GPB_OCR_XLSX:-}" ]; then
  node frontend/tests/browser-import.mjs
fi
