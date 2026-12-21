#!/usr/bin/env bash
set -euo pipefail

# PostgreSQL PITR restore drill for tranche.
#
# 1. Starts a temporary primary PostgreSQL container with WAL archiving.
# 2. Migrates it, takes a base backup, commits "before-target" data, records a
#    recovery target time, then commits "after-target" data.
# 3. Restores the base backup into a second container and recovers to the
#    target time using the archived WAL.
# 4. Verifies with `tranche verify-ledger` and `tranche verify-snapshots` that
#    the restored database passes ledger checks and contains only the data
#    committed before the target time.
#
# Environment overrides:
#   POSTGRES_IMAGE  (default: postgres:17-alpine)
#   PRIMARY_PORT    (default: 55432)
#   RESTORE_PORT    (default: 55433)

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
POSTGRES_IMAGE="${POSTGRES_IMAGE:-postgres:17-alpine}"
PRIMARY_PORT="${PRIMARY_PORT:-55432}"
RESTORE_PORT="${RESTORE_PORT:-55433}"
PRIMARY_CONTAINER="tranche-pitr-primary-$$"
RESTORE_CONTAINER="tranche-pitr-restore-$$"
ARCHIVE_VOLUME="tranche-pitr-wal-$$"
RESTORE_VOLUME="tranche-pitr-restore-vol-$$"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tranche-restore-drill.XXXXXX")"
TRANCHE_BIN="$WORK_DIR/tranche"
PRIMARY_URL="postgres://postgres:postgres@127.0.0.1:${PRIMARY_PORT}/tranche?sslmode=disable"
RESTORE_URL="postgres://postgres:postgres@127.0.0.1:${RESTORE_PORT}/tranche?sslmode=disable"

