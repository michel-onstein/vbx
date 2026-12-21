#!/usr/bin/env bash
# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
#
# The one entry point for "does this checkout verify": every check CLAUDE.md's
# "Verify before committing" lists, run by name with its elapsed time and status,
# then a summary. Locally and in CI (.forgejo/workflows/verify.yml) it is the same
# command, so the two cannot drift (vbx-cbhs).
#
#   scripts/verify.sh                    # everything
#   scripts/verify.sh --fast             # the quick static checks only
#   scripts/verify.sh --only swift-test,gofmt   # just these steps
#   scripts/verify.sh --skip parity      # everything but these
#   scripts/verify.sh --linux            # the steps that need no macOS toolchain
#   scripts/verify.sh --list             # the steps, their lane and tags
#   scripts/verify.sh --help             # this text
#
# Steps run in two lanes at once. The static lane is every independent check, each
# in parallel. The build lane is what has to go in order: the engine archive, then
# `swift test`, then the parity check, which needs the archive and the built
# binaries. Exit status is 0 only when every step that ran passed; the log of a
# failed step is printed in full below the summary.
#
# Tags: `slow` steps are left out by --fast; `mac` steps need macOS (Swift, codesign,
# lipo) and are left out by --linux.
#
# The Python checks that render Markdown need the `markdown` package at the version
# in scripts/lib/markdown.version. `uv` supplies it when present; set VBX_PYTHON to
# a command of your own (word-split) to override.
#
# VBX_SWIFT_TEST_FLAGS is passed to `swift test`, word-split. CI sets it to
# --no-parallel: on a three-core runner the parallel suite starves the main
# actor, and the tests that bound a child's lifetime or wait on a file event
# outlast their limits (vbx-cbhs).
set -uo pipefail

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  sed -n '3,/^[^#]/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
  exit 0
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root" || exit 2

if [[ -n "${VBX_PYTHON:-}" ]]; then
  PY="$VBX_PYTHON"
elif command -v uv >/dev/null 2>&1; then
  PY="uv run --quiet --with markdown==$(tr -d '[:space:]' < scripts/lib/markdown.version) python3"
else
  PY="python3"
fi

# name|lane|tags|command. The command runs with the checkout root as its directory,
# in its own subshell, so a `cd` in one step cannot leak into the next.
STEPS=(
  "engine|build|slow,mac|./scripts/build-engine.sh --check"
  "swift-test|build|slow,mac|swift test \${VBX_SWIFT_TEST_FLAGS:-}"
  "parity|build|slow,mac|python3 scripts/parity-check.py"
  "icon|static|mac|./scripts/build-icon.sh --check"
  "notices|static||$PY scripts/build-notices.py --check"
  "packaging|static|slow,mac|$PY scripts/test-packaging.py"
  "secret-leak|static||python3 scripts/test-secret-leak.py"
  "release-notes|static||$PY scripts/release-notes.py --check"
  "docs-html|static||$PY scripts/build-docs.py --check"
  "test-build-docs|static||$PY scripts/test-build-docs.py"
  "markdownlint|static||./scripts/markdownlint.sh"
  "test-markdownlint|static||python3 scripts/test-markdownlint.py"
  "docs-index|static||python3 scripts/check_docs_index.py"
  "test-docs-index|static||python3 scripts/test_check_docs_index.py"
  "hooks|static||python3 scripts/test-hooks.py"
  "script-help|static||python3 scripts/test-script-help.py"
  "beads|static||python3 scripts/beads-check.py"
  "vendor-correlation|static||python3 scripts/vendor-correlation.py --check"
  "go-test|static|slow|cd Engine/bridge && go test ./..."
  "gofmt|static||out=\$(gofmt -l Engine/bridge) && { [ -z \"\$out\" ] || { echo \"gofmt would change:\"; echo \"\$out\"; exit 1; }; }"
  "test-parity-check|static||python3 scripts/test-parity-check.py"
)

field() { local IFS='|'; local -a f; read -r -a f <<<"$1"; case $2 in
  name) echo "${f[0]}";; lane) echo "${f[1]}";; tags) echo "${f[2]}";; esac; }
command_of() { echo "${1#*|*|*|}"; }

