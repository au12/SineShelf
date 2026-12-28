#!/bin/sh
# Root only long enough to make /data writable. The recordings folder's owners are never changed.
set -e
if [ "$(id -u)" = 0 ]; then
  mkdir -p /data
  [ "$(stat -c %u:%g /data)" = "$PUID:$PGID" ] || chown -R "$PUID:$PGID" /data
  exec su-exec "$PUID:$PGID" sineshelf
fi
exec sineshelf
