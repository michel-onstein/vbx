# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
"""Find secrets in what a script or test printed.

usage: check-secret-leak.sh [FILE...]

Reads each FILE, or standard input when none is named, and fails when a line holds a secret: a test canary, or the
shape of a secret that should never be logged. It prints where and what kind, never the secret itself.

`scripts/test-packaging.py` runs the same check over everything the signing and packaging dry runs print — the
scripts that handle the notary key and the signing identities. A test that handles a secret (a password, a token, a
key, a session id) gives it a value containing CANARY, `vbx-canary-`, so that the value is found wherever
it leaks, whatever its shape. The kinds:

  canary            vbx-canary-…, a test's secret
  private key       a PEM private key's opening line
  bearer token      `Bearer <token>`, an Authorization header's value
  password in URL   scheme://user:password@host
  JSON web token    three base64url parts, the first two opening `eyJ`
  secret field      password=…, "client_secret": "…" and the like, with a value that is not visibly masked
  cookie            a Cookie or Set-Cookie header with a long value

Exit status: 0 nothing found; 1 a secret found, or a file that could not be read; 64 bad arguments.
"""

import os
import re
import sys
from pathlib import Path
from typing import NamedTuple

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from shell import Parser  # noqa: E402

CANARY = "vbx-canary-"
ANSI = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")
SECRET_KEYS = (r"password|passwd|passphrase|secret|client_secret|api_?key|access_?token|refresh_?token|"
               r"session_?id|private_?key|totp_?seed")
KINDS = (
    ("canary", re.compile(re.escape(CANARY) + r"[A-Za-z0-9_.-]*")),
    ("private key", re.compile(r"-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----")),
    ("bearer token", re.compile(r"\b[Bb]earer\s+[A-Za-z0-9._~+/-]{12,}=*")),
    ("password in URL", re.compile(r"\b[A-Za-z][A-Za-z0-9+.-]*://[^\s:/@\"']+:[^\s@/\"']+@")),
    ("JSON web token", re.compile(r"\beyJ[A-Za-z0-9_-]{6,}\.eyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}")),
    # A value that is visibly masked ([redacted], ***, <hidden>), empty or a placeholder is no leak.
    ("secret field", re.compile(r"[\"']?\b(?:" + SECRET_KEYS + r")[\"']?\s*[:=]\s*[\"']?(?![\[<*\"'\s]|null\b|"
                                r"undefined\b|true\b|false\b)[^\s\"',;}]{8,}", re.I)),
    ("cookie", re.compile(r"\b(?:set-)?cookie:\s*[^=\s;]+=[^;\s]{16,}", re.I)),
)


class Leak(NamedTuple):
    line: int  # 1-based
    kind: str


def find(text):
    """Every leak in `text`, one per kind per line, in order."""
    leaks = []
    for number, line in enumerate(ANSI.sub("", text).splitlines(), 1):
        leaks.extend(Leak(number, kind) for kind, pattern in KINDS if pattern.search(line))
    return leaks


def redact(text):
    """`text` with every match replaced by `<kind redacted>`, so that a failure's output can be shown."""
    text = ANSI.sub("", text)
    for kind, pattern in KINDS:
        text = pattern.sub(f"<{kind} redacted>", text)
    return text


def describe(leaks, where):
    return [f"{where}:{leak.line}: {leak.kind}" for leak in leaks]


def main(argv, stdin=sys.stdin, say=print):
    if any(arg in ("-h", "--help") for arg in argv):
        print(__doc__.strip())
        return 0
    parser = Parser(prog="check-secret-leak.sh", tag="check-secret-leak")
    parser.add_argument("files", nargs="*")
    args = parser.parse_args(argv)
    found = []
    for name in args.files or ["-"]:
        try:
            text = stdin.read() if name == "-" else Path(name).read_text(encoding="utf-8", errors="replace")
        except OSError as failure:
            say(f"check-secret-leak: cannot read {name}: {failure}")
            return 1
        found.extend(describe(find(text), "stdin" if name == "-" else name))
    for line in found:
        say(f"secret leak: {line}")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
