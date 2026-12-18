#!/usr/bin/env python3
# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
# First written in md1; an `md1-…` id below is a bead in md1's tracker.
"""Tests for scripts/check_docs_index.py (md1-e832), in vbx's shape.

Each rule is shown to fire on a tree that breaks it and to stay quiet on one
that does not, and the real repository is checked last. Needs only Python.
Run with:

  python3 scripts/test_check_docs_index.py
"""

from __future__ import annotations

import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_docs_index  # noqa: E402

INDEX = """# Project

## Document index

| Document | ADR | Description | State |
|---|---|---|---|
| [docs/GUIDE.md](docs/GUIDE.md) | ADR-001…002 | The guide | Built — the guide |
| [docs/SURVEY.md](docs/SURVEY.md) | ADR-003 | A survey | Accepted as ADR-003 |
| [docs/project_notes/DECISIONS.md](docs/project_notes/DECISIONS.md) | ADR-001…003 | Decisions | Accepted |
| [docs/project_notes/bugs/](docs/project_notes/bugs/) | — | Bug log | Living |

## Next section
"""

DECISIONS = (
    "# Decisions\n\n"
    "| ADR | Decision | Status |\n"
    "|---|---|---|\n"
    "| [ADR-001](#adr-001-one) | One | Accepted |\n"
    "| [ADR-002](#adr-002-two) | Two | Accepted |\n"
    "| [ADR-003](#adr-003-three) | Three | Accepted |\n"
    "\n"
    "## ADR-001: One\n\nText.\n\n## ADR-002: Two\n\n"
    "Cites ADR-003.\n\n## ADR-003: Three\n"
)

GOOD = {
    check_docs_index.INDEX_FILE: INDEX,
    "docs/GUIDE.md": "# Guide\n\n**Status:** Built — the guide, per ADR-002\n\nBody cites ADR-001.\n",
    "docs/SURVEY.md": "# Survey\n\n**Status:** **Accepted as\n[ADR-003](x)**\n",
    "docs/project_notes/DECISIONS.md": DECISIONS,
    "docs/project_notes/bugs/README.md": "# Bugs\n",
    "docs/project_notes/bugs/2026-09-20-one.md": "# 2026-09-20 — One\n",
    # The rendered site is output, not a document.
    "docs/html/STRAY.md": "# not a doc\n",
}


