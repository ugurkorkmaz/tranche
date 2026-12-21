## Summary

<!-- What changed and why? Keep it short. -->

## Linked issue

Closes #

## Type

- [ ] Feature
- [ ] Bug fix
- [ ] Task / infrastructure
- [ ] Refactor
- [ ] Docs / RFC
- [ ] Chore / CI / security

## How to test

<!-- List the commands or steps. Write "Docs only" if no code changed. -->

## Checklist

- [ ] This PR closes one issue and has a small diff.
- [ ] CI is green.
- [ ] I added or updated tests where needed.
- [ ] I updated docs or `RFC.md` where needed.
- [ ] I did not add secrets, keys, or private data.
- [ ] Every new mutation uses an idempotency key.

## RFC-0001 checks (skip what does not apply)

- [ ] Money uses scaled integers, not floats.
- [ ] Ledger entries are append-only. Mistakes are fixed by reversing entries.
- [ ] There is no cross-schema SQL or JOIN.
- [ ] Schema and package names do not end with `_schema`.
- [ ] Allocations, slips, defaults, and transfers keep their policy version and reason code.
- [ ] Ledger reconciliation tolerance is zero.
