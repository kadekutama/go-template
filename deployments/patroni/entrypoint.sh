#!/bin/sh
set -eu

if [ "$(id -u)" = 0 ]; then
    data_dir=/var/lib/postgresql/data
    owner=$(stat -c '%u:%g' "$data_dir")
    postgres_owner="$(id -u postgres):$(id -g postgres)"
    contents=$(find "$data_dir" -mindepth 1 -maxdepth 1 -print -quit)
    if [ -z "$contents" ] && { [ "$owner" = '0:0' ] || [ "$owner" = "$postgres_owner" ]; }; then
        chmod 0700 "$data_dir"
        chown "$postgres_owner" "$data_dir"
    elif [ "$owner" != "$postgres_owner" ]; then
        printf 'Refusing to change ownership of %s (owner %s)\n' "$data_dir" "$owner" >&2
        exit 1
    fi
    exec gosu postgres /bin/sh "$0" "$@"
fi

# Patroni's own replication passfile is separate. Citus worker connections
# originate in PostgreSQL, so give that process a private dev-only passfile.
if [ -n "${CITUS_DEV_WORKER_PASSWORD:-}" ]; then
    PGPASSFILE=/run/citus-pgpass/pgpass
    (
        umask 077
        escaped=$(printf '%s' "$CITUS_DEV_WORKER_PASSWORD" | sed 's/[\\:]/\\&/g')
        for worker in citus-worker1 citus-worker1-standby citus-worker2 citus-worker2-standby; do
            printf '%s:5432:*:postgres:%s\n' "$worker" "$escaped"
        done > "$PGPASSFILE"
    )
    export PGPASSFILE
    unset CITUS_DEV_WORKER_PASSWORD
fi

exec patroni "$@"
