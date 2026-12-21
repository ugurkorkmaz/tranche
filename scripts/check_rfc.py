#!/usr/bin/env python3
"""Check that docs follow the rules in RFC-0001."""

from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parent.parent
RFC = ROOT / "RFC.md"
BAD_SCHEMA = re.compile(r"`([a-z][a-z0-9_]*_schema)`")


def main() -> int:
    errors: list[str] = []

    if not RFC.exists():
        errors.append("RFC.md is missing.")
    else:
        text = RFC.read_text(encoding="utf-8")
        for match in BAD_SCHEMA.finditer(text):
            line = text.count("\n", 0, match.start()) + 1
            errors.append(
                f"RFC.md:{line}: schema name ends with _schema: `{match.group(1)}`"
            )

    if errors:
        print("RFC check failed:", file=sys.stderr)
        for error in errors:
            print(f"- {error}", file=sys.stderr)
        return 1

    print("RFC check passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
