#!/usr/bin/env python3
# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
# First written in md1; an `md1-…` id below is a bead in md1's tracker.
"""CLAUDE.md's document index agrees with `docs/`, and every `Status:` line
speaks a closed vocabulary (md1-e832).

The index is the map an agent reads instead of opening every document, and
CLAUDE.md calls a stale status "the single most common form of rot in the
repo". Until this ran, the only thing keeping the map honest was whoever
happened to be careful. It asserts:

  * every `docs/**.md` has a row — its own, or a directory row above it;
  * every row's linked path exists;
  * every ADR a row names exists in DECISIONS.md, a range `ADR-001…019` runs
    forwards, the DECISIONS.md row names exactly the ADRs that exist, and a
    range row's document cites no ADR past the last one the row names (the
    range has gone stale: the work landed under another doc's banner);
  * DECISIONS.md's own index table, at the top of the file, has a row for
    every `## ADR-0xx` heading in the document, and no row for one that does
    not exist (pl1-0cky);
  * every `**Status:**` line in a document header, and every row's Status
    cell, opens with a word from STATUS_WORDS; every top-level `docs/*.md` has
    a Status line; and a row's word agrees with its document's;
  * no `.md` file holds a NUL byte (pl1-mxxj): grep treats such a file as
    binary and finds nothing in it, so write the escape `\\0` instead.

The third kind of rot the bead names, a link whose `#fragment` names no
anchor, is not checked here: md1 catches it against the ids its pandoc render
produced, and recomputing pandoc's slugs here would be a second implementation
that drifts.

Run it beside `check_project_logs.py` in whatever job lints the markdown.

  python3 scripts/check_docs_index.py [repo-root]

Exits 0 when the index and the documents agree, 1 with one line per problem.
"""

from __future__ import annotations

import os
import re
import sys
from dataclasses import dataclass
from pathlib import Path

DEFAULT_ROOT = Path(__file__).resolve().parent.parent

# The whole vocabulary. A new word is a decision about what states a document
# can be in — add it here deliberately, not by writing it into a header.
STATUS_WORDS = (
    "Proposed",
    "Accepted",
    "Built",
    "Living",
    "Generated",
    "Superseded",
)

# vbx's adaptation of the template's check, kept to these constants so a sync
# diff shows exactly where vbx differs: the index lives in CLAUDE.md under a
# `Document` header, ADR headings read `## ADR-001 — Title`, a document's status
# is a header-table row `| **Status** | Built — … |`, and DECISIONS.md has no
# index table of its own.
INDEX_FILE = "CLAUDE.md"
INDEX_HEADER = "Document"
DECISIONS_TABLE = False
# Top-level documents that carry no Status by design: the docs home page, and
# the release notes, which scripts/release-notes.py writes from the git tags.
NO_STATUS = {"docs/README.md", "docs/RELEASES.md"}

INDEX_HEADING = "## Document index"
ADR_HEADING = re.compile(r"^## ADR-(\d{3})(?::| —)", re.MULTILINE)
# A row of DECISIONS.md's own index table, at the top of the file:
# `| [ADR-0xx](#anchor) | one-line summary | Status — date |`.
ADR_TABLE_ROW = re.compile(r"^\| \[ADR-(\d{3})\]", re.MULTILINE)
ADR_CITED = re.compile(r"ADR-(\d{3})")
# `ADR-001…019`, also spelled with `...`, `..` or an en dash.
ADR_TOKEN = re.compile(r"ADR-(\d{3})(?:\s*(?:…|\.\.\.?|–)\s*(?:ADR-)?(\d{3}))?")
LINK = re.compile(r"\[[^\]]*\]\(([^)#\s]+)[^)]*\)")
STATUS_LINE = re.compile(r"^(?:\*\*Status:\*\*\s*(.*)|\| \*\*Status\*\* \|\s*(.*?)\s*\|)$", re.MULTILINE)
# How far into a document its header may reach.
HEADER_LINES = 15


