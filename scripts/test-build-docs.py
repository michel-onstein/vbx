#!/usr/bin/env python3
"""Tests for scripts/build-docs.py link handling (vbx-4hmx)."""

import importlib.util
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("build_docs", HERE / "build-docs.py")
build_docs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(build_docs)

PAGES = frozenset({"README", "VBX_DESIGN"})


class RewriteLinks(unittest.TestCase):
    def test_rendered_page_becomes_html(self):
        out = build_docs.rewrite_links('<a href="VBX_DESIGN.md#x">', PAGES)
        self.assertEqual(out, '<a href="VBX_DESIGN.html#x">')

    def test_unrendered_markdown_stays_markdown_and_climbs_out_of_html(self):
        out = build_docs.rewrite_links('<a href="project_notes/DECISIONS.md#adr-1">', PAGES)
        self.assertEqual(out, '<a href="../project_notes/DECISIONS.md#adr-1">')

    def test_html_prefix_is_flattened(self):
        out = build_docs.rewrite_links('<a href="html/index.html">', PAGES)
        self.assertEqual(out, '<a href="index.html">')

    def test_external_links_untouched(self):
        src = '<a href="https://x.dev/a.md">'
        self.assertEqual(build_docs.rewrite_links(src, PAGES), src)


class DeadLinks(unittest.TestCase):
    def test_flags_missing_relative_target_only(self):
        with tempfile.TemporaryDirectory() as raw:
            d = Path(raw)
            (d / "A.html").write_text(
                '<a href="B.html">b</a><a href="gone.html#x">g</a>'
                '<a href="#top">t</a><a href="https://e.com/z">e</a>'
            )
            (d / "B.html").write_text("")
            self.assertEqual(build_docs.dead_links(d / "A.html"), ["gone.html#x"])


if __name__ == "__main__":
    unittest.main()
