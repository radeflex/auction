#!/bin/sh
set -eu
mkdir -p /backups
while true; do
  target="/backups/auction-$(date -u +%Y%m%d-%H%M%S).dump"
  if pg_dump -Fc -f "${target}.partial"; then
    mv "${target}.partial" "$target"
    printf 'PostgreSQL backup saved: %s\n' "$target"
  else
    printf 'PostgreSQL backup failed; will retry in 60 seconds\n' >&2
    sleep 60
    continue
  fi
  sleep 86400
done
