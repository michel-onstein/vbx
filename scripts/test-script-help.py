#!/usr/bin/env python3
"""Every scripts/*.sh answers --help with its own header, and only its header.

Four scripts once printed their header by hard-coded line numbers, and two of the
ranges had drifted: `release.sh --help` and `signing-setup.sh --help` ended with the
literal line `set -euo pipefail`. Four more answered --help with "unknown option".

    python3 scripts/test-script-help.py
"""

from __future__ import annotations

import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCRIPTS = sorted((ROOT / "scripts").glob("*.sh"))


class HelpTests(unittest.TestCase):
    def test_scripts_found(self) -> None:
        self.assertGreater(len(SCRIPTS), 8)

    def test_every_script_answers_help(self) -> None:
        for script in SCRIPTS:
            for flag in ("--help", "-h"):
                with self.subTest(script=script.name, flag=flag):
                    run = subprocess.run(
                        [str(script), flag], capture_output=True, text=True, timeout=60
                    )
                    self.assertEqual(run.returncode, 0, run.stderr)
                    self.assertTrue(run.stdout.strip(), "help printed nothing")
                    for line in run.stdout.splitlines():
                        self.assertNotIn("set -", line, "help runs past the header")
                        self.assertFalse(line.startswith("#!"), "help includes the shebang")


if __name__ == "__main__":
    unittest.main()