@dataclass
class Row:
    path: str
    adrs: str
    status: str
    line: int


def first_word(text: str) -> str:
    match = re.search(r"[A-Za-z]+", text)
    return match.group(0) if match else ""


def index_rows(claude_md: str) -> tuple[list[Row], list[str]]:
    """The rows of the document index in INDEX_FILE, and any it could not read."""
    lines = claude_md.splitlines()
    try:
        start = lines.index(INDEX_HEADING)
    except ValueError:
        return [], [f'{INDEX_FILE} has no "{INDEX_HEADING}" section']
    rows: list[Row] = []
    found: list[str] = []
    in_table = False
    for number, line in enumerate(lines[start + 1:], start=start + 2):
        if line.startswith("## "):
            break
        if not line.startswith("|"):
            if in_table:
                break
            continue
        in_table = True
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if cells[0] in (INDEX_HEADER, "") or set(cells[0]) <= set("-: "):
            continue
        if len(cells) != 4:
            found.append(f"{INDEX_FILE}:{number}: an index row has {len(cells)} cells, not 4")
            continue
        link = LINK.search(cells[0])
        if not link:
            found.append(f"{INDEX_FILE}:{number}: an index row's Doc cell links nothing")
            continue
        rows.append(Row(link.group(1), cells[1], cells[3], number))
    if not rows and not found:
        found.append(f"{INDEX_FILE}'s document index has no rows")
    return rows, found


def doc_files(root: Path) -> list[str]:
    docs = root / "docs"
    html = docs / "html"
    return sorted(
        p.relative_to(root).as_posix()
        for p in docs.rglob("*.md")
        if html not in p.parents
    )


def adr_numbers(cell: str) -> tuple[list[int], list[tuple[int, int]]]:
    """Every ADR a cell names, and the ranges among them."""
    named: list[int] = []
    ranges: list[tuple[int, int]] = []
    for match in ADR_TOKEN.finditer(cell):
        low = int(match.group(1))
        if match.group(2):
            high = int(match.group(2))
            ranges.append((low, high))
            # A backwards range is reported by the caller; still name its ends.
            named.extend(range(min(low, high), max(low, high) + 1))
        else:
            named.append(low)
    return named, ranges


def status_line(text: str) -> str | None:
    header = "\n".join(text.splitlines()[:HEADER_LINES])
    match = STATUS_LINE.search(header)
    return (match.group(1) or match.group(2)) if match else None


