#!/bin/bash
# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
# Fail when a log holds a secret: a test canary or a secret's shape. scripts/lib/secret_leak.py holds the usage, the
# exit statuses and the logic.
here="$(cd "$(dirname "$0")" && pwd)"
exec python3 "$here/lib/secret_leak.py" "$@"
