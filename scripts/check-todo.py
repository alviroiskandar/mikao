#!/usr/bin/env python3
"""Check that docs/TODO.md and the files in docs/todo/ agree."""

import pathlib
import re
import sys

DOCS = pathlib.Path(__file__).resolve().parent.parent / "docs"
ROW = re.compile(r"^- \[`([a-z0-9-]+)`\]\(todo/([a-z0-9-]+)\.md\): \S")


def dependencies(text):
    section = re.search(r"^## Depends on\n(.*?)(?=^## |\Z)", text, re.M | re.S)
    if section is None:
        return None
    return re.findall(r"^- `([^`]+)`", section.group(1), re.M)


def main():
    errors = []
    slugs = []
    for number, line in enumerate((DOCS / "TODO.md").read_text().split("\n"), 1):
        if not line.startswith("- [`"):
            continue
        row = ROW.match(line)
        if row is None or row.group(1) != row.group(2):
            errors.append(f"TODO.md:{number}: malformed row")
        elif row.group(1) in slugs:
            errors.append(f"TODO.md:{number}: duplicate item {row.group(1)}")
        else:
            slugs.append(row.group(1))

    files = {path.stem: path.read_text() for path in (DOCS / "todo").glob("*.md")}
    for slug in sorted(set(slugs) ^ set(files)):
        errors.append(f"{slug}: needs both a row and a file")

    for slug, text in files.items():
        if not text.startswith(f"# {slug}\n"):
            errors.append(f"todo/{slug}.md: title is not the slug")
        needed = dependencies(text)
        if needed is None:
            errors.append(f"todo/{slug}.md: no 'Depends on' section")
        elif slug in slugs:
            earlier = slugs[: slugs.index(slug)]
            for name in needed:
                if name not in earlier:
                    errors.append(f"todo/{slug}.md: {name} is not an earlier item")

    for error in errors:
        print(error, file=sys.stderr)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