cleanup() {
  docker rm -f "$PRIMARY_CONTAINER" "$RESTORE_CONTAINER" >/dev/null 2>&1 || true
  docker volume rm "$ARCHIVE_VOLUME" "$RESTORE_VOLUME" >/dev/null 2>&1 || true
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

docker volume create "$ARCHIVE_VOLUME" >/dev/null
docker volume create "$RESTORE_VOLUME" >/dev/null
docker run --rm \
  -v "$ARCHIVE_VOLUME:/archive" \
  -v "$RESTORE_VOLUME:/restore-data" \
  --entrypoint sh "$POSTGRES_IMAGE" -c \
  'chown postgres:postgres /archive /restore-data && chmod 700 /archive /restore-data' >/dev/null

echo "[1/8] build tranche CLI"
(cd "$ROOT_DIR" && go build -o "$TRANCHE_BIN" ./cmd/tranche)

echo "[2/8] start primary PostgreSQL with WAL archiving"
docker run -d --name "$PRIMARY_CONTAINER" \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=tranche \
  -p "127.0.0.1:${PRIMARY_PORT}:5432" \
  -v "$ARCHIVE_VOLUME:/archive" \
  -v "$RESTORE_VOLUME:/restore-data" \
  "$POSTGRES_IMAGE" \
  postgres \
  -c wal_level=replica \
  -c archive_mode=on \
  -c "archive_command=cp %p /archive/%f" \
  -c max_wal_senders=4 \
  -c logging_collector=off >/dev/null

PRIMARY_READY=0
for _ in $(seq 1 120); do
  if docker exec "$PRIMARY_CONTAINER" psql -U postgres -d tranche -tAc "SELECT 1" >/dev/null 2>&1; then
    PRIMARY_READY=1
    break
  fi
  sleep 0.5
done
if [ "$PRIMARY_READY" != "1" ]; then
  echo "restore drill failed: primary PostgreSQL did not become ready" >&2
  docker logs "$PRIMARY_CONTAINER" >&2 || true
  exit 1
fi

echo "[3/8] migrate primary and take base backup"
TRANCHE_MIGRATION_DATABASE_URL="$PRIMARY_URL" "$TRANCHE_BIN" migrate >/dev/null
docker exec -e PGPASSWORD=postgres "$PRIMARY_CONTAINER" \
  sh -c 'find /restore-data -mindepth 1 -delete && pg_basebackup -h 127.0.0.1 -U postgres -D /restore-data -X stream -c fast' >/dev/null

echo "[4/8] seed data before and after the recovery target"
docker exec -i "$PRIMARY_CONTAINER" psql -v ON_ERROR_STOP=1 -U postgres -d tranche >/dev/null <<'SQL'
SELECT pg_switch_wal();
BEGIN;
INSERT INTO ledger.idempotency_keys (
  scope, idempotency_key, request_hash, response_status, completed_at
)
VALUES ('drill.before', 'before-target', '\x01'::bytea, 201, now());
INSERT INTO ledger.transactions (
  idempotency_scope, idempotency_key, description, currency,
  amount_scale, reason_code, occurred_at
)
VALUES ('drill.before', 'before-target', 'before-target', 'TRY', 2, 'DRILL', now());
INSERT INTO ledger.entries (
  transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
)
SELECT t.id, a.id, 1, 1000, 0, 'TRY', 2
FROM ledger.transactions t
JOIN ledger.accounts a ON a.code = 'pool_cash'
WHERE t.idempotency_scope = 'drill.before' AND t.idempotency_key = 'before-target';
INSERT INTO ledger.entries (
  transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
)
SELECT t.id, a.id, 2, 0, 1000, 'TRY', 2
FROM ledger.transactions t
JOIN ledger.accounts a ON a.code = 'org_fee_revenue'
WHERE t.idempotency_scope = 'drill.before' AND t.idempotency_key = 'before-target';
COMMIT;
SELECT pg_switch_wal();
SQL
TARGET_TIME="$(docker exec "$PRIMARY_CONTAINER" psql -tAc "SELECT clock_timestamp()::text" -U postgres -d tranche)"
sleep 1
docker exec -i "$PRIMARY_CONTAINER" psql -v ON_ERROR_STOP=1 -U postgres -d tranche >/dev/null <<'SQL'
BEGIN;
INSERT INTO ledger.idempotency_keys (
  scope, idempotency_key, request_hash, response_status, completed_at
)
VALUES ('drill.after', 'after-target', '\x02'::bytea, 201, now());
INSERT INTO ledger.transactions (
  idempotency_scope, idempotency_key, description, currency,
  amount_scale, reason_code, occurred_at
)
VALUES ('drill.after', 'after-target', 'after-target', 'TRY', 2, 'DRILL', now());
INSERT INTO ledger.entries (
  transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
)
SELECT t.id, a.id, 1, 500, 0, 'TRY', 2
FROM ledger.transactions t
JOIN ledger.accounts a ON a.code = 'pool_cash'
WHERE t.idempotency_scope = 'drill.after' AND t.idempotency_key = 'after-target';
INSERT INTO ledger.entries (
  transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
)
SELECT t.id, a.id, 2, 0, 500, 'TRY', 2
FROM ledger.transactions t
JOIN ledger.accounts a ON a.code = 'org_fee_revenue'
WHERE t.idempotency_scope = 'drill.after' AND t.idempotency_key = 'after-target';
COMMIT;
SELECT pg_switch_wal();
SQL
for _ in $(seq 1 100); do
  PENDING_ARCHIVE="$(docker exec "$PRIMARY_CONTAINER" psql -U postgres -d tranche -tAc "SELECT count(*) FROM pg_ls_archive_statusdir() WHERE name LIKE '%.ready'" 2>/dev/null || echo 1)"
  if [ "$PENDING_ARCHIVE" = "0" ]; then
    break
  fi
  sleep 0.2
done
if [ "$PENDING_ARCHIVE" != "0" ]; then
  echo "restore drill failed: WAL archive did not catch up" >&2
  exit 1
fi

echo "[5/8] prepare PITR recovery to target time ${TARGET_TIME}"
docker run --rm -v "$RESTORE_VOLUME:/restore-data" --entrypoint sh "$POSTGRES_IMAGE" -c "
cat >> /restore-data/postgresql.auto.conf <<'EOF'
restore_command = 'cp /archive/%f %p'
recovery_target_time = '${TARGET_TIME}'
recovery_target_action = 'promote'
EOF
touch /restore-data/recovery.signal
chown postgres:postgres /restore-data/postgresql.auto.conf /restore-data/recovery.signal
" >/dev/null

echo "[6/8] start restored PostgreSQL and wait for promotion"
docker run -d --name "$RESTORE_CONTAINER" \
  -e POSTGRES_PASSWORD=postgres \
  -p "127.0.0.1:${RESTORE_PORT}:5432" \
  -v "$RESTORE_VOLUME:/var/lib/postgresql/data" \
  -v "$ARCHIVE_VOLUME:/archive:ro" \
  "$POSTGRES_IMAGE" >/dev/null

RECOVERED=0
for _ in $(seq 1 120); do
  if docker exec "$RESTORE_CONTAINER" pg_isready -U postgres -d tranche >/dev/null 2>&1; then
    IN_RECOVERY="$(docker exec "$RESTORE_CONTAINER" psql -U postgres -d tranche -tAc "SELECT pg_is_in_recovery()" 2>/dev/null || true)"
    if [ "$IN_RECOVERY" = "f" ]; then
      RECOVERED=1
      break
    fi
  fi
  sleep 0.5
done
if [ "$RECOVERED" != "1" ]; then
  echo "restore drill failed: restored PostgreSQL did not promote" >&2
  docker logs "$RESTORE_CONTAINER" >&2 || true
  exit 1
fi

echo "[7/8] verify restored ledger and policy snapshots"
"$TRANCHE_BIN" verify-ledger -database-url "$RESTORE_URL" > "$WORK_DIR/ledger-check.json"
"$TRANCHE_BIN" verify-snapshots -database-url "$RESTORE_URL" > "$WORK_DIR/snapshot-check.json"

echo "[8/8] assert point-in-time contents"
BEFORE_COUNT="$(docker exec "$RESTORE_CONTAINER" psql -U postgres -d tranche -tAc "SELECT count(*) FROM ledger.transactions WHERE description = 'before-target'")"
AFTER_COUNT="$(docker exec "$RESTORE_CONTAINER" psql -U postgres -d tranche -tAc "SELECT count(*) FROM ledger.transactions WHERE description = 'after-target'")"
if [ "$BEFORE_COUNT" != "1" ] || [ "$AFTER_COUNT" != "0" ]; then
  echo "restore drill failed: before=$BEFORE_COUNT after=$AFTER_COUNT (want 1 and 0)" >&2
  exit 1
fi

echo "restore drill passed"
echo "  target_time: ${TARGET_TIME}"
echo "  before-target rows: ${BEFORE_COUNT}"
echo "  after-target rows: ${AFTER_COUNT}"
cat "$WORK_DIR/ledger-check.json"