class CheckDocsIndexTests(unittest.TestCase):
    def check(self, changes: dict[str, str | None]) -> list[str]:
        files = {**GOOD, **changes}
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for path, text in files.items():
                if text is None:
                    continue
                (root / path).parent.mkdir(parents=True, exist_ok=True)
                (root / path).write_text(text, encoding="utf-8")
            return check_docs_index.problems(root)

    def assertFlags(self, changes: dict[str, str | None], fragment: str) -> None:
        found = self.check(changes)
        self.assertTrue(any(fragment in p for p in found), f"{fragment!r} not in {found}")

    def index_with(self, old: str, new: str) -> dict[str, str]:
        self.assertIn(old, INDEX)
        return {check_docs_index.INDEX_FILE: INDEX.replace(old, new)}

    def test_a_consistent_tree_passes(self):
        self.assertEqual(self.check({}), [])

    # --- rows and documents ---

    def test_a_document_with_no_row(self):
        self.assertFlags({"docs/NEW.md": "# New\n\n**Status:** Proposed\n"}, "docs/NEW.md has no row")

    def test_a_nested_document_with_no_row(self):
        self.assertFlags({"docs/project_notes/KEY_FACTS.md": "# Facts\n"}, "KEY_FACTS.md has no row")

    def test_a_directory_row_covers_what_is_under_it(self):
        self.assertEqual(self.check({"docs/project_notes/bugs/2026-09-21-two.md": "# x\n"}), [])

    def test_a_row_whose_path_does_not_exist(self):
        self.assertFlags({"docs/SURVEY.md": None}, "links docs/SURVEY.md, which does not exist")

    def test_a_missing_index_section(self):
        self.assertFlags(self.index_with("## Document index", "## Documents"), 'no "## Document index"')

    # --- ADR ranges ---

    def test_a_row_naming_an_adr_that_does_not_exist(self):
        self.assertFlags(
            self.index_with("| ADR-003 | A survey", "| ADR-004 | A survey"),
            "names ADR-004, which DECISIONS.md does not have",
        )

    def test_a_range_running_past_the_decisions(self):
        self.assertFlags(
            self.index_with("| ADR-001…002 |", "| ADR-001…005 |"), "names ADR-005, which DECISIONS.md"
        )

    def test_a_range_running_backwards(self):
        self.assertFlags(self.index_with("| ADR-001…002 |", "| ADR-002…001 |"), "runs backwards")

    def test_the_decisions_row_omitting_a_decision(self):
        self.assertFlags(
            self.index_with("| ADR-001…003 | Decisions", "| ADR-001…002 | Decisions"),
            "omits ADR-003, which DECISIONS.md records",
        )

    def test_a_new_decision_the_index_has_not_caught_up_with(self):
        self.assertFlags(
            {"docs/project_notes/DECISIONS.md": DECISIONS + "\n## ADR-004: Four\n"}, "omits ADR-004"
        )

    def test_a_range_row_whose_document_cites_past_its_end(self):
        self.assertFlags(
            {"docs/GUIDE.md": GOOD["docs/GUIDE.md"] + "\nNow also ADR-003.\n"},
            "cites ADR-003, past its range's end ADR-002; the range is stale",
        )

    def test_an_adr_named_after_the_range_extends_it(self):
        changes = self.index_with("| ADR-001…002 |", "| ADR-001…002, ADR-003 |")
        changes["docs/GUIDE.md"] = GOOD["docs/GUIDE.md"] + "\nNow also ADR-003.\n"
        self.assertEqual(self.check(changes), [])

    # --- DECISIONS.md's own index table ---

    @mock.patch.object(check_docs_index, "DECISIONS_TABLE", True)
    def test_decisions_table_missing_a_headings_row(self):
        changes = self.index_with("| ADR-001…003 | Decisions", "| ADR-001…004 | Decisions")
        changes["docs/project_notes/DECISIONS.md"] = DECISIONS + "\n## ADR-004: Four\n"
        self.assertFlags(changes, "ADR-004 has a heading but no row in the table at the top of the file")

    @mock.patch.object(check_docs_index, "DECISIONS_TABLE", True)
    def test_decisions_table_row_with_no_heading(self):
        decisions = DECISIONS.replace(
            "| [ADR-003](#adr-003-three) | Three | Accepted |\n",
            "| [ADR-003](#adr-003-three) | Three | Accepted |\n"
            "| [ADR-099](#adr-099-nine) | Nine | Accepted |\n",
        )
        self.assertFlags(
            {"docs/project_notes/DECISIONS.md": decisions},
            "ADR-099 has a row in the table at the top of the file but no heading",
        )

    # --- the Status vocabulary ---

    def test_a_status_line_outside_the_vocabulary(self):
        self.assertFlags(
            {"docs/GUIDE.md": "# Guide\n\n**Status:** Shipped — done\n"},
            'Status line opens with "Shipped"',
        )

    def test_a_row_status_outside_the_vocabulary(self):
        self.assertFlags(self.index_with("| Built — the guide |", "| Done — built |"), 'Status opens with "Done"')

    def test_a_top_level_document_without_a_status_line(self):
        self.assertFlags({"docs/GUIDE.md": "# Guide\n\nNo status.\n"}, "docs/GUIDE.md has no **Status:** line")

    def test_a_row_disagreeing_with_its_document(self):
        self.assertFlags(
            self.index_with("| Built — the guide |", "| Proposed — nothing built |"),
            'the index says "Proposed" and the document says "Built"',
        )

    def test_every_word_in_the_vocabulary_is_accepted(self):
        for word in check_docs_index.STATUS_WORDS:
            changes = self.index_with("| Built — the guide |", f"| {word} — x |")
            changes["docs/GUIDE.md"] = f"# Guide\n\n**Status:** {word} — x, ADR-001\n"
            self.assertEqual(self.check(changes), [], word)

    # --- vbx's shapes: CLAUDE.md, `## ADR-0xx —` headings, table-form Status ---

    def test_without_the_table_check_a_tableless_decisions_file_passes(self):
        tableless = DECISIONS[DECISIONS.index("## ADR-001"):]
        self.assertEqual(self.check({"docs/project_notes/DECISIONS.md": "# Decisions\n\n" + tableless}), [])

    def test_an_em_dash_adr_heading_counts_as_a_decision(self):
        decisions = DECISIONS.replace("## ADR-003: Three", "## ADR-003 — Three")
        self.assertEqual(self.check({"docs/project_notes/DECISIONS.md": decisions}), [])
        self.assertFlags(
            {"docs/project_notes/DECISIONS.md": decisions.replace("## ADR-003 — Three", "## ADR-003 Three")},
            "names ADR-003, which DECISIONS.md does not have",
        )

    def test_a_table_form_status_is_read(self):
        table = "# Guide\n\n| | |\n|---|---|\n| **Status** | Built — the guide |\n"
        self.assertEqual(self.check({"docs/GUIDE.md": table}), [])
        self.assertFlags(
            {"docs/GUIDE.md": table.replace("Built — the guide", "Implemented — the guide")},
            'Status line opens with "Implemented"',
        )

    def test_documents_without_a_status_by_design_are_exempt(self):
        for doc in sorted(check_docs_index.NO_STATUS):
            changes = self.index_with("| [docs/GUIDE.md]", f"| [{doc}]({doc}) | — | x | Living |\n| [docs/GUIDE.md]")
            changes[doc] = "# No status here\n"
            self.assertEqual(self.check(changes), [], doc)
        self.assertFlags({"docs/OTHER.md": "# Other\n"}, "docs/OTHER.md has no **Status:** line")

    # --- NUL bytes (pl1-mxxj) ---

    def nul_in(self, files: dict[str, bytes]) -> list[str]:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for path, data in files.items():
                (root / path).parent.mkdir(parents=True, exist_ok=True)
                (root / path).write_bytes(data)
            return check_docs_index.nul_problems(root)

    def test_a_markdown_file_with_a_nul_byte(self):
        found = self.nul_in({"docs/A.md": b"domain \"x\x00\"\n", "docs/B.md": b"clean\n"})
        self.assertEqual(len(found), 1)
        self.assertIn("docs/A.md holds a NUL byte", found[0])

    def test_a_nul_outside_markdown_or_in_a_skipped_directory_is_ignored(self):
        self.assertEqual(
            self.nul_in({"x.bin": b"\x00", "web/node_modules/p/R.md": b"\x00"}), []
        )

    # --- the real repository ---

    def test_no_real_markdown_file_holds_a_nul_byte(self):
        self.assertEqual(check_docs_index.nul_problems(check_docs_index.DEFAULT_ROOT), [])

    def test_the_real_index_agrees_with_the_real_docs(self):
        self.assertEqual(check_docs_index.problems(check_docs_index.DEFAULT_ROOT), [])


if __name__ == "__main__":
    unittest.main()
