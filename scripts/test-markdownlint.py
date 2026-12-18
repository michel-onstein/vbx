#!/usr/bin/env python3
"""Tests for the Markdown lint step, which needs no network or node.

`scripts/markdownlint.sh` trusts `scripts/lib/lint_summary.py` to tell a clean
run from one that linted nothing — markdownlint-cli2 exits 0 for both — so the
summary's verdicts are checked here against logs in the linter's own format.
The configuration is checked too: a generated file the lint does not skip turns
every regeneration red, and one it skips that is *not* generated goes unlinted.

    python3 scripts/test-markdownlint.py
"""

from __future__ import annotations

import contextlib
import io
import json
import re
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts" / "lib"))

import lint_summary  # noqa: E402


def run(log_text: str) -> tuple[int, str, str]:
    with tempfile.NamedTemporaryFile("w", suffix=".log", delete=False) as log:
        log.write(log_text)
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        status = lint_summary.main(["lint_summary.py", log.name])
    Path(log.name).unlink()
    return status, out.getvalue(), err.getvalue()


class LintSummaryTests(unittest.TestCase):
    def test_clean_run_passes(self):
        status, out, _ = run("markdownlint-cli2 v0.23.3\nLinting: 9 files\nSummary: 0 issues in 0 files\n")
        self.assertEqual(status, 0)
        self.assertIn("9 files linted, 0 issues", out)

    def test_issues_fail(self):
        status, out, _ = run("Linting: 9 files\nSummary: 2 issues in 1 file\nREADME.md:1 error MD041\n")
        self.assertEqual(status, 1)
        self.assertIn("2 issues", out)

    def test_no_file_linted_fails(self):
        status, _, err = run("Linting: 0 files\nSummary: 0 issues in 0 files\n")
        self.assertEqual(status, 1)
        self.assertIn("matched nothing", err)

    def test_missing_linting_line_fails(self):
        # The linter printed its usage, say, because it ran outside the checkout.
        status, _, err = run("Usage: markdownlint-cli2 glob0 [glob1] ...\n")
        self.assertEqual(status, 1)
        self.assertIn("linted nothing", err)

    def test_usage_error(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(lint_summary.main(["lint_summary.py"]), 64)


def load_config() -> dict:
    text = (ROOT / ".markdownlint-cli2.jsonc").read_text()
    # Strip // comments that start a line; the file has no trailing ones inside strings.
    return json.loads(re.sub(r"(?m)^\s*//.*$", "", text))


class ConfigTests(unittest.TestCase):
    def test_generated_markdown_is_skipped(self):
        ignores = load_config()["ignores"]
        for generated in ("Resources/ACKNOWLEDGEMENTS.md", "docs/RELEASES.md"):
            self.assertIn(generated, ignores, f"{generated} is generated and must not be linted")

    def test_every_ignore_names_something_or_a_tree(self):
        # A stale literal path would silently stop meaning anything.
        for pattern in load_config()["ignores"]:
            if "*" not in pattern:
                self.assertTrue((ROOT / pattern).exists(), f"ignore {pattern!r} names no file")

    def test_version_is_pinned_exactly(self):
        version = (ROOT / "scripts" / "lib" / "markdownlint-cli2.version").read_text().strip()
        self.assertRegex(version, r"^\d+\.\d+\.\d+$")


if __name__ == "__main__":
    unittest.main()
