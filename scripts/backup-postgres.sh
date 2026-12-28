#!/usr/bin/env bash
# Nightly PostgreSQL backup for Kizuna VPS deployments (14-day retention).
# Example cron (03:00 daily):
#   0 3 * * * /path/to/kizuna/scripts/backup-postgres.sh /var/backups/kizuna
set -euo pipefail

BACKUP_DIR="${1:-/var/backups/kizuna}"
CONTAINER="${POSTGRES_CONTAINER:-kizuna-postgres}"
DB_USER="${POSTGRES_USER:-kizuna}"
DB_NAME="${POSTGRES_DB:-kizuna}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"

mkdir -p "$BACKUP_DIR"
OUT_FILE="$BACKUP_DIR/kizuna-$(date -u +%Y%m%dT%H%M%SZ).sql.gz"

docker exec "$CONTAINER" pg_dump -U "$DB_USER" -d "$DB_NAME" --no-owner --no-privileges | gzip -9 > "$OUT_FILE"
find "$BACKUP_DIR" -type f -name "kizuna-*.sql.gz" -mtime +"$RETENTION_DAYS" -delete
echo "Backup written to $OUT_FILE"
