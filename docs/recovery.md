# Backup, PITR, and recovery runbook

This runbook defines backup, restore, outbox replay, and signed policy
snapshot verification operations for `tranche`. It contains no secrets; all
credentials and keys stay in the deployment secret store.

## Ownership

| Role | Responsibility |
| --- | --- |
| Service owner | Owns RPO/RTO targets, approves drills and production cutovers, decides go/no-go and communicates status. |
| Database operator | Configures WAL archiving and base backups, runs PITR restores, runs `verify-ledger`, preserves archives and evidence. |
| Security / key custodian | Manages database credentials, JWT keys, and policy signing public keys; reviews `verify-snapshots`; approves key rotation. |
| Application on-call | Pauses or resumes workers/API traffic, executes outbox replay, watches event delivery and downstream side effects. |
| Incident commander | Coordinates rollback, incident timeline, and stakeholder updates. |

Paging rotations, secret-manager paths, and database hostnames live in the
deployment platform, not in this repository.

## Backup and PITR requirements

Production PostgreSQL must run with:

```conf
wal_level = replica
archive_mode = on
archive_command = '<encrypted off-host copy of %p to archive/%f>'
```

- Take periodic base backups with `pg_basebackup -h <primary> -U <backup> -D
  <secure-dir> -Ft -z -X stream` into encrypted off-host storage.
- Keep continuous WAL archives in a separate encrypted location for at least
  the approved recovery window. Never delete the last verified base backup or
  WAL archive until a newer restore has passed checks.
- Test restores at least quarterly and after PostgreSQL or application upgrades
  using the drill below. Record the target time, operator, result, and report
  in the operations log.
- Secrets and private keys (database passwords, JWT HMAC/RSA keys, policy
  signing private keys) are supplied by the platform secret manager or external
  signer. They must never be committed to this repository.

## Restore drill

`scripts/restore-drill.sh` runs a complete local PITR drill in throwaway Docker
containers and volumes; it never touches the production database:

```sh
./scripts/restore-drill.sh
# or: make restore-drill
```

The script:

1. Builds the `tranche` CLI and starts a temporary PostgreSQL 17 primary with
   WAL archiving to a temporary Docker volume.
2. Runs migrations, takes a `pg_basebackup` base backup, and commits a balanced
   ledger transaction labelled `before-target`.
3. Captures a recovery target timestamp, commits a second transaction labelled
   `after-target`, switches and waits for WAL archives to catch up.
4. Restores the base backup into a second PostgreSQL container with
   `restore_command` and `recovery_target_time`, waits until it promotes, and
   confirms `before-target` exists while `after-target` does not.
5. Runs `tranche verify-ledger` (zero-tolerance debit/credit reconciliation
   over every currency and scale) and `tranche verify-snapshots` against the
   restored database. It exits non-zero if the restored database drifts.

PostgreSQL or Docker port conflicts can be overridden with `PRIMARY_PORT`,
`RESTORE_PORT`, and `POSTGRES_IMAGE`.

### Production restore procedure

1. **Declare incident and freeze writes.** Incident commander confirms the
   recovery point and asks application on-call to stop API traffic and workers
   or route to a read-only state.
2. **Preserve evidence.** Database operator copies current logs, failed primary
   volume, and WAL archive inventory. Do not delete the failed primary.
3. **Restore.** Provision a new PostgreSQL instance from the latest base backup
   with the approved `recovery_target_time` (or LSN) and archive access:
   `restore_command`, `recovery_target_time`, `recovery_target_action =
   'promote'`. Use a private network; do not expose the restored node before
   validation.
4. **Verify.**
   ```sh
   go run ./cmd/tranche verify-ledger -database-url "$RESTORED_DATABASE_URL"
   go run ./cmd/tranche verify-snapshots -database-url "$RESTORED_DATABASE_URL"
   ```
   Confirm expected business counts and the recovery point, then let the
   service owner approve cutover by updating `TRANCHE_DATABASE_URL` in the
   secret manager and restarting the API/workers.
