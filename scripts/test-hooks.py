#!/usr/bin/env python3
"""Tests for scripts/git-hooks/pre-commit, installed by scripts/install-hooks.sh.

The hook refuses a commit on `main` in the primary checkout, which every
session shares, and lets one through in a linked worktree, on any other branch,
or with VBX_ALLOW_MAIN_COMMIT=1. Each case runs against a scratch repository
with the hooks installed the way install-hooks.sh installs them.

    python3 scripts/test-hooks.py
"""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


def git(cwd: Path, *args: str, env: dict[str, str] | None = None) -> subprocess.CompletedProcess:
    return subprocess.run(["git", *args], cwd=cwd, capture_output=True, text=True,
                          env={**os.environ, **(env or {})})


class PreCommitTests(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.repo = self.tmp / "repo"
        (self.repo / "scripts").mkdir(parents=True)
        shutil.copytree(ROOT / "scripts" / "git-hooks", self.repo / "scripts" / "git-hooks")
        shutil.copy2(ROOT / "scripts" / "install-hooks.sh", self.repo / "scripts" / "install-hooks.sh")
        git(self.repo, "init", "-q", "-b", "main")
        git(self.repo, "config", "user.email", "test@example.invalid")
        git(self.repo, "config", "user.name", "Test")
        installed = subprocess.run(["scripts/install-hooks.sh"], cwd=self.repo, capture_output=True, text=True)
        self.assertEqual(installed.returncode, 0, installed.stderr)
        git(self.repo, "add", "-A")
        # The first commit is the one deliberate exception, made as a release would.
        first = git(self.repo, "commit", "-q", "-m", "first", env={"VBX_ALLOW_MAIN_COMMIT": "1"})
        self.assertEqual(first.returncode, 0, first.stderr)

    def commit(self, cwd: Path, env: dict[str, str] | None = None) -> subprocess.CompletedProcess:
        (cwd / "change.txt").write_text(str(len(list(cwd.iterdir()))))
        git(cwd, "add", "change.txt")
        return git(cwd, "commit", "-q", "-m", "change", env=env)

    def test_main_in_the_shared_checkout_is_refused(self):
        result = self.commit(self.repo)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("refusing to commit on main in the shared checkout", result.stderr)

    def test_another_branch_in_the_shared_checkout_passes(self):
        git(self.repo, "switch", "-q", "-c", "topic")
        self.assertEqual(self.commit(self.repo).returncode, 0)

    def test_a_linked_worktree_passes(self):
        tree = self.repo / ".claude" / "worktrees" / "topic"
        added = git(self.repo, "worktree", "add", "-q", "-b", "topic", str(tree))
        self.assertEqual(added.returncode, 0, added.stderr)
        result = self.commit(tree)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_the_escape_hatch_lets_one_commit_through(self):
        self.assertEqual(self.commit(self.repo, env={"VBX_ALLOW_MAIN_COMMIT": "1"}).returncode, 0)
        self.assertNotEqual(self.commit(self.repo).returncode, 0)

    def test_install_hooks_points_at_the_tracked_directory(self):
        self.assertEqual(git(self.repo, "config", "--get", "core.hooksPath").stdout.strip(), "scripts/git-hooks")


class ReleaseCommitTests(unittest.TestCase):
    def test_version_bump_commits_on_main_through_the_escape_hatch(self):
        # version-bump.sh records the release notes on main itself; without the
        # variable the hook would refuse it wherever the hooks are installed.
        script = (ROOT / "scripts" / "version-bump.sh").read_text()
        commits = [line.strip() for line in script.splitlines() if line.strip().startswith(("git commit", "VBX_"))
                   and "git commit" in line]
        self.assertTrue(commits)
        for line in commits:
            self.assertTrue(line.startswith("VBX_ALLOW_MAIN_COMMIT=1 git commit"), line)


class FixtureStateIgnoreTests(unittest.TestCase):
    """bv's local state under a fixture is ignored; the tracked workspace.yaml is not (vbx-akjv)."""

    def ignored(self, path: str) -> bool:
        return git(ROOT, "check-ignore", "-q", path).returncode == 0

    def test_bv_state_is_ignored_at_any_depth(self):
        for path in (".bv/semantic/index.bvvi", ".bv/baseline.json",
                     "Fixtures/search/.bv/semantic/index-hash-384.bvvi",
                     "Fixtures/dropped/.bv/semantic/index-hash-384.bvvi",
                     "Fixtures/demo/.bv/baseline.json"):
            self.assertTrue(self.ignored(path), path)

    def test_shared_bv_configuration_stays_visible(self):
        for path in ("Fixtures/dropped-workspace/.bv/workspace.yaml", ".bv/recipes.yaml"):
            self.assertFalse(self.ignored(path), path)


if __name__ == "__main__":
    unittest.main()
