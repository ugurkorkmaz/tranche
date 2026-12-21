# tranche

`tranche` is a self-hosted savings finance and pool core. It runs as one Go binary with a module for each domain. Each module has its own PostgreSQL schema.

The design is fixed in [RFC-0001](./RFC.md) (v1.0.0). Read it before you write code or contracts.

## Status

Database foundation is in place: isolated module schemas, capability roles, and
forward-only migrations. Domain modules are next.

## Database

PostgreSQL migrations live in `internal/database/migrations/`. Run them with a
database owner or admin connection:

```sh
TRANCHE_MIGRATION_DATABASE_URL='postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable' \
  go run ./cmd/tranche migrate
```

See [docs/database.md](./docs/database.md) for roles, grants, tests, and the
`SET LOCAL search_path` rule.

## How we work

- Every change starts with an issue and goes through a pull request.
- Do not push to `main`.
- Keep pull requests small and linked to one issue.
- CI must pass before merge.
- See [CONTRIBUTING.md](./CONTRIBUTING.md) for the full flow.

## Project board

Work is tracked on the [tranche project board](https://github.com/users/ugurkorkmaz/projects/10).