5. **Resume safely.** Outbox events queued before the outage deliver
   at-least-once; follow the outbox replay runbook below and monitor attempts.

### Rollback steps

- **Before cutover:** keep the old primary untouched and read-only if possible.
  Stop and remove the restored instance only after evidence is archived; revert
  only temporary connection strings. Never delete WAL archives.
- **After cutover:** stop API/worker traffic, preserve the new primary volume and
  logs, then restore again from the previous base backup or a newer target to a
  fresh instance. Re-run `verify-ledger` and `verify-snapshots` before resuming.
- **Verification failure:** do not point the application at the restored node.
  Check that the restored backup and WAL timeline match, re-run the restore to a
  fresh instance, and escalate to the service owner if the target time or archive
  is suspected corrupt.

## Outbox replay after a partial outage

Outbox delivery is at-least-once and deduplicated by `event_id` / `dedupe_key`.

1. Inspect a failed or pending event through `GET /v1/outbox-events/{event_id}`
   or the audit tab. Check `attempts`, `last_error`, `available_at`, and claim
   fields.
2. Fix the downstream outage or application bug first. Roll back a bad deploy
   before replaying events produced by it.
3. Confirm the consumer is idempotent on `event_id` or `dedupe_key`. Replaying
   does not create a new outbox row or event id; it resets the existing event to
   `PENDING`, resets `attempts` to 0 for a fresh retry budget, and clears the
   claim, published time, and last error. Replay is rejected while a non-expired
   worker claim is active; wait for the claim to expire, or let the worker
   complete or fail the event first.
4. Replay with a fresh idempotency key through
   `POST /v1/outbox-events/{event_id}/replay`. Repeating the same key and event
   returns the same stored event; reusing the key for another event returns an
   idempotency conflict. A missing or malformed key is rejected before any
   write.
5. Watch delivery move to `PUBLISHED` (or `FAILED` with a new error). Verify
   downstream side effects were applied exactly once per `event_id`.
6. If duplicate side effects appear, stop the worker immediately, do not replay
   more events, and apply an idempotent downstream compensation. Remember that
   outbox rows and ledger entries are append-only; use reversing entries rather
   than deleting rows.

`TestOutboxReplayPartialOutageDrill` in `internal/runtime` exercises failure,
replay, duplicate delivery, consumer deduplication, and exactly-once side
effects.

## Signed policy snapshot checks

Policy activation stores immutable signed snapshots. Run verification after
every restore and periodically in operations:

```sh
go run ./cmd/tranche verify-snapshots -database-url "$TRANCHE_DATABASE_URL"
```

`policy.VerifySnapshots` checks every stored snapshot against the canonical
policy version payload, checksum, signing-key algorithm/public key, and Ed25519
signature. Retired keys are accepted for historical snapshots because
retirement is expected; key material is never modified.

- A failed result (`failed > 0`, non-zero exit, `ErrSnapshotVerificationFailed`)
  blocks policy version activation and deployment changes. Treat it as a data
  integrity incident.
- Do not edit snapshot rows; they are immutable by design. Restore from a
  verified backup/PITR point, or have the security custodian re-issue and
  activate a new signed policy version from the trusted source.
- Verify the signing public key fingerprint out-of-band with the key custodian
  before activating a replacement version. Private signing keys stay outside
  the repository and database.

## Related checks

- `tranche verify-ledger`: reconciles every currency and scale across all
  transactions with zero tolerance and prints a JSON report.
- `go test ./internal/runtime -run 'TestOutboxReplay|TestOutboxWorkerRetry'`:
  replay and duplicate-side-effect checks (requires PostgreSQL).
- `go test ./internal/policy -run TestVerifySnapshots`: stored snapshot
  verification including retired keys and tampered snapshots (requires
  PostgreSQL).
- `make restore-drill`: local PITR drill with ledger and snapshot verification.
