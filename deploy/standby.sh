#!/bin/sh
set -eu
# Stage the first base backup within the volume and publish it only on success.
standby_dir="$PGDATA/replica"
if [ ! -s "$standby_dir/PG_VERSION" ]; then
    staging=$(mktemp -d "$PGDATA/.base-XXXXXX")
    trap 'rm -rf "$staging"' EXIT
    pg_basebackup -d 'host=db user=gpb application_name=gpb_standby' \
        -D "$staging" -X stream -R --checkpoint=fast --no-password
    mv "$staging" "$standby_dir"
    trap - EXIT
fi
exec postgres -D "$standby_dir" -c 'synchronous_standby_names='
