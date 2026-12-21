#!/usr/bin/env python3
"""Capture bv's self-description output into the engine.

    python3 scripts/vendor-selfdescribe.py           # regenerate Engine/bridge/engine/selfdescribe
    python3 scripts/vendor-selfdescribe.py --check   # prove the captures match bv
    python3 scripts/vendor-selfdescribe.py --bv PATH # use this bv binary

bv's --robot-capabilities, --robot-schema, --robot-docs and --robot-help print
static text: tables written in cmd/bv/main.go, which is package main and so
cannot be imported. vbx carries what bv prints instead, captured from the bv
at the engine's beads_viewer version (the one in go.mod), and serves it from
the engine (selfdescribe.go). Nothing in them depends on a workspace.

bv is run with SOURCE_DATE_EPOCH=1, so every `generated_at` is the sentinel
1970-01-01T00:00:01Z, which the engine replaces with the real clock per call.
Each capture is stored without its trailing newline, as an engine payload is.

`--check` regenerates in memory and fails on any difference, and on a bv whose
version is not the engine's: a capture from another version would be bv's
changes read as vbx's, which is what the parity check's version gate is for.
"""

from __future__ import annotations

import argparse
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
GOMOD = ROOT / "Engine" / "bridge" / "go.mod"
DEST = ROOT / "Engine" / "bridge" / "engine" / "selfdescribe"
MODULE = "github.com/Dicklesworthstone/beads_viewer"

# file name -> bv arguments. The docs topics are bv's own list.
CAPTURES = {
    "capabilities.json": ["--robot-capabilities"],
    "schema.json": ["--robot-schema"],
    "help.txt": ["--robot-help"],
    **{f"docs_{topic}.json": ["--robot-docs", topic]
       for topic in ("guide", "commands", "examples", "env", "exit-codes", "all")},
}


def engine_version() -> str:
    match = re.search(rf"^\s*(?:require\s+)?{re.escape(MODULE)}\s+(v\S+)", GOMOD.read_text(), re.M)
    if not match:
        sys.exit(f"{GOMOD}: no {MODULE} requirement")
    return match.group(1)


def capture(bv: str, arguments: list[str], cwd: Path) -> str:
    environment = {"PATH": "/usr/bin:/bin", "SOURCE_DATE_EPOCH": "1", "HOME": str(cwd)}
    result = subprocess.run([bv, *arguments], cwd=cwd, env=environment,
                            capture_output=True, text=True, timeout=120)
    if result.returncode != 0:
        sys.exit(f"bv {' '.join(arguments)} exited {result.returncode}: {result.stderr.strip()}")
    return result.stdout.removesuffix("\n")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--check", action="store_true", help="fail if the captures differ from bv")
    parser.add_argument("--bv", default=shutil.which("bv"), help="the bv binary (default: on PATH)")
    args = parser.parse_args()
    if not args.bv:
        sys.exit("bv is not on the PATH; pass --bv")

    wanted = engine_version()
    reported = subprocess.run([args.bv, "--version"], capture_output=True, text=True).stdout
    if wanted not in reported.split():
        sys.exit(f"{args.bv} is {reported.strip()!r}; the engine is built on {wanted}")

    with tempfile.TemporaryDirectory() as scratch:
        captured = {name: capture(args.bv, arguments, Path(scratch))
                    for name, arguments in CAPTURES.items()}

    if args.check:
        stale = [name for name, text in captured.items()
                 if not (DEST / name).exists() or (DEST / name).read_text() != text]
        extra = sorted(p.name for p in DEST.glob("*") if p.name not in captured) if DEST.exists() else []
        if stale or extra:
            sys.exit(f"selfdescribe captures differ from bv {wanted}: {stale + extra}; "
                     "run scripts/vendor-selfdescribe.py")
        print(f"selfdescribe: {len(captured)} captures match bv {wanted}")
        return 0

    DEST.mkdir(parents=True, exist_ok=True)
    for name, text in captured.items():
        (DEST / name).write_text(text)
    print(f"selfdescribe: wrote {len(captured)} captures from bv {wanted}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
