# Contributing

Thank you for helping with `tranche`. Follow this guide for every change, including docs, CI, and config.

## The one rule

**Do not push to `main`.** Every change goes through a pull request (PR). A PR must have:

- a linked issue
- a small, clear scope
- a green CI run
- no open review threads

We use **squash merge** only. The branch is deleted after merge.

## 1. Open an issue first

Open an issue from the templates:

- **Bug report** for broken behavior
- **Feature request** for a new ability or behavior
- **Task** for build, docs, or cleanup work
- **RFC change** for a change to `RFC.md`

The maintainer sets `priority:*`, `area:*`, and the project fields. If you are the maintainer, do this when you open the issue.

## 2. Set up your clone

Run this once after clone:

```sh
git clone git@github.com:ugurkorkmaz/tranche.git
cd tranche
git config core.hooksPath .githooks
```

The local hooks block accidental commits and pushes to `main`.

## 3. Create a branch

Start from the latest `main`:

```sh
git switch main
git pull
git switch -c <type>/<issue>-<short-name>
```

Use one of these branch types:

| Type | Use for | Example |
| --- | --- | --- |
| `feat` | New ability | `feat/12-ledger-entries` |
| `fix` | Bug fix | `fix/31-idempotency-retry` |
| `docs` | Docs or RFC | `docs/44-rfc-schema-name` |
| `refactor` | Code change with no new behavior | `refactor/18-ledger-service` |
| `test` | Tests only | `test/27-reconciliation` |
| `chore` | Config, CI, or dependencies | `chore/9-ci-workflow` |
| `ci` | CI only | `ci/15-go-cache` |

## 4. Make commits

Use Conventional Commits:

```text
type(scope): short summary
```

Examples:

```text
feat(ledger): add idempotency lookup
fix(policy): reject an expression with no return value
docs(rfc): rename the ops schema to runtime
```

Keep commits small. Write in simple English.

## 5. Open a pull request

Push your branch and open a PR against `main`. Fill in the PR template.

- Link the issue: `Closes #123`
- Add labels: one `type:*`, one or more `area:*`, one `priority:*`
- Set project fields: Status, Priority, Area, Size, Kind
- Add tests when behavior changes
- Update `RFC.md` in a separate PR for design changes

Do not force-push after review starts. Push a new commit to your branch instead.

## 6. Merge

A PR can merge when:

- CI passes
- all review threads are resolved
- the change follows `RFC-0001` and the linked issue
- docs and tests are updated where needed

Use **Squash and merge**. Merge commits and rebase merge are disabled on this repo.

## Labels

- `type:*`: what the work is (`feature`, `bug`, `task`, `docs`, `refactor`, `chore`, `security`)
- `area:*`: the module or layer (`ledger`, `pool`, `liquidity`, `collateral`, `policy`, `runtime`, `simulator`, `api`, `db`, `rfc`)
- `priority:*`: `P0` (critical) to `P3` (low)
- `status:*`: `needs-triage`, `in-discussion`, `blocked`
- `governance`: for CI or process guard issues

## Local checks

Before you push, run:

```sh
python3 scripts/check_rfc.py
go vet ./...
go test -race ./...
```

Database integration tests need `TRANCHE_TEST_DATABASE_URL`. See
[docs/database.md](./docs/database.md) for the local PostgreSQL setup.

CI runs the same checks, applies the database migrations, and runs the
PostgreSQL integration tests.

## RFC-0001 rules to remember

- Money uses scaled integers. Do not use floats.
- Ledger entries never change. Fix a mistake with a reversing entry.
- Every mutation takes an `idempotency_key`.
- Do not query across schema boundaries or use cross-schema SQL.
- Schema and package names do not end with `_schema`.
- Each module owns its schema and calls other modules through Go interfaces.
- Side effects go through `runtime` outbox rows in the same transaction.
- Read `RFC.md` for the full design. `RFC.md` stays in Turkish.

## Direct push guard

`main` has no GitHub branch protection because this is a private repository on GitHub Free. We use two best-effort guards instead:

- `.githooks/pre-commit` and `.githooks/pre-push` block accidental local changes to `main`.
- `.github/workflows/main-guard.yml` checks each push to `main` and opens a `governance` issue if a commit did not come from a merged PR.

These guards do not replace the rule. Do not use `--no-verify` or bypass them. If a change reaches `main` without a PR, open an issue and revert it with a PR.

## RFC changes

`RFC.md` is the design source of truth. To change it:

1. Open an **RFC change** issue and explain the reason and impact.
2. Open a docs PR with `area:rfc`.
3. List which invariants, schemas, contracts, or modules change.

Use simple English in everything except `RFC.md`. `RFC.md` stays in Turkish.