only="" skip="" fast=0 linux=0 list=0
while (($#)); do
  case "$1" in
    --fast) fast=1;;
    --linux) linux=1;;
    --list) list=1;;
    --only) only=",$2,"; shift;;
    --skip) skip=",$2,"; shift;;
    *) echo "verify.sh: unknown argument '$1' (see --help)" >&2; exit 2;;
  esac
  shift
done

selected=()
for step in "${STEPS[@]}"; do
  name=$(field "$step" name); tags=",$(field "$step" tags),"
  [[ -n "$only" && "$only" != *",$name,"* ]] && continue
  [[ -n "$skip" && "$skip" == *",$name,"* ]] && continue
  ((fast)) && [[ "$tags" == *,slow,* ]] && continue
  ((linux)) && [[ "$tags" == *,mac,* ]] && continue
  selected+=("$step")
done

if ((list)); then
  for step in "${STEPS[@]}"; do
    printf '%-20s %-7s %s\n' "$(field "$step" name)" "$(field "$step" lane)" "$(field "$step" tags)"
  done
  exit 0
fi

if [[ -n "$only" ]]; then
  for n in $(echo "$only" | tr ',' ' '); do
    found=0
    for step in "${STEPS[@]}"; do [[ "$(field "$step" name)" == "$n" ]] && found=1; done
    ((found)) || { echo "verify.sh: no step named '$n' (see --list)" >&2; exit 2; }
  done
fi
if ((${#selected[@]} == 0)); then
  echo "verify.sh: no step selected" >&2
  exit 2
fi

logs="$(mktemp -d "${TMPDIR:-/tmp}/vbx-verify.XXXXXX")"

# Runs one step, records its result as $logs/<name>.res ("status seconds") and
# prints one line when it finishes.
run_step() {
  local step="$1" name cmd start end status
  name=$(field "$step" name); cmd=$(command_of "$step")
  start=$(date +%s)
  (cd "$root" && bash -c "$cmd") >"$logs/$name.log" 2>&1
  status=$?
  end=$(date +%s)
  echo "$status $((end - start))" >"$logs/$name.res"
  if ((status == 0)); then
    printf '  ok    %-20s %4ss\n' "$name" "$((end - start))"
  else
    printf '  FAIL  %-20s %4ss\n' "$name" "$((end - start))"
  fi
}

echo "verify: ${#selected[@]} step(s), logs in $logs"
total_start=$(date +%s)

pids=()
for step in "${selected[@]}"; do
  [[ "$(field "$step" lane)" == static ]] || continue
  run_step "$step" &
  pids+=($!)
done

# The build lane is ordered, and stops at its first failure: swift test cannot mean
# anything without the archive, nor parity without the build.
(
  for step in "${selected[@]}"; do
    [[ "$(field "$step" lane)" == build ]] || continue
    run_step "$step"
    read -r status _ <"$logs/$(field "$step" name).res"
    ((status == 0)) || exit 1
  done
) &
pids+=($!)

for pid in "${pids[@]}"; do wait "$pid"; done
total=$(($(date +%s) - total_start))

failed=0 notrun=()
echo
echo "verify: summary"
for step in "${selected[@]}"; do
  name=$(field "$step" name)
  if [[ -f "$logs/$name.res" ]]; then
    read -r status secs <"$logs/$name.res"
    if ((status == 0)); then label="ok"; else label="FAIL"; failed=$((failed + 1)); fi
    printf '  %-5s %-20s %4ss\n' "$label" "$name" "$secs"
  else
    printf '  %-5s %-20s\n' "skip" "$name"
    notrun+=("$name")
  fi
done
printf '  total %ss wall clock\n' "$total"

if ((failed > 0)); then
  for step in "${selected[@]}"; do
    name=$(field "$step" name)
    [[ -f "$logs/$name.res" ]] || continue
    read -r status _ <"$logs/$name.res"
    ((status == 0)) && continue
    echo
    echo "---- $name ($logs/$name.log)"
    cat "$logs/$name.log"
  done
  echo
  echo "verify: $failed step(s) failed"
  exit 1
fi
if ((${#notrun[@]} > 0)); then
  echo "verify: ${notrun[*]} did not run (an earlier build step failed)" >&2
  exit 1
fi
rm -rf "$logs"
echo "verify: all steps passed"
