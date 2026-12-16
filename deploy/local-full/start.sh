#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
export API_PORT=18089 FRONTEND_PORT=8094
mkdir -p /private/tmp/gpb-local-full-postgres /private/tmp/gpb-local-full-files /private/tmp/gpb-local-full-worker-tmp
chmod 777 /private/tmp/gpb-local-full-files /private/tmp/gpb-local-full-worker-tmp
compose_local() {
  docker compose -p gpb-local-full -f compose.yaml -f compose.local-full.yaml "$@"
}
compose_local up -d --build
compose_local run --rm --no-deps -T -v "$PWD/deploy/local-full/seed.py:/tmp/seed.py:ro" \
  -e GPB_BROWSER_SAMPLE="${GPB_BROWSER_SAMPLE:-0}" --entrypoint python3 api /tmp/seed.py
echo 'http://127.0.0.1:8094'
