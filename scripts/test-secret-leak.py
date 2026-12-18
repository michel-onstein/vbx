#!/usr/bin/env python3
# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
"""The secret-leak check (scripts/check-secret-leak.sh): what it finds, what it leaves alone, and that it never shows
the secret. That the packaging dry runs pass through it is asserted in scripts/test-packaging.py.

Run: python3 scripts/test-secret-leak.py
"""

import io
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts" / "lib"))
import secret_leak  # noqa: E402

# What a test log may hold that is a secret, each with the kind it must be found as. The values are made up.
LEAKS = {
    "canary": 'session created {"sessionId":"vbx-canary-session-7f3a"}',
    "private key": "-----BEGIN OPENSSH PRIVATE KEY-----",
    "bearer token": "GET /v1/companies Authorization: Bearer Zm9vYmFyYmF6cXV1eDEyMzQ1Ng",
    "password in URL": "connecting to postgres://vbx_app:hunter2hunter2@db:5432/vbx",
    "JSON web token": "id_token=eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxMjM0NTYifQ.c2lnbmF0dXJlLWJ5dGVz",
    "secret field": '{"level":30,"msg":"login","password":"correct-horse-battery"}',
    "cookie": "set-cookie: __Host-vbx_session=k2Vb9xQm4TzR8wLp3NcY; Path=/; Secure; HttpOnly",
}

# What a test log holds every day that only looks like one.
CLEAN = [
    "connecting to postgres://postgres@127.0.0.1:55432/postgres",
    "connecting to postgres://vbx_app:@127.0.0.1:55432/vbx_test_template",
    '{"level":30,"msg":"login","password":"[redacted]"}',
    "password: ***",
    '{"password":null,"token":""}',
    "token=<hidden>",
    " ✓ src/db/database.test.ts (6 tests) 12ms",
    "Bearer token missing",
    "secret_key: true",
    "https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz",
]


class FindTests(unittest.TestCase):
    def test_each_kind_of_secret_is_found_as_itself(self):
        for kind, line in LEAKS.items():
            with self.subTest(kind=kind):
                self.assertIn(kind, [leak.kind for leak in secret_leak.find(line)])

    def test_what_only_looks_like_a_secret_is_not(self):
        for line in CLEAN:
            with self.subTest(line=line):
                self.assertEqual(secret_leak.find(line), [])

    def test_it_reports_the_line_and_sees_through_colour_codes(self):
        self.assertEqual(secret_leak.find("ok\nuser vbx-canary-name\n"), [secret_leak.Leak(2, "canary")])
        coloured = "ok\n\x1b[31mvbx-\x1b[1mcanary-name\x1b[0m\n"
        self.assertEqual(secret_leak.find(coloured), [secret_leak.Leak(2, "canary")])

    def test_redacting_leaves_no_secret_and_keeps_the_rest(self):
        text = "\n".join(LEAKS.values())
        redacted = secret_leak.redact(text)
        self.assertEqual(secret_leak.find(redacted), [])
        for value in ("7f3a", "Zm9vYmFy", "hunter2", "correct-horse", "k2Vb9xQm", "c2lnbmF0"):
            self.assertNotIn(value, redacted)
        self.assertIn("connecting to <password in URL redacted>db:5432/vbx", redacted)


class CommandTests(unittest.TestCase):
    def run_main(self, argv, stdin=""):
        said = []
        status = secret_leak.main(argv, stdin=io.StringIO(stdin), say=said.append)
        return status, said

    def test_a_file_with_a_secret_fails_naming_the_line_and_never_the_value(self):
        with tempfile.NamedTemporaryFile("w", suffix=".log", delete=False) as log:
            log.write("fine\n" + LEAKS["password in URL"] + "\n")
        self.addCleanup(os.unlink, log.name)
        status, said = self.run_main([log.name])
        self.assertEqual(status, 1)
        self.assertEqual(said, [f"secret leak: {log.name}:2: password in URL"])

    def test_clean_standard_input_passes(self):
        self.assertEqual(self.run_main([], "\n".join(CLEAN)), (0, []))

    def test_an_unreadable_file_fails_and_a_bad_option_is_64(self):
        self.assertEqual(self.run_main(["/no/such/file"])[0], 1)
        script = ROOT / "scripts" / "check-secret-leak.sh"
        result = subprocess.run([str(script), "--nope"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 64)
        self.assertEqual(subprocess.run([str(script), "--help"], capture_output=True).returncode, 0)


if __name__ == "__main__":
    unittest.main()
