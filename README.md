# tranche

`tranche` is a self-hosted savings finance and pool core. It runs as one Go binary with a module for each domain. Each module has its own PostgreSQL schema.

The design is fixed in [RFC-0001](./RFC.md) (v1.0.0). Read it before you write code or contracts.

## Status

Design stage. There is no application code yet.

## How we work

- Every change starts with an issue and goes through a pull request.
- Do not push to `main`.
- Keep pull requests small and linked to one issue.
- CI must pass before merge.
- See [CONTRIBUTING.md](./CONTRIBUTING.md) for the full flow.

## Project board

Work is tracked on the [tranche project board](https://github.com/users/ugurkorkmaz/projects/10).