def problems(root: Path) -> list[str]:
    claude = root / INDEX_FILE
    if not claude.is_file():
        return [f"there is no {INDEX_FILE} to hold the document index"]
    rows, found = index_rows(claude.read_text(encoding="utf-8"))

    decisions_path = root / "docs" / "project_notes" / "DECISIONS.md"
    decisions_text = decisions_path.read_text(encoding="utf-8") if decisions_path.is_file() else ""
    existing = {int(n) for n in ADR_HEADING.findall(decisions_text)} if decisions_text else set()
    vocabulary = ", ".join(STATUS_WORDS)

    # 1. Every row points at something that exists.
    for row in rows:
        if not (root / row.path).exists():
            found.append(f"{INDEX_FILE}:{row.line}: the index links {row.path}, which does not exist")

    # 2. Every document has a row: its own, or a directory row above it.
    files = {row.path for row in rows}
    folders = [row.path.rstrip("/") + "/" for row in rows if (root / row.path).is_dir()]
    for doc in doc_files(root):
        if doc not in files and not any(doc.startswith(f) for f in folders):
            found.append(
                f"{doc} has no row in {INDEX_FILE}'s document index; add one "
                "(subsystem, ADR, one-line description, build state)"
            )

    # 3. The ADR cells.
    for row in rows:
        named, ranges = adr_numbers(row.adrs)
        where = f"{INDEX_FILE}:{row.line} ({row.path})"
        for low, high in ranges:
            if low > high:
                found.append(f"{where}: the range ADR-{low:03d}…{high:03d} runs backwards")
        for number in sorted(set(named) - existing):
            found.append(f"{where}: names ADR-{number:03d}, which DECISIONS.md does not have")
        if row.path == "docs/project_notes/DECISIONS.md":
            for number in sorted(existing - set(named)):
                found.append(
                    f"{where}: omits ADR-{number:03d}, which DECISIONS.md records; "
                    "its range must name every decision"
                )
        target = root / row.path
        if ranges and target.is_file():
            # The last ADR the cell names at all: `ADR-001…018, ADR-020` covers 020.
            end = max(named)
            cited = {int(n) for n in ADR_CITED.findall(target.read_text(encoding="utf-8"))}
            for number in sorted(n for n in cited if n > end and n in existing):
                found.append(
                    f"{where}: the document cites ADR-{number:03d}, past its range's end "
                    f"ADR-{end:03d}; the range is stale"
                )

    # 4. DECISIONS.md's own index table names exactly the ADR headings it has.
    if decisions_text and DECISIONS_TABLE:
        tabled = {int(n) for n in ADR_TABLE_ROW.findall(decisions_text)}
        for number in sorted(existing - tabled):
            found.append(
                f"docs/project_notes/DECISIONS.md: ADR-{number:03d} has a heading but no row "
                "in the table at the top of the file"
            )
        for number in sorted(tabled - existing):
            found.append(
                f"docs/project_notes/DECISIONS.md: ADR-{number:03d} has a row in the table at "
                "the top of the file but no heading"
            )

    # 5. The Status vocabulary, in the documents and in the rows.
    doc_status: dict[str, str] = {}
    for doc in doc_files(root):
        line = status_line((root / doc).read_text(encoding="utf-8"))
        if line is None:
            if doc.count("/") == 1 and doc not in NO_STATUS:
                found.append(f"{doc} has no **Status:** line in its header")
            continue
        word = first_word(line)
        doc_status[doc] = word
        if word not in STATUS_WORDS:
            found.append(
                f'{doc}: its Status line opens with "{word}", which is not one of {vocabulary}'
            )
    for row in rows:
        word = first_word(row.status)
        where = f"{INDEX_FILE}:{row.line} ({row.path})"
        if word not in STATUS_WORDS:
            found.append(f'{where}: its Status opens with "{word}", which is not one of {vocabulary}')
        elif row.path in doc_status and doc_status[row.path] in STATUS_WORDS and doc_status[row.path] != word:
            found.append(
                f'{where}: the index says "{word}" and the document says '
                f'"{doc_status[row.path]}"; change both in the same PR'
            )
    return found


SKIP_DIRS = {".git", "node_modules", "target", "build", "dist", ".claude"}


def nul_problems(root: Path) -> list[str]:
    """One line for each `.md` file under `root` that holds a NUL byte."""
    found = []
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [d for d in dirnames if d not in SKIP_DIRS]
        for name in filenames:
            path = Path(dirpath) / name
            if name.endswith(".md") and b"\x00" in path.read_bytes():
                found.append(
                    f"{path.relative_to(root).as_posix()} holds a NUL byte; "
                    "write the escape \\0 in backticks instead"
                )
    return sorted(found)


def main(argv: list[str]) -> int:
    if argv[1:2] in (["-h"], ["--help"]):
        print(__doc__)
        return 0
    if len(argv) > 2 or argv[1:2] and argv[1].startswith("-"):
        print("usage: scripts/check_docs_index.py [repo-root]", file=sys.stderr)
        return 64
    root = Path(argv[1]) if len(argv) > 1 else DEFAULT_ROOT
    found = problems(root) + nul_problems(root)
    for problem in found:
        print(problem)
    if not found:
        print(f"ok: {INDEX_FILE}'s document index agrees with docs/ and DECISIONS.md")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
