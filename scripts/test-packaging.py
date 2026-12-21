#!/usr/bin/env python3
"""Tests for the signing and packaging setup.

Run with:

    python3 scripts/test-packaging.py

Two things are being protected here, and only one of them is "the script
works".

The other is that this repository is public. A Team ID, a certificate name or
a provisioning profile committed by accident is not recoverable by deleting it
in a later commit — it is in the history. So the leak tests below run against
the *tracked* files rather than the working tree, and the redaction tests drive
the real script with fabricated credentials and assert they do not come back
out in its output.

No certificates are needed: every packaging path is exercised through
``--dry-run``, which prints the plan and runs nothing.
"""

from __future__ import annotations

import json
import os
import re
import pathlib
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts" / "lib"))
import secret_leak  # noqa: E402  (scripts/check-secret-leak.sh)
PACKAGE = ROOT / "scripts" / "package-app.sh"
EXAMPLE = ROOT / "scripts" / "signing.env.example"
BUILD_APP = ROOT / "scripts" / "build-app.sh"
BUILD_ENGINE = ROOT / "scripts" / "build-engine.sh"
RELEASE = ROOT / "scripts" / "release.sh"
VERSION = ROOT / "scripts" / "version.sh"
CASK_TEMPLATE = ROOT / "packaging" / "homebrew" / "vbx.rb.template"
SIGNING_SETUP = ROOT / "scripts" / "signing-setup.sh"
BUMP = ROOT / "scripts" / "version-bump.sh"
DOCS_BUILD = ROOT / "scripts" / "build-docs.py"
BEADS_CHECK = ROOT / "scripts" / "beads-check.py"
NOTES = ROOT / "scripts" / "release-notes.py"
NOTICES = ROOT / "scripts" / "build-notices.py"

# Fabricated, and deliberately distinctive: a substring that appears nowhere
# else means an assertion that it is absent cannot pass by coincidence.
FAKE = {
    "VBX_TEAM_ID": "ZZ9PLURAL9",
    "VBX_BUNDLE_ID": "com.qjam.vbx",
    "VBX_DEVELOPER_ID_APP": "Developer ID Application: Nemo Nobody (ZZ9PLURAL9)",
    "VBX_NOTARY_PROFILE": "test-notary-profile",
    "VBX_APP_STORE_APP": "Apple Distribution: Nemo Nobody (ZZ9PLURAL9)",
    "VBX_APP_STORE_INSTALLER": "3rd Party Mac Developer Installer: Nemo Nobody (ZZ9PLURAL9)",
    "VBX_PROVISION_PROFILE": "/nowhere/secret-team.provisionprofile",
}

failures: list[str] = []
passed = 0


def check(name: str, condition: bool, detail: str = "") -> None:
    global passed
    if condition:
        passed += 1
        print(f"  ok    {name}")
    else:
        failures.append(f"{name}: {detail}" if detail else name)
        print(f"  FAIL  {name}" + (f"  ({detail})" if detail else ""))


def run_package(*args: str, env_extra: dict[str, str] | None = None,
                config: Path | None = None) -> subprocess.CompletedProcess[str]:
    """Run package-app.sh with the fake credentials in the environment."""
    env = dict(os.environ)
    env.update(FAKE)
    # Point at a config file that does not exist unless the test supplies one,
    # so a developer's real scripts/signing.env cannot influence the result.
    env["VBX_SIGNING_CONFIG"] = str(config) if config else "/nonexistent/signing.env"
    if env_extra:
        env.update(env_extra)
    return subprocess.run(
        ["bash", str(PACKAGE), *args],
        capture_output=True, text=True, env=env, cwd=ROOT,
    )


# Which settings are actually secret.
#
# VBX_BUNDLE_ID is not: `com.qjam.vbx` is committed in Info.plist, in the
# scripts and in the Swift sources, deliberately. Scanning for it flagged nine
# tracked files the first time this ran against a real config — and a leak
# detector that cries wolf on its first real use is one people learn to ignore.
#
# VBX_NOTARY_PROFILE is not secret either: it names a keychain profile, while
# the credential it stores stays in the keychain.
SECRET_KEYS = {
    "VBX_TEAM_ID",
    "VBX_DEVELOPER_ID_APP",
    "VBX_APP_STORE_APP",
    "VBX_APP_STORE_INSTALLER",
    "VBX_PROVISION_PROFILE",
}


def parse_env_file(path: Path) -> dict[str, str]:
    """Read KEY=value lines, ignoring comments and blanks."""
    values: dict[str, str] = {}
    if not path.exists():
        return values
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, _, value = line.partition("=")
        values[key.strip()] = value.strip().strip('"').strip("'")
    return values


def parse_config_secrets(path: Path) -> list[tuple[str, str]]:
    """The secret (key, value) pairs actually configured on this machine.

    Values still equal to the template's placeholders are skipped: a config
    copied from `signing.env.example` and only partly filled in would otherwise
    report the example file as leaking its own placeholders.
    """
    placeholders = set(parse_env_file(EXAMPLE).values())
    out: list[tuple[str, str]] = []
    for key, value in parse_env_file(path).items():
        if key not in SECRET_KEYS:
            continue
        if not value or value in placeholders or value.startswith("$"):
            continue
        out.append((key, value))
    return out


def tracked_files() -> list[Path]:
    out = subprocess.run(
        ["git", "-C", str(ROOT), "ls-files", "-z"],
        capture_output=True, text=True, check=True,
    ).stdout
    return [ROOT / name for name in out.split("\0") if name]


# ---------------------------------------------------------------------------


def test_dry_runs_do_not_leak() -> None:
    """The point of the redaction: fake IDs go in, none come out."""
    print("\nRedaction")
    for mode in ("--sign", "--dmg", "--app-store"):
        result = run_package(mode, "--dry-run")
        combined = result.stdout + result.stderr
        check(f"{mode} --dry-run succeeds", result.returncode == 0,
              combined.strip()[-300:])
        check(f"{mode} --dry-run does not print the Team ID",
              FAKE["VBX_TEAM_ID"] not in combined,
              "the Team ID appeared in the output")
        check(f"{mode} --dry-run does not print a certificate name",
              "Nemo Nobody" not in combined,
              "a certificate common name appeared in the output")
        check(f"{mode} --dry-run does not print the profile path",
              "secret-team.provisionprofile" not in combined)
        check(f"{mode} --dry-run says it changed nothing",
              "dry run" in combined)
        leaks = secret_leak.describe(secret_leak.find(combined), f"{mode} --dry-run")
        check(f"{mode} --dry-run prints nothing shaped like a secret",
              not leaks, "; ".join(leaks))


def test_redaction_covers_unrelated_identities() -> None:
    """Masking the configured values is not enough on its own.

    `security find-identity` lists every certificate in the keychain, so a
    build for one team can print another team's ID. The pattern-based pass is
    what covers that, and this checks it is actually applied.
    """
    print("\nRedaction of identities the build does not use")
    result = run_package("--sign", "--dry-run",
                         env_extra={"VBX_DEVELOPER_ID_APP":
                                    "Developer ID Application: Someone Else (QQ1OTHER77)"})
    combined = result.stdout + result.stderr
    check("a differently-shaped identity is still masked",
          "QQ1OTHER77" not in combined, combined.strip()[-200:])


def test_missing_config_is_a_clear_error() -> None:
    print("\nMissing configuration")
    env_cleared = {k: "" for k in FAKE}
    result = run_package("--dmg", "--dry-run", env_extra=env_cleared)
    combined = result.stdout + result.stderr
    check("a missing certificate fails", result.returncode != 0)
    check("the error names the file to create",
          "signing.env" in combined, combined.strip()[-200:])


def test_config_file_is_read_and_env_wins() -> None:
    print("\nConfiguration precedence")
    with tempfile.TemporaryDirectory() as tmp:
        config = Path(tmp) / "signing.env"
        config.write_text(
            'VBX_TEAM_ID=FILE123456\n'
            'VBX_DEVELOPER_ID_APP="Developer ID Application: From File (FILE123456)"\n'
        )
        # Nothing in the environment: the file supplies the values.
        env = {k: "" for k in FAKE}
        result = run_package("--sign", "--dry-run", env_extra=env, config=config)
        combined = result.stdout + result.stderr
        check("a config file alone is enough", result.returncode == 0,
              combined.strip()[-200:])
        check("values from the file are masked too",
              "FILE123456" not in combined)

        # With both, the environment wins — which is how CI supplies secrets
        # without writing them into the checkout.
        result = run_package("--sign", "--dry-run", config=config)
        check("the environment overrides the file", result.returncode == 0)
        check("neither value leaks when both are present",
              "FILE123456" not in (result.stdout + result.stderr)
              and FAKE["VBX_TEAM_ID"] not in (result.stdout + result.stderr))


def test_app_store_entitlements_are_generated_not_committed() -> None:
    print("\nApp Store entitlements")
    template = ROOT / "Resources" / "entitlements" / "app-store.entitlements.template"
    check("the template exists", template.exists())
    text = template.read_text()
    check("the template has a placeholder, not a Team ID",
          "__TEAM_ID__" in text)
    check("the template contains no 10-character team-shaped literal",
          not re.search(r"<string>[A-Z0-9]{10}\.", text))

    expanded = ROOT / ".build" / "dist" / "app-store.entitlements"
    check("the expanded file is gitignored",
          subprocess.run(["git", "-C", str(ROOT), "check-ignore", "-q", str(expanded)]
                         ).returncode == 0,
          "an expanded entitlements file would be committable")


def test_signing_env_is_ignored() -> None:
    print("\nThe config file cannot be committed")
    target = ROOT / "scripts" / "signing.env"
    ignored = subprocess.run(
        ["git", "-C", str(ROOT), "check-ignore", "-q", str(target)]
    ).returncode == 0
    check("scripts/signing.env is gitignored", ignored,
          "the file holding the Team ID is committable")

    check("the example template is NOT ignored",
          subprocess.run(["git", "-C", str(ROOT), "check-ignore", "-q", str(EXAMPLE)]
                         ).returncode != 0,
          "the template should be committed")

    profile = ROOT / "some-team.provisionprofile"
    check("provisioning profiles are gitignored",
          subprocess.run(["git", "-C", str(ROOT), "check-ignore", "-q", str(profile)]
                         ).returncode == 0)

    # Regression: the rule was the exact filename, so `scripts/signing.env` was
    # ignored while vim's `.signing.env.swp` — holding the same buffer, Team ID
    # and all — sat next to it untracked and committable. Every file an editor
    # leaves beside the real one carries the same contents.
    for leftover in (".signing.env.swp", ".signing.env.swo", "signing.env~",
                     "signing.env.bak", "signing.env.save", "signing.env.orig"):
        path = ROOT / "scripts" / leftover
        check(f"editor leftover {leftover} is gitignored",
              subprocess.run(["git", "-C", str(ROOT), "check-ignore", "-q", str(path)]
                             ).returncode == 0,
              "it would hold the same Team ID as signing.env")


def resolve_signing_config(root: Path, env: dict[str, str] | None = None) -> Path:
    """Where the signing config is, the way package-app.sh's `default_config` finds it.

    `VBX_SIGNING_CONFIG` wins; then this checkout's own `scripts/signing.env`;
    then the primary checkout's, through `--git-common-dir`. The file is
    gitignored, so in a linked worktree (where every session works) only the
    primary checkout has it.
    """
    env = os.environ if env is None else env
    explicit = env.get("VBX_SIGNING_CONFIG")
    if explicit:
        return Path(explicit)
    here = root / "scripts" / "signing.env"
    if here.is_file():
        return here
    common = subprocess.run(
        ["git", "-C", str(root), "rev-parse", "--path-format=absolute",
         "--git-common-dir"], capture_output=True, text=True)
    if common.returncode == 0 and common.stdout.strip():
        primary = Path(common.stdout.strip()).parent / "scripts" / "signing.env"
        if primary.is_file():
            return primary
    return here


def test_no_tracked_file_carries_credentials() -> None:
    """The regression test for the thing that cannot be undone.

    Scans every file git tracks. If a real Team ID is configured on this
    machine, its literal value is searched for as well — which is the check
    that would actually catch a leak, since a placeholder looks nothing like
    the real thing.
    """
    print("\nNo credentials in tracked files")

    config = resolve_signing_config(ROOT)
    real_values = parse_config_secrets(config)

    offenders: list[str] = []
    apple_id_re = re.compile(r"[\w.+-]+@[\w-]+\.[\w.]+")
    for path in tracked_files():
        if not path.is_file():
            continue
        try:
            text = path.read_text(errors="ignore")
        except OSError:
            continue
        for key, value in real_values:
            if value in text:
                # The key is named so the report is actionable; the value never
                # is, because this output goes wherever test output goes.
                offenders.append(f"{path.relative_to(ROOT)} contains {key}")
        # An Apple ID would most plausibly arrive inside the example file or
        # the docs, as someone's address pasted over the placeholder.
        if path.name in ("signing.env.example", "package-app.sh"):
            for match in apple_id_re.findall(text):
                if not match.endswith("example.com"):
                    offenders.append(f"{path.relative_to(ROOT)} contains {match}")

    check("no tracked file carries a configured signing value",
          not offenders, "; ".join(offenders))

    # Three states, not two. "Nothing to scan for" and "no config at all" look
    # identical to the assertion and mean different things to a reader, and
    # reporting the second when the first is true is a lie about coverage —
    # which is what this check exists to avoid in the first place.
    if real_values:
        names = ", ".join(sorted(key for key, _ in real_values))
        print(f"        (checked against {len(real_values)} configured value(s): {names})")
    elif config.exists():
        print(f"        ({config.name} holds only template placeholders — "
              "nothing to scan for yet)")
    else:
        print("        (no scripts/signing.env on this machine — literal-value "
              "check did not run)")


def test_signing_config_resolves_from_a_linked_worktree() -> None:
    """The literal-value check must run where commits are made: a worktree."""
    print("\nThe signing config is found from a linked worktree")
    git_env = {**os.environ, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
               "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"}
    with tempfile.TemporaryDirectory() as tmp:
        primary = Path(tmp).resolve() / "primary"
        linked = Path(tmp).resolve() / "linked"
        (primary / "scripts").mkdir(parents=True)
        for cmd in (["init", "-q"], ["commit", "-q", "--allow-empty", "-m", "x"]):
            subprocess.run(["git", "-C", str(primary), *cmd], check=True,
                           env=git_env, capture_output=True)
        subprocess.run(["git", "-C", str(primary), "worktree", "add", "-q",
                        str(linked), "-b", "topic"], check=True, env=git_env,
                       capture_output=True)
        config = primary / "scripts" / "signing.env"
        config.write_text("VBX_TEAM_ID=QQ1OTHER77\n")
        found = resolve_signing_config(linked, {})
        check("a worktree falls back to the primary checkout's config",
              found == config, str(found))
        check("the literal-value check has a value to scan for from there",
              ("VBX_TEAM_ID", "QQ1OTHER77") in parse_config_secrets(found))
        other = Path(tmp) / "other.env"
        check("VBX_SIGNING_CONFIG wins",
              resolve_signing_config(linked, {"VBX_SIGNING_CONFIG": str(other)}) == other)
        (linked / "scripts").mkdir()
        own = linked / "scripts" / "signing.env"
        own.write_text("VBX_TEAM_ID=QQ1OTHER77\n")
        check("the checkout's own config beats the primary's",
              resolve_signing_config(linked, {}) == own)
        own.unlink()
        config.unlink()
        check("with no config anywhere the checkout's own path is returned",
              resolve_signing_config(linked, {}) == linked / "scripts" / "signing.env")


def test_the_leak_scan_still_detects() -> None:
    """Narrowing the scan must not have switched it off.

    Two directions, because a detector that never fires and a detector that
    always fires are equally useless — and the second is how the first happens,
    since people stop reading it.
    """
    print("\nThe leak scan itself")
    with tempfile.TemporaryDirectory() as tmp:
        config = Path(tmp) / "signing.env"
        config.write_text(
            "VBX_TEAM_ID=QQ1OTHER77\n"
            "VBX_BUNDLE_ID=com.qjam.vbx\n"
            "VBX_NOTARY_PROFILE=vbx-notary\n"
            'VBX_DEVELOPER_ID_APP="Developer ID Application: Nemo Nobody (QQ1OTHER77)"\n'
        )
        secrets = dict(parse_config_secrets(config))

        check("a real Team ID is scanned for", "VBX_TEAM_ID" in secrets)
        check("a real certificate name is scanned for",
              "VBX_DEVELOPER_ID_APP" in secrets)
        # The false positive that started this: com.qjam.vbx is committed in
        # Info.plist, the scripts and the Swift sources, on purpose.
        check("the bundle id is not treated as a secret",
              "VBX_BUNDLE_ID" not in secrets)
        check("the notary profile name is not treated as a secret",
              "VBX_NOTARY_PROFILE" not in secrets)

    with tempfile.TemporaryDirectory() as tmp:
        # A config copied from the template and not yet filled in has nothing
        # worth scanning for, and must not report the template as leaking its
        # own placeholders.
        config = Path(tmp) / "signing.env"
        config.write_text(EXAMPLE.read_text())
        check("untouched placeholders are not scanned for",
              parse_config_secrets(config) == [],
              str(parse_config_secrets(config)))


def test_example_holds_only_placeholders() -> None:
    print("\nThe committed template")
    text = EXAMPLE.read_text()
    check("the example exists and mentions the Team ID", "VBX_TEAM_ID" in text)
    check("the example's Team ID is the documented placeholder",
          "ABCDE12345" in text)
    check("the example tells you the file is gitignored",
          "gitignored" in text)
    check("the example does not hard-code a real-looking Apple ID",
          "@" not in text or "example.com" in text)


def test_short_values_are_not_masked() -> None:
    """Regression: the ad-hoc identity is a single hyphen.

    Masking it blindly replaced every `-` in the output — flags, paths and
    prose all turned into `<DEVELOPER_ID_APP>`. Only values long enough to be
    a credential are masked.
    """
    print("\nShort values")
    result = run_package("--sign", "--dry-run",
                         env_extra={"VBX_DEVELOPER_ID_APP": "-"})
    combined = result.stdout + result.stderr
    check("an ad-hoc identity leaves flags intact",
          "--force" in combined and "--timestamp" in combined,
          combined.strip()[-200:])
    check("an ad-hoc identity leaves paths intact",
          "developer-id.entitlements" in combined)
    check("an ad-hoc build warns that it is not distributable",
          "ad-hoc" in combined)


def test_ad_hoc_cannot_be_notarized() -> None:
    print("\nAd-hoc guard rails")
    result = run_package("--dmg", "--dry-run",
                         env_extra={"VBX_DEVELOPER_ID_APP": "-"})
    combined = result.stdout + result.stderr
    check("notarizing an ad-hoc signature is refused", result.returncode != 0)
    check("the refusal points at the fix",
          "--no-notarize" in combined or "VBX_DEVELOPER_ID_APP" in combined,
          combined.strip()[-200:])


def test_real_app_store_run() -> None:
    """Exercises the App Store path for real, as far as certificates allow.

    Everything up to `productbuild` runs: staging, removing the CLI, embedding
    the profile, expanding the entitlements and signing the sandboxed bundle.
    `productbuild` then refuses the ad-hoc identity, which is correct — so the
    assertions are about the artifacts, not the exit code.
    """
    print("\nApp Store build (ad-hoc, as far as it goes)")
    app = ROOT / ".build" / "vbx.app"
    if not app.is_dir():
        # Said out loud rather than silently passing: a skipped check that
        # looks like a green one is worse than no check.
        print("        (no .build/vbx.app — run ./scripts/build-app.sh first; "
              "these checks did not run)")
        return

    with tempfile.TemporaryDirectory() as tmp:
        profile = Path(tmp) / "fake.provisionprofile"
        profile.write_text("not a real profile")
        run_package("--app-store", env_extra={
            "VBX_APP_STORE_APP": "-",
            "VBX_APP_STORE_INSTALLER": "-",
            "VBX_PROVISION_PROFILE": str(profile),
        })

    entitlements = ROOT / ".build" / "dist" / "app-store.entitlements"
    check("the entitlements were generated", entitlements.exists())
    if entitlements.exists():
        text = entitlements.read_text()
        check("no placeholder survived substitution",
              "__TEAM_ID__" not in text and "__BUNDLE_ID__" not in text)
        check("the Team ID was substituted in",
              f"{FAKE['VBX_TEAM_ID']}.{FAKE['VBX_BUNDLE_ID']}" in text)
        check("the generated file is valid plist",
              subprocess.run(["plutil", "-lint", str(entitlements)],
                             capture_output=True).returncode == 0)
        # It carries the Team ID, so it should not be world-readable on a
        # shared machine either.
        check("the generated file is not world-readable",
              (entitlements.stat().st_mode & 0o077) == 0,
              oct(entitlements.stat().st_mode))

    staged = ROOT / ".build" / "dist" / "stage" / "vbx.app"
    check("the App Store bundle drops the CLI",
          not (staged / "Contents" / "MacOS" / "vbx-cli").exists(),
          "a sandboxed app cannot install it, so shipping it invites review questions")
    check("the provisioning profile is embedded",
          (staged / "Contents" / "embedded.provisionprofile").exists())
    check("the input bundle was not mutated",
          (app / "Contents" / "MacOS" / "vbx-cli").exists(),
          "packaging must work on a copy")


def test_check_reports_per_channel() -> None:
    """--check answers "can I ship?", not "are some settings present?".

    The first version printed CONFIG OK with nothing configured at all, which
    reads as a green light for a machine that cannot sign anything.
    """
    print("\n--check")
    empty = {k: "" for k in FAKE}
    result = run_package("--check", env_extra=empty)
    combined = result.stdout + result.stderr
    check("nothing configured fails", result.returncode != 0, combined.strip()[-200:])
    check("it names both channels",
          "--dmg" in combined and "--app-store" in combined)

    # A Developer ID build without notarization needs no notary profile, so
    # this is a legitimately complete configuration. Signed ad-hoc because a
    # real certificate name would have to be in this machine's keychain —
    # `--check` verifies that, which is the point of it.
    result = run_package("--check", "--no-notarize",
                         env_extra={"VBX_NOTARY_PROFILE": "",
                                    "VBX_DEVELOPER_ID_APP": "-"})
    check("a Developer ID identity alone is enough with --no-notarize",
          result.returncode == 0, (result.stdout + result.stderr).strip()[-200:])
    check("--check masks the values it reports",
          FAKE["VBX_TEAM_ID"] not in (result.stdout + result.stderr))
    check("--check does not print the values, only whether they are set",
          "set" in result.stdout)


def test_a_certificate_of_the_wrong_kind_is_refused() -> None:
    """`assert_identity`'s label has to mean something.

    It took a label — "Developer ID Application" — put it in the error message,
    and then checked only whether the configured string appeared in
    `security find-identity` at all. So an "Apple Development" certificate
    configured as VBX_DEVELOPER_ID_APP passed `--check` ("Developer ID cert in
    the keychain": true, and useless), passed the assertion, signed the app,
    built the disk image, and was refused by Apple six minutes later — "The
    binary is not signed with a valid Developer ID certificate", every binary,
    every architecture, and `stapler` then failed with error 65 because there
    was no ticket to staple.

    A third check that failed open where the two above failed closed: same
    family, opposite direction, and this one costs a full universal build and a
    round trip to Apple before it says anything.

    Apple names these certificates canonically, so the prefix is the check.
    """
    print("\nCertificate kind")
    wrong = "Apple Development: Nemo Nobody (ZZ9PLURAL9)"

    result = run_package("--check", env_extra={"VBX_DEVELOPER_ID_APP": wrong})
    combined = result.stdout + result.stderr
    check("a development certificate is not accepted as a Developer ID one",
          "NOT a Developer ID Application certificate" in combined,
          combined.strip()[-200:])
    check("...and --dmg is reported not ready", "--dmg          not ready" in combined)
    check("...and it says where to get the right one",
          "developer.apple.com" in combined)

    # Before the build, not after it: the assertion runs ahead of the dry-run
    # return precisely so a plan that cannot work says so without building.
    result = run_package("--dmg", "--dry-run", env_extra={"VBX_DEVELOPER_ID_APP": wrong})
    combined = result.stdout + result.stderr
    check("signing with it is refused before anything is built",
          result.returncode != 0, combined.strip()[-200:])
    check("the refusal names the kind of certificate needed",
          "Developer ID Application" in combined)
    check("the refusal does not leak the certificate's name",
          "Nemo Nobody" not in combined)

    # The right shape still passes, or the check above would be a wall.
    result = run_package("--dmg", "--dry-run")
    check("a Developer ID Application name is accepted", result.returncode == 0,
          (result.stdout + result.stderr).strip()[-200:])

    # The App Store channel takes its own kind, and the same reasoning.
    result = run_package("--app-store", "--dry-run",
                         env_extra={"VBX_APP_STORE_APP": wrong})
    check("an App Store build refuses a development certificate too",
          result.returncode != 0)


def test_help_and_bad_flags() -> None:
    print("\nInterface")
    result = run_package("--help")
    check("--help succeeds", result.returncode == 0)
    check("--help lists the modes",
          "--dmg" in result.stdout and "--app-store" in result.stdout)

    result = run_package("--nonsense")
    check("an unknown flag is rejected", result.returncode == 2)

    result = run_package()
    check("no mode is rejected rather than doing something", result.returncode == 2)


def test_build_app_forwards() -> None:
    print("\nbuild-app.sh hand-off")
    text = (ROOT / "scripts" / "build-app.sh").read_text()
    for flag in ("--sign", "--dmg", "--app-store", "--dry-run", "--no-notarize"):
        check(f"build-app.sh accepts {flag}", flag in text)
    check("build-app.sh delegates rather than reimplementing",
          "package-app.sh" in text)
    check("a distribution build forces --release", "implies --release" in text)


def test_universal_is_implied_and_verified() -> None:
    """An arm64-only .dmg excludes every Intel Mac, and only the user finds out.

    So the flag has to exist, distribution has to imply it, and — separately —
    the artefact has to be checked. "--universal was passed" and "--universal
    took effect" are different claims; build-engine.sh already made that
    distinction for the deployment target, and it applies here for the same
    reason.
    """
    print("\nUniversal binary")
    app = BUILD_APP.read_text()
    engine = BUILD_ENGINE.read_text()

    check("build-app.sh accepts --universal", "--universal) UNIVERSAL=1" in app)
    check("a distribution build forces --universal", "implies --universal" in app)
    check("both architectures are asked of SwiftPM",
          "--arch arm64 --arch x86_64" in app)
    check("the bin path is asked for, not hardcoded", "--show-bin-path" in app)

    check("the app binary's slices are asserted",
          'assert_binary_slices "$APP/Contents/MacOS/vbx"' in app)
    check("the CLI binary's slices are asserted too",
          'assert_binary_slices "$APP/Contents/MacOS/vbx-cli"' in app)
    check("the assertion reads the artefact", "lipo -archs" in app)

    check("the engine archive's slices are asserted",
          "assert_archive_universal" in engine)
    # A universal archive is a fat file, which `go build -o` will not overwrite:
    # without this, the first host-only build after a release fails with
    # "already exists and is not an object file".
    check("a stale archive is removed before the slice is built",
          'rm -f "$out"' in engine)
    check("the deployment target is still checked across objects",
          "assert_archive_target" in engine)

    # The nested binary loses its linker signature when lipo fuses the slices,
    # so signing the bundle alone fails with "code object is not signed at all".
    check("nested code is signed before the bundle",
          app.index('codesign --force --sign - "$APP/Contents/MacOS/vbx-cli"')
          < app.index('codesign --force --sign - "$APP"'))


STUB_GO = """#!/usr/bin/env bash
# A stand-in for `go`: answers the linker's -help as the toolchain under test
# would, records the build's arguments, and fails the build so nothing runs on.
case "$1 $2" in
  "tool link")
    echo "usage: link [options] main.o" >&2
    echo "  -linkmode mode" >&2
    if [[ "$STUB_LINK_HAS_MACOS" == 1 ]]; then
      echo "  -macos value" >&2
      echo "    	mac OS version to write in build info" >&2
    fi
    echo "  -o file" >&2
    exit 2 ;;
  "env GOARCH") echo arm64 ;;
  build*) printf '%s\\n' "$@" > "$STUB_RECORD"; exit 1 ;;
  *) exit 1 ;;
esac
"""


def engine_build_args(link_has_macos: bool) -> list[str]:
    """Runs a copy of build-engine.sh against a stub `go`; returns its build argv.

    The copy sits in a scratch root of its own, because the script removes the
    archive before building and the real one must survive the test.
    """
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        (root / "scripts").mkdir()
        (root / "Engine" / "bridge").mkdir(parents=True)
        shutil.copy(BUILD_ENGINE, root / "scripts" / "build-engine.sh")
        shutil.copy(ROOT / "Package.swift", root / "Package.swift")
        bin_dir = root / "bin"
        bin_dir.mkdir()
        stub = bin_dir / "go"
        stub.write_text(STUB_GO)
        stub.chmod(0o755)
        record = root / "build-args"
        env = {**os.environ,
               "PATH": f"{bin_dir}{os.pathsep}{os.environ['PATH']}",
               "STUB_LINK_HAS_MACOS": "1" if link_has_macos else "0",
               "STUB_RECORD": str(record)}
        subprocess.run(["bash", str(root / "scripts" / "build-engine.sh")],
                       env=env, capture_output=True, text=True)
        return record.read_text().splitlines() if record.exists() else []


def test_go_linker_gets_the_deployment_target() -> None:
    """Go 1.27 stamps go.o with its own macOS 13.0 unless told otherwise.

    Regression for 2026-10-01: Homebrew moved to Go 1.27, whose linker no longer
    copies the platform from the cgo objects, so `--check` failed with
    "archive objects target macOS 13.0 14.0". `-ldflags=-macos=` fixes it, but
    Go 1.26's linker rejects that flag — so it has to follow what the linker
    offers, and both directions are asserted.
    """
    print("\nGo linker deployment target")
    target = re.search(r"^MACOS_DEPLOYMENT_TARGET=(\S+)$",
                       BUILD_ENGINE.read_text(), re.M)
    check("the script declares a deployment target", target is not None)
    want = f"-ldflags=-macos={target.group(1) if target else '?'}"

    with_flag = engine_build_args(link_has_macos=True)
    check("the build was reached with a -macos linker",
          bool(with_flag) and with_flag[0] == "build", str(with_flag))
    check("a linker with -macos is given the deployment target",
          want in with_flag, str(with_flag))

    without = engine_build_args(link_has_macos=False)
    check("the build was reached with an older linker",
          bool(without) and without[0] == "build", str(without))
    check("a linker without -macos is not handed a flag it rejects",
          not any("-macos" in a for a in without), str(without))


STUB_GO_BUILDS = """#!/usr/bin/env bash
# A `go` that "builds": appends to a counter, writes a fake archive and header.
case "$1 $2" in
  "tool link") exit 2 ;;
  "env GOARCH") echo arm64 ;;
  "version "*) echo "go version stub" ;;
  build*)
    echo x >> "$STUB_COUNT"
    while [[ $# -gt 0 ]]; do
      if [[ "$1" == -o ]]; then out="$2"; fi
      shift
    done
    echo archive > "$out"; echo header > "${out%.a}.h" ;;
  *) exit 1 ;;
esac
"""


def test_unchanged_engine_is_not_rebuilt() -> None:
    """A second run with unchanged inputs neither relinks nor touches Swift.

    The archive is not a SwiftPM input, so the script touches BeadsEngine.swift
    after a build to force the relink; doing both on every verify run costs tens
    of seconds even for a docs-only change (vbx-c3x9).
    """
    print("\nEngine build is keyed on its inputs")
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for d in ("scripts", "Engine/bridge", "Sources/VBXEngine",
                  "Sources/CVBXEngine/include", "bin"):
            (root / d).mkdir(parents=True)
        shutil.copy(BUILD_ENGINE, root / "scripts" / "build-engine.sh")
        shutil.copy(ROOT / "Package.swift", root / "Package.swift")
        source = root / "Engine/bridge/main.go"
        source.write_text("package main\n")
        swift = root / "Sources/VBXEngine/BeadsEngine.swift"
        swift.write_text("// stub\n")
        for name, body in (
                ("go", STUB_GO_BUILDS),
                ("otool", "#!/usr/bin/env bash\necho '  minos 14.0'\n"),
                ("lipo", "#!/usr/bin/env bash\nexit 0\n")):
            tool = root / "bin" / name
            tool.write_text(body)
            tool.chmod(0o755)
        count = root / "count"
        env = {**os.environ, "STUB_COUNT": str(count),
               "PATH": f"{root / 'bin'}{os.pathsep}{os.environ['PATH']}"}

        def run(*flags: str) -> subprocess.CompletedProcess[str]:
            return subprocess.run(
                ["bash", str(root / "scripts" / "build-engine.sh"), *flags],
                env=env, capture_output=True, text=True)

        def builds() -> int:
            return len(count.read_text().split()) if count.exists() else 0

        def stale_swift() -> None:
            os.utime(swift, (1_000_000, 1_000_000))

        first = run()
        check("the first run builds", first.returncode == 0 and builds() == 1,
              first.stderr)
        check("the first run touches the Swift source",
              swift.stat().st_mtime > 1_000_000)

        stale_swift()
        again = run()
        check("an unchanged second run succeeds", again.returncode == 0,
              again.stderr)
        check("an unchanged second run does not rebuild", builds() == 1)
        check("an unchanged second run does not touch the Swift source",
              swift.stat().st_mtime == 1_000_000)

        source.write_text("package main // changed\n")
        changed = run()
        check("a changed Go source rebuilds",
              changed.returncode == 0 and builds() == 2, changed.stderr)
        check("a rebuild touches the Swift source",
              swift.stat().st_mtime > 1_000_000)

        stale_swift()
        run("--universal")
        check("switching to universal rebuilds", builds() >= 3)

        n = builds()
        (root / "Sources/CVBXEngine/include/libvbxgo.h").unlink()
        run("--universal")
        check("a missing header rebuilds", builds() > n)


def library_collisions(manifest: str) -> list[str]:
    """Linked libraries whose name case-folds to a SwiftPM target or product.

    SwiftPM writes a static library per target (`libVBXEngine.a`) into its
    Products directory, which the linker searches before `Engine/build`. On
    case-insensitive APFS `-lvbxengine` then resolves to SwiftPM's archive and
    the link fails with every `_vbx_*` symbol undefined.
    """
    linked = re.findall(r'\.linkedLibrary\("([^"]+)"\)', manifest)
    swift = re.findall(r'(?:\.target|\.executableTarget|\.testTarget|\.library|'
                       r'\.executable)\(\s*name:\s*"([^"]+)"', manifest)
    folded = {n.casefold() for n in swift}
    return [lib for lib in linked if lib.casefold() in folded]


def test_engine_archive_name_cannot_collide() -> None:
    """Regression for 2026-10-01: `-lvbxengine` linked SwiftPM's libVBXEngine.a.

    Swift 6.4's default build system puts every target's archive in
    `.build/out/Products/Debug`, ahead of `-L Engine/build`; `swift build` and
    `swift test` failed with `_vbx_call` undefined on a case-insensitive disk.
    """
    print("\nEngine archive name")
    manifest = (ROOT / "Package.swift").read_text()
    check("no linked library shares a Swift target's name (any case)",
          library_collisions(manifest) == [], str(library_collisions(manifest)))
    check("the collision check still detects the old name",
          library_collisions('.target(name: "VBXEngine")\n'
                             '.linkedLibrary("vbxengine")') == ["vbxengine"])

    out = re.search(r'^OUT="\$BUILD/lib([^".]+)\.a"$', BUILD_ENGINE.read_text(), re.M)
    linked = re.findall(r'\.linkedLibrary\("([^"]+)"\)', manifest)
    check("build-engine.sh writes the archive Package.swift links",
          out is not None and out.group(1) in linked,
          f"{out.group(1) if out else None} not in {linked}")
    header = f"lib{out.group(1) if out else '?'}.h"
    check("the module map names the header build-engine.sh copies",
          f'header "{header}"' in
          (ROOT / "Sources" / "CVBXEngine" / "include" / "module.modulemap").read_text())


def git_repo(directory: Path, *, tag: str | None = None, commits: int = 1) -> None:
    """A throwaway repository, so version.sh can be driven at a known state."""
    env = {
        **os.environ,
        "GIT_AUTHOR_NAME": "Test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
        "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.invalid",
    }
    def git(*args: str) -> None:
        subprocess.run(["git", *args], cwd=directory, env=env,
                       check=True, capture_output=True)
    git("init", "-q")
    for index in range(commits):
        (directory / f"file{index}").write_text(f"{index}\n")
        git("add", ".")
        git("commit", "-qm", f"commit {index}")
        if tag and index == 0:
            git("tag", "-a", tag, "-m", tag)


def run_version(directory: Path, *args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [str(directory / "scripts" / "version.sh"), *args],
        capture_output=True, text=True)


def test_version_comes_from_the_tag() -> None:
    """The version has to agree in three places at once.

    CFBundleShortVersionString, the .dmg filename and a cask's `version`. A cask
    whose version disagrees with what the app reports cannot be upgraded, so the
    literal that used to be in build-app.sh is the bug this prevents.
    """
    print("\nVersion derivation")
    app = BUILD_APP.read_text()
    check("no hardcoded marketing version in build-app.sh",
          "<string>0.1.0</string>" not in app)
    check("the version is stamped from version.sh",
          "scripts/version.sh" in app and "CFBundleShortVersionString $VERSION" in app)

    with tempfile.TemporaryDirectory() as raw:
        for state in ("untagged", "tagged", "ahead", "dirty"):
            directory = Path(raw) / state
            (directory / "scripts").mkdir(parents=True)
            (directory / "scripts" / "version.sh").write_bytes(VERSION.read_bytes())
            (directory / "scripts" / "version.sh").chmod(0o755)

        untagged = Path(raw) / "untagged"
        git_repo(untagged)
        result = run_version(untagged)
        check("an untagged checkout still builds", result.stdout.strip() == "0.0.0")
        result = run_version(untagged, "--check")
        check("...but is not a release point", result.returncode != 0)
        check("...and says why", "tag" in result.stderr)

        tagged = Path(raw) / "tagged"
        git_repo(tagged, tag="1.2.3")
        result = run_version(tagged)
        check("the tag is the version verbatim", result.stdout.strip() == "1.2.3")
        check("the build number is the commit count",
              run_version(tagged, "--build").stdout.strip() == "1")
        check("a clean tag is a release point",
              run_version(tagged, "--check").returncode == 0)

        ahead = Path(raw) / "ahead"
        git_repo(ahead, tag="1.2.3", commits=3)
        check("commits after the tag keep its version",
              run_version(ahead).stdout.strip() == "1.2.3")
        result = run_version(ahead, "--check")
        check("...but are not a release point", result.returncode != 0)
        check("...because the tag does not name that commit",
              "not at a release tag" in result.stderr)

        dirty = Path(raw) / "dirty"
        git_repo(dirty, tag="1.2.3")
        (dirty / "file0").write_text("changed\n")
        result = run_version(dirty, "--check")
        check("a dirty tree is not a release point", result.returncode != 0)
        check("...and says so", "dirty" in result.stderr)


def test_cask_and_release_script() -> None:
    """Every placeholder the template carries must be one release.sh fills.

    A leftover `@SHA256@` in a published cask is a checksum that can never
    match; a substitution release.sh makes for a placeholder that no longer
    exists is silently nothing. Both directions are checked.
    """
    print("\nRelease and Homebrew cask")
    release = RELEASE.read_text()
    template = CASK_TEMPLATE.read_text()

    check("release.sh is executable", os.access(RELEASE, os.X_OK))
    check("version.sh is executable", os.access(VERSION, os.X_OK))
    for script in (RELEASE, VERSION):
        syntax = subprocess.run(["bash", "-n", str(script)], capture_output=True, text=True)
        check(f"{script.name} parses", syntax.returncode == 0, syntax.stderr.strip())

    placeholders = set(re.findall(r"@[A-Z0-9_]+@", template))
    substituted = set(re.findall(r"s\|(@[A-Z0-9_]+@)\|", release))
    check("every placeholder is substituted",
          placeholders <= substituted, f"unfilled: {sorted(placeholders - substituted)}")
    check("every substitution has a placeholder",
          substituted <= placeholders, f"stale: {sorted(substituted - placeholders)}")

    # A cask installing an un-notarized app gives every user a Gatekeeper block.
    code = "\n".join(
        line for line in release.splitlines() if not line.lstrip().startswith("#"))
    check("release.sh never skips notarization", "--no-notarize" not in code)
    check("release.sh fails rather than warns on an unstapled ticket",
          "stapler validate" in release and "not stapled" in release)

    # The bundle on disk is vbx.app; a cask naming "Visual Beads.app" installs
    # nothing and fails at the end of a download.
    check("the cask names the real bundle", 'app "vbx.app"' in template)
    check("the cask zaps the preferences the app writes",
          "com.qjam.vbx.plist" in template)
    check("the cask says how to remove the Keychain items --zap cannot reach",
          "delete-generic-password" in template)
    check("the cask tracks new releases", "livecheck" in template)

    # Three things `brew audit` rejected, all found by running it for real
    # against a published release rather than reasoning about the template.
    #
    # A URL with the number written into it reads to the audit as *unversioned*
    # — it looks for the interpolation, not for digits — and it then demands
    # `sha256 :no_check`, which would switch the checksum off entirely.
    check("the url interpolates the version",
          "#{version}" in template, "the URL hard-codes the version")
    check("...so no placeholder URL is substituted", "@URL@" not in template)
    # `verified:` vouches for a URL whose host is not obviously the project's.
    # A github.com release URL under the project's own repository is not that,
    # and the parameter is deprecated.
    check("the deprecated verified parameter is gone", "verified:" not in template)
    # `>= :sonoma` and `:sonoma` mean the same thing; only one passes style.
    check("the macOS requirement uses the bare symbol",
          'macos: :sonoma' in template and '">= :sonoma"' not in template)


def test_release_publishes_to_the_public_mirror() -> None:
    """The download URL is the public GitHub mirror, whatever `origin` is.

    `origin` is Q-Jam's private Forgejo since ADR-033. Derived from it, a cask
    would point every user at a host they cannot reach.
    """
    print("\nPublic repository")
    text = RELEASE.read_text()
    check("release.sh does not derive the download URL from origin",
          "remote get-url" not in text)
    check("...it names the public mirror",
          'PUBLIC_REPO="${VBX_PUBLIC_REPO:-michel-onstein/vbx}"' in text)
    creates = [ln for ln in text.splitlines() if "gh release create" in ln]
    check("every gh release create names that repository and an existing tag",
          len(creates) == 2 and all("PUBLIC_REPO" in ln and "--verify-tag" in ln for ln in creates),
          "; ".join(creates))


def test_release_instructions_are_runnable() -> None:
    """The tap instructions `release.sh` prints have to work when pasted.

    They did not: they told you to run `brew audit --cask --new Casks/vbx.rb`,
    and `brew audit` refuses a path outright — "Calling `brew audit [path ...]`
    is disabled". Someone followed them and hit exactly that.
    """
    print("\nRelease instructions")
    text = RELEASE.read_text()
    lines = [ln for ln in text.splitlines() if not ln.lstrip().startswith("#")]
    body = "\n".join(lines)

    check("brew audit is never given a path",
          "brew audit --cask Casks/" not in body
          and "brew audit --cask --new Casks/" not in body)
    check("brew audit is given a tap-qualified name",
          "brew audit --cask michel-onstein/tap/vbx" in body)
    # `--new` is the strict submission audit for homebrew/homebrew-cask. It
    # fails a personal tap on "repository not notable enough", which is not
    # something a new project can act on.
    check("the strict submission audit is not suggested for a personal tap",
          "--cask --new" not in body)
    # Tapping a directory clones it, so an uncommitted cask is invisible —
    # which is what happened.
    check("the instructions say the cask must be committed first",
          "committed" in body.lower())

    result = subprocess.run([str(RELEASE), "--help"], capture_output=True, text=True)
    check("--help succeeds", result.returncode == 0)
    check("--help explains the modes",
          "--dry-run" in result.stdout and "--publish" in result.stdout)

    result = subprocess.run([str(RELEASE), "--nonsense"], capture_output=True, text=True)
    check("an unknown flag is rejected", result.returncode == 2)

    result = subprocess.run([str(RELEASE), "--tag", "v0.2.0"], capture_output=True, text=True)
    check("a tag with a leading v is refused before anything happens",
          result.returncode == 1 and "X.Y.Z" in result.stderr,
          result.stderr.strip()[:160])
    check("...and says the v is the problem", "no leading v" in result.stderr)

    result = subprocess.run([str(RELEASE), "--tag", "nonsense"], capture_output=True, text=True)
    check("so is a tag that is not a version at all", result.returncode == 1)

    # With a well-formed tag it must stop in preflight rather than build.
    #
    # Pointed at a signing config that does not exist, the same way every
    # package-app.sh test here is, so what makes it refuse is a fact about the
    # run and not about the machine. Without that this check *assumed* the
    # environment would refuse — and on a machine with signing configured and a
    # clean tree, it did not: it cut a real release. A universal build, a
    # Developer ID signature, a notarization submission to Apple, a stapled
    # vbx-99.0.0.dmg, and a 99.0.0 tag left in the repository, every time
    # somebody ran the verify block. The tag then rendered into docs/RELEASES.md
    # and failed the notes check two checks later, which is how it was noticed.
    # package-app.sh lets the environment supply every setting, so a shell that
    # exports VBX_DEVELOPER_ID_APP and notary credentials (the documented CI
    # style) would pass preflight here. Strip every VBX_* variable (vbx-7q1n).
    polluted = release_live_env({"PATH": "/bin", "VBX_DEVELOPER_ID_APP": "x",
                                 "VBX_NOTARY_PROFILE": "y"})
    check("an exported VBX_* setting is stripped from the child environment",
          polluted == {"PATH": "/bin", "VBX_SIGNING_CONFIG": "/nonexistent/signing.env"})
    live_env = release_live_env(os.environ)
    result = subprocess.run(
        [str(RELEASE), "--tag", "99.0.0"], capture_output=True, text=True,
        env=live_env)
    check("the live release test's environment carries no inherited VBX_*",
          [k for k in live_env if k.startswith("VBX_")] == ["VBX_SIGNING_CONFIG"]
          and live_env["VBX_SIGNING_CONFIG"] == "/nonexistent/signing.env")
    check("a release is refused before building when preflight fails",
          result.returncode != 0 and "Building" not in result.stdout,
          result.stdout.strip()[-160:])
    # The assertion that would have caught it: a refused release leaves nothing
    # behind. A tag is cheap to create and expensive to notice.
    tags = subprocess.run(["git", "tag", "-l", "99.0.0"], cwd=ROOT,
                          capture_output=True, text=True).stdout.strip()
    check("...and leaves no tag behind", tags == "", f"created {tags}")


def release_live_env(base: dict[str, str]) -> dict[str, str]:
    """`base` without any VBX_* setting, pinned to a signing config that is absent."""
    env = {k: v for k, v in base.items() if not k.startswith("VBX_")}
    env["VBX_SIGNING_CONFIG"] = "/nonexistent/signing.env"
    return env


def release_repo(directory: Path) -> None:
    """A throwaway repo where the real release.sh runs against stub neighbours.

    The interesting window in release.sh cannot be reached on the live
    repository without cutting a release: the tag has to exist before the build,
    so proving that a failed build takes the tag back means letting a build
    fail. Here the build is a stub that exits 1, the signing check is a stub
    that passes, and nothing is compiled, signed or submitted.

    The script under test is the real one — this stubs its neighbours, not its
    control flow, which is where the tag is created and taken back.
    """
    scripts = directory / "scripts"
    scripts.mkdir(parents=True)
    target = scripts / RELEASE.name
    target.write_bytes(RELEASE.read_bytes())
    target.chmod(0o755)

    template = directory / "packaging" / "homebrew" / CASK_TEMPLATE.name
    template.parent.mkdir(parents=True)
    template.write_bytes(CASK_TEMPLATE.read_bytes())

    stubs = {
        # Preflight's signing check, passing: what is being tested is what
        # happens after the tag, and an unconfigured machine never gets there.
        "package-app.sh": "#!/usr/bin/env bash\necho 'CONFIG OK'\n",
        # The version is whatever tag HEAD carries, which is how the real one
        # behaves once release.sh has tagged.
        "version.sh": (
            "#!/usr/bin/env bash\n"
            "[[ \"${1-}\" == --check ]] && exit 0\n"
            "git describe --tags --exact-match HEAD 2>/dev/null || echo 0.0.0\n"
        ),
        # A build that fails — a compile error, a notarization that never came
        # back, a Ctrl-C. All of them abort with the tag already created.
        "build-app.sh": "#!/usr/bin/env bash\necho 'boom' >&2\nexit 1\n",
    }
    for name, body in stubs.items():
        stub = scripts / name
        stub.write_text(body)
        stub.chmod(0o755)

    env = {**os.environ, **GIT_ENV}
    subprocess.run(["git", "init", "-q"], cwd=directory, check=True,
                   capture_output=True, env=env)
    (directory / "README.md").write_text("A scratch repository.\n")
    subprocess.run(["git", "add", "."], cwd=directory, check=True,
                   capture_output=True, env=env)
    subprocess.run(["git", "commit", "-qm", "Everything"], cwd=directory, check=True,
                   capture_output=True, env=env)


def tags_in(directory: Path) -> list[str]:
    out = subprocess.run(["git", "tag"], cwd=directory, capture_output=True, text=True)
    return out.stdout.split()


def test_a_failed_release_takes_its_tag_back() -> None:
    """A release that does not finish must not spend the version.

    The tag cannot be created any later than it is — the version is read out of
    git, so there is nothing to build until it exists — and everything expensive
    happens after it: a universal build, then minutes in Apple's notary queue.
    A failure there used to leave the tag, and the next attempt was refused with
    "already exists; a published version is never re-cut" for a version nothing
    was ever published under.
    """
    print("\nA release that does not finish")
    with tempfile.TemporaryDirectory() as raw:
        repo = Path(raw) / "failing"
        release_repo(repo)

        result = subprocess.run(
            [str(repo / "scripts" / "release.sh"), "--tag", "9.9.9"],
            cwd=repo, capture_output=True, text=True, env={**os.environ, **GIT_ENV})
        check("a failed build fails the release", result.returncode != 0)
        check("...and the tag it created is taken back", tags_in(repo) == [],
              f"left {tags_in(repo)}")
        # Silence here would read as "nothing happened", and something did:
        # the tag existed for the length of the build.
        check("...and it says the tag was removed", "Removed 9.9.9" in result.stderr,
              result.stderr.strip()[-160:])

        # The dangerous direction. A tag that was already there is somebody's
        # release, and preflight refusing this one is not a licence to delete it.
        subprocess.run(["git", "tag", "-a", "1.0.0", "-m", "vbx 1.0.0"], cwd=repo,
                       check=True, capture_output=True, env={**os.environ, **GIT_ENV})
        result = subprocess.run(
            [str(repo / "scripts" / "release.sh"), "--tag", "1.0.0"],
            cwd=repo, capture_output=True, text=True, env={**os.environ, **GIT_ENV})
        check("a tag that already exists is refused", result.returncode != 0)
        check("...and a tag this run did not create survives", "1.0.0" in tags_in(repo))

        # A dry run creates no tag, so it has none to take back and must not
        # report one — the message is what tells a reader the difference.
        result = subprocess.run(
            [str(repo / "scripts" / "release.sh"), "--dry-run", "--tag", "2.0.0"],
            cwd=repo, capture_output=True, text=True, env={**os.environ, **GIT_ENV})
        check("a dry run creates no tag", "2.0.0" not in tags_in(repo))
        check("...and reports removing nothing", "Removed 2.0.0" not in result.stderr)


GIT_ENV = {
    "GIT_AUTHOR_NAME": "Test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
    "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.invalid",
}


def bump_repo(directory: Path) -> None:
    """A throwaway repo carrying both versioning scripts, so the bump can run.

    No remote, so the label lookup cannot answer and the default path is exercised —
    which is the one that matters, since the default is what fires when nobody
    labelled the PR.
    """
    (directory / "scripts").mkdir(parents=True)
    for script in (BUMP, NOTES, DOCS_BUILD):
        target = directory / "scripts" / script.name
        target.write_bytes(script.read_bytes())
        target.chmod(0o755)
    (directory / "docs").mkdir()
    # A page to generate, so `docs/html/` is real here and the bump's
    # regeneration is exercised rather than skipped.
    (directory / "docs" / "README.md").write_text("# Scratch\n\nA page.\n")
    # Pre-vendored, so building never reaches for the CDN: a test that fetches
    # is a test that fails on a plane.
    assets = directory / "docs" / "html" / "assets"
    assets.mkdir(parents=True)
    (assets / "mermaid.min.js").write_text("/* stub */\n")
    subprocess.run(["git", "init", "-q"], cwd=directory, check=True,
                   capture_output=True, env={**os.environ, **GIT_ENV})


def commit(directory: Path, subject: str) -> None:
    (directory / "work").write_text(subject)
    env = {**os.environ, **GIT_ENV}
    subprocess.run(["git", "add", "."], cwd=directory, check=True,
                   capture_output=True, env=env)
    subprocess.run(["git", "commit", "-qm", subject], cwd=directory, check=True,
                   capture_output=True, env=env)


def commit_bead(directory: Path, subject: str) -> None:
    """A commit that touches nothing but `.beads/` — tracker bookkeeping.

    Exactly what `br create` followed by a squash-merge leaves behind, which is
    the shape the bump has to decline.
    """
    beads = directory / ".beads"
    beads.mkdir(exist_ok=True)
    with (beads / "issues.jsonl").open("a") as handle:
        handle.write(f'{{"id":"vbx-{len(subject)}","title":"{subject}"}}\n')
    env = {**os.environ, **GIT_ENV}
    subprocess.run(["git", "add", "."], cwd=directory, check=True,
                   capture_output=True, env=env)
    subprocess.run(["git", "commit", "-qm", subject], cwd=directory, check=True,
                   capture_output=True, env=env)


def run_bump(directory: Path, *args: str) -> subprocess.CompletedProcess[str]:
    # A scratch repository has no forge to ask, so its label lookup fails; under
    # GITHUB_ACTIONS that now refuses the bump (vbx-kauk). These runs exercise
    # the local default, so the variable is dropped — the CI refusal has its own
    # test, with a stub `curl`.
    env = {**os.environ, **GIT_ENV}
    env.pop("GITHUB_ACTIONS", None)
    return subprocess.run(
        [str(directory / "scripts" / "version-bump.sh"), *args],
        cwd=directory, capture_output=True, text=True, env=env)


def test_version_bump() -> None:
    """The version advances from what merged, and never twice for one commit."""
    print("\nVersion bump")
    check("version-bump.sh is executable", os.access(BUMP, os.X_OK))
    syntax = subprocess.run(["bash", "-n", str(BUMP)], capture_output=True, text=True)
    check("version-bump.sh parses", syntax.returncode == 0, syntax.stderr.strip())
    # macOS's own bash is 3.2, and CI's macOS runner runs the scripts under it:
    # `mapfile` failed every bump there (vbx-cbhs). Bash 4 builtins stay out.
    bash4 = [f"{script.name}: {word}" for script in sorted((ROOT / "scripts").glob("*.sh"))
             for word in ("mapfile", "readarray", "declare -A")
             if re.search(rf"^\s*[^#\n]*\b{word}\b", script.read_text(), re.M)]
    check("no script needs bash 4", not bash4, ", ".join(bash4))

    result = subprocess.run([str(BUMP), "--nonsense"], capture_output=True, text=True)
    check("an unknown flag is rejected", result.returncode == 2)

    text = BUMP.read_text()
    check("a breaking change before 1.0.0 bumps minor",
          "major on a 0.x version bumps MINOR" in text)

    with tempfile.TemporaryDirectory() as raw:
        first = Path(raw) / "first"
        bump_repo(first)
        commit(first, "Do the first thing")
        result = run_bump(first, "--dry-run")
        check("the first release starts from 0.0.0",
              "0.0.0 -> 0.0.1 (patch)" in result.stdout, result.stdout.strip())
        # A silent default is how a feature ships as a patch and nobody notices.
        check("the default level says which rule fired",
              "no-labels" in result.stdout or "no-pr-reference" in result.stdout)
        check("a dry run creates no tag",
              subprocess.run(["git", "tag"], cwd=first, capture_output=True,
                             text=True).stdout.strip() == "")

        # A lookup that fails is not a PR without labels (vbx-kauk): the default
        # names the failure, and under GITHUB_ACTIONS nothing is tagged. The stub
        # `curl` records what it was asked, and stands in for the forge.
        stub = Path(raw) / "stub"
        stub.mkdir()
        asked = Path(raw) / "asked"
        forge = stub / "curl"
        refuse = "#!/bin/sh\necho 'HTTP 401' >&2\nexit 22\n"
        forge.write_text(refuse)
        forge.chmod(0o755)
        add_origin = lambda repo: subprocess.run(
            ["git", "remote", "add", "origin", "https://someone@forge.invalid/acme/widget.git"],
            cwd=repo, check=True, capture_output=True)
        failing = Path(raw) / "failing"
        bump_repo(failing)
        add_origin(failing)
        commit(failing, "Land a labelled change (#7)")
        stub_env = {**os.environ, **GIT_ENV, "PATH": f"{stub}:{os.environ['PATH']}",
                    "FORGEJO_TOKEN": "not-a-real-token"}
        stub_env.pop("GITHUB_ACTIONS", None)
        local = subprocess.run([str(failing / "scripts" / "version-bump.sh"), "--dry-run"],
                               cwd=failing, capture_output=True, text=True, env=stub_env)
        check("a failing lookup is reported as lookup-failed, not no-labels",
              "lookup-failed" in local.stdout and "no-labels" not in local.stdout,
              local.stdout.strip())
        ci = subprocess.run([str(failing / "scripts" / "version-bump.sh")],
                            cwd=failing, capture_output=True, text=True,
                            env={**stub_env, "GITHUB_ACTIONS": "true"})
        check("under GITHUB_ACTIONS a failed lookup fails the bump",
              ci.returncode != 0 and "refusing to tag" in ci.stderr, ci.stderr.strip())
        check("...and tags nothing",
              subprocess.run(["git", "tag"], cwd=failing, capture_output=True,
                             text=True).stdout.strip() == "")

        # A merge-commit PR (vbx-6jt3): its side-branch commits carry no `(#N)`
        # and the merge commit is the only place the PR number is. PR #207 was
        # one, carried semver:minor, and was tagged a patch.
        merged = Path(raw) / "merged"
        bump_repo(merged)
        commit(merged, "Base")
        run_bump(merged)
        env = {**os.environ, **GIT_ENV}
        git = lambda *a: subprocess.run(["git", *a], cwd=merged, check=True,
                                        capture_output=True, env=env)
        git("checkout", "-qb", "side")
        commit(merged, "feat: add a thing")
        commit(merged, "fix: mend a thing")
        git("checkout", "-q", "-")
        git("merge", "--no-ff", "-q", "side", "-m",
            "Merge pull request #9 from someone/side", "-m", "Add the thing")
        add_origin(merged)
        forge.write_text(f"#!/bin/sh\necho \"$@\" >> '{asked}'\n"
                         "echo '{\"labels\": [{\"name\": \"semver:minor\"}]}'\n")
        result = subprocess.run([str(merged / "scripts" / "version-bump.sh"), "--dry-run"],
                                cwd=merged, capture_output=True, text=True, env=stub_env)
        check("a merge-commit PR's label sets the level",
              "0.0.1 -> 0.1.0 (minor)" in result.stdout, result.stdout.strip())
        check("...once, for the whole merge, titled from the PR",
              result.stdout.count("Change: minor") == 1
              and "Change: minor: Add the thing (#9)" in result.stdout, result.stdout.strip())
        check("...and its side commits are not read as unlabelled",
              "no-pr-reference" not in result.stdout, result.stdout.strip())
        request = asked.read_text()
        check("the label is asked of the forge origin names, without its user name",
              "https://forge.invalid/api/v1/repos/acme/widget/pulls/9" in request, request.strip())
        check("...and the token is not in curl's arguments",
              "not-a-real-token" not in request, request.strip())

        # Forgejo writes its merge subject differently from GitHub, with the
        # title in it (ADR-033). Read as GitHub's, it names no PR and the whole
        # merge would be skipped: a feature landing without a release.
        moved = Path(raw) / "moved"
        bump_repo(moved)
        commit(moved, "Base")
        run_bump(moved)
        add_origin(moved)
        in_moved = lambda *a: subprocess.run(["git", *a], cwd=moved, check=True,
                                             capture_output=True, env=env)
        in_moved("checkout", "-qb", "side")
        commit(moved, "feat: add another thing")
        in_moved("checkout", "-q", "-")
        in_moved("merge", "--no-ff", "-q", "side", "-m",
                 "Merge pull request 'Add the \"other\" thing' (#3) from side into main",
                 "-m", "Reviewed-on: https://forge.invalid/acme/widget/pulls/3")
        result = subprocess.run([str(moved / "scripts" / "version-bump.sh"), "--dry-run"],
                                cwd=moved, capture_output=True, text=True, env=stub_env)
        check("a Forgejo merge commit's label and title are read too",
              'Change: minor: Add the "other" thing (#3)' in result.stdout, result.stdout.strip())
        forge.write_text(refuse)

        again = Path(raw) / "again"
        bump_repo(again)
        commit(again, "Do a thing")
        result = run_bump(again)
        check("a real run tags", result.returncode == 0 and "Tagged 0.0.1" in result.stdout,
              result.stdout.strip() + result.stderr.strip())
        check("the notes list the release",
              "## 0.0.1" in (again / "docs" / "RELEASES.md").read_text())
        check("a patch lands under Fixes",
              "### Fixes" in (again / "docs" / "RELEASES.md").read_text())

        # Re-running on the same commit — a retried workflow job — must not cut
        # a second version for no change.
        result = run_bump(again)
        check("a second run on the same commit is a no-op",
              "nothing to bump" in result.stdout, result.stdout.strip())
        tags = subprocess.run(["git", "tag"], cwd=again, capture_output=True,
                              text=True).stdout.split()
        check("...and leaves exactly one tag, unprefixed", tags == ["0.0.1"], str(tags))

        # Nothing landed since the tag: also nothing to bump, but for a
        # different reason, and it should say so rather than cut an empty patch.
        empty = Path(raw) / "empty"
        bump_repo(empty)
        commit(empty, "Do a thing")
        run_bump(empty)
        result = run_bump(empty, "--dry-run")
        check("a run with nothing new is a no-op", "nothing to bump" in result.stdout)


def test_beads_source_repo_check() -> None:
    """Every bead should say it came from this repository.

    `br` stamps `source_repo` with the basename of the directory it runs in, and
    this repo's discipline is that every session works in a worktree — so the
    two rules fight, and 30 of 54 records named a throwaway topic directory that
    no longer exists. There is no way to set the value correctly at creation
    time (`br create` has no flag, `.beads/config.yaml` has no key), so a
    failing check is what replaces a rule nobody can be relied on to remember.
    """
    print("\nBeads source_repo")
    # The live-repo run is its own step in scripts/verify.sh (vbx-cbhs); it is not
    # repeated here.

    # The canonical value comes from git, not a constant, so it is right from a
    # worktree too — which is where nearly every bead is now created.
    source = BEADS_CHECK.read_text()
    check("the canonical name comes from git", "--git-common-dir" in source)
    check("...not from a hard-coded name", '"vbx"' not in source)

    # And it can fail: a check that cannot is worse than none.
    with tempfile.TemporaryDirectory() as raw:
        scratch = Path(raw) / "repo"
        (scratch / ".beads").mkdir(parents=True)
        (scratch / "scripts").mkdir()
        target = scratch / "scripts" / BEADS_CHECK.name
        target.write_bytes(BEADS_CHECK.read_bytes())
        target.chmod(0o755)
        subprocess.run(["git", "init", "-q"], cwd=scratch, check=True,
                       capture_output=True, env={**os.environ, **GIT_ENV})
        (scratch / ".beads" / "issues.jsonl").write_text(
            json.dumps({
                "id": "scr-1", "title": "from a worktree",
                "source_repo": "some-topic-branch",
                "source_repo_path": "/gone/some-topic-branch",
            }) + "\n")
        drifted = subprocess.run(
            [sys.executable, str(target)], cwd=scratch, capture_output=True, text=True)
        check("a foreign stamp is caught", drifted.returncode == 1,
              (drifted.stdout + drifted.stderr).strip())
        check("...and the offending repo is named",
              "some-topic-branch" in drifted.stderr, drifted.stderr.strip())

        # A path is judged only on the machine it names (vbx-cbhs): CI checks out
        # under /home/runner, and a record stamped on a developer's Mac must not
        # fail there. A path that exists here and is not this checkout still does.
        other = Path(raw) / "other"
        other.mkdir()
        for label, where, code in (
                ("a path on another machine is not judged", "/nowhere/else/repo", 0),
                ("...but another checkout on this one is", str(other), 1)):
            (scratch / ".beads" / "issues.jsonl").write_text(
                json.dumps({"id": "scr-1", "title": "stamped", "source_repo": "repo",
                            "source_repo_path": where}) + "\n")
            ran = subprocess.run(
                [sys.executable, str(target)], cwd=scratch, capture_output=True, text=True)
            check(label, ran.returncode == code, (ran.stdout + ran.stderr).strip())


def jsonl_field(path: Path, issue: str, key: str) -> object:
    for line in path.read_text().splitlines():
        if line.strip():
            row = json.loads(line)
            if row.get("id") == issue:
                return row.get(key)
    return None


def test_br_worktree_writes_land_in_the_main_checkout() -> None:
    """The `br` behaviour CLAUDE.md's beads rules rest on, measured, not recalled.

    CLAUDE.md once said `br update --description-file` was a silent no-op. It
    is not: run from a worktree, *every* unpinned `br` write resolves to the main
    checkout's workspace, so the worktree's export is untouched and the write
    looks lost. And `br update` takes `--source-repo`, which `beads-check.py
    --fix` relies on, while `br create` does not. If a `br` release changes any
    of that, this fails and the rules get rewritten — instead of going stale the
    way the description-file one did.
    """
    print("\nbr writes from a worktree")
    br = shutil.which("br")
    if not br:
        # Said out loud: a skip that printed nothing would read as a pass.
        print("  skip  br is not on the PATH")
        return

    def run(args: list[str], cwd: Path, env: dict[str, str] | None = None
            ) -> subprocess.CompletedProcess[str]:
        return subprocess.run(args, cwd=cwd, capture_output=True, text=True,
                              env={**os.environ, **GIT_ENV, **(env or {})})

    update_help = run([br, "update", "--help"], ROOT).stdout
    create_help = run([br, "create", "--help"], ROOT).stdout
    check("br update takes --source-repo",
          "--source-repo " in update_help and "--source-repo-path" in update_help)
    check("...and br create does not", "--source-repo" not in create_help)

    with tempfile.TemporaryDirectory() as raw:
        base = Path(raw)
        repo = base / "repo"
        repo.mkdir()
        run(["git", "init", "-q", "-b", "main"], repo)
        run([br, "init", "--prefix", "tst"], repo)
        created = run([br, "create", "--title", "probe", "-d", "old text " * 8, "--json"], repo)
        payload = json.loads(created.stdout)
        issue = (payload[0] if isinstance(payload, list) else payload)["id"]
        run([br, "sync", "--flush-only"], repo)
        run(["git", "add", "-A"], repo)
        run(["git", "commit", "-q", "-m", "init"], repo)
        main_jsonl = repo / ".beads" / "issues.jsonl"

        body = base / "body.md"
        body.write_text("written from a file, in the checkout " * 3)
        result = run([br, "update", issue, "--description-file", str(body), "--json"], repo)
        check("--description-file writes in a plain checkout",
              result.returncode == 0
              and jsonl_field(main_jsonl, issue, "description") == body.read_text(),
              (result.stdout + result.stderr).strip()[-300:])

        short = base / "short.md"
        short.write_text("x")
        result = run([br, "update", issue, "--description-file", str(short), "--json"], repo)
        check("a shrink below half is refused, not lost",
              result.returncode != 0 and "VALIDATION_FAILED" in result.stdout,
              (result.stdout + result.stderr).strip()[-300:])

        run(["git", "commit", "-q", "-am", "after"], repo)
        topic = repo / ".claude" / "worktrees" / "topic"
        run(["git", "worktree", "add", "-q", str(topic), "-b", "topic"], repo)
        topic_jsonl = topic / ".beads" / "issues.jsonl"
        before = topic_jsonl.read_text()

        body.write_text("written from a file, in a worktree " * 3)
        result = run([br, "update", issue, "--description-file", str(body), "--json"], topic)
        check("an unpinned write from a worktree exits 0", result.returncode == 0,
              (result.stdout + result.stderr).strip()[-300:])
        check("...leaves the worktree's export untouched", topic_jsonl.read_text() == before)
        check("...and lands in the main checkout",
              jsonl_field(main_jsonl, issue, "description") == body.read_text())

        pinned = {"BEADS_DB": str(topic / ".beads" / "beads.db")}
        result = run([br, "update", issue, "--source-repo", "pinned",
                      "--source-repo-path", "/pinned/path", "--json"], topic, pinned)
        check("BEADS_DB pins a worktree write to the worktree",
              result.returncode == 0
              and jsonl_field(topic_jsonl, issue, "source_repo") == "pinned"
              and jsonl_field(main_jsonl, issue, "source_repo") != "pinned",
              (result.stdout + result.stderr).strip()[-300:])
        # br 0.7.5 keeps source_repo_path in the database and out of the
        # export, which is why beads-check judges the path only where the
        # export shows one. If a br release exports it again, this says so.
        shown = run([br, "show", issue, "--json"], topic, pinned).stdout
        check("source_repo_path is kept in the database",
              "/pinned/path" in shown, shown.strip()[-300:])
        check("...and left out of the export",
              jsonl_field(topic_jsonl, issue, "source_repo_path") is None,
              str(jsonl_field(topic_jsonl, issue, "source_repo_path")))


def test_br_failure_envelopes_vbx_recognises() -> None:
    """The `br` failure shapes `BeadWriter` keys on, measured, not recalled.

    vbx-be9: br 0.7.5 changed how a write fails. A stock SQLite process killed
    mid-write leaves a WAL with frames and no shm; the next br write must refuse
    with exit 6 and `SYNC_CONFLICT` on stdout, nothing written, because
    BeadWriter neither retries it nor treats it like 0.7.4's "recovery in
    progress", which a reader-then-write must no longer produce. If a br
    release changes either, this fails and BeadWriter gets revisited.
    """
    print("\nbr failure envelopes")
    br = shutil.which("br")
    sqlite3 = shutil.which("sqlite3")
    if not br or not sqlite3:
        print("  skip  br or sqlite3 is not on the PATH")
        return

    def run(args: list[str], cwd: Path) -> subprocess.CompletedProcess[str]:
        env = {k: v for k, v in os.environ.items() if k != "BEADS_DB"}
        return subprocess.run(args, cwd=cwd, capture_output=True, text=True,
                              env={**env, **GIT_ENV})

    with tempfile.TemporaryDirectory() as raw:
        repo = Path(raw).resolve() / "repo"
        repo.mkdir()
        run(["git", "init", "-q", "-b", "main"], repo)
        run([br, "init", "--prefix", "tst"], repo)
        created = run([br, "create", "--title", "probe", "--json"], repo)
        payload = json.loads(created.stdout)
        issue = (payload[0] if isinstance(payload, list) else payload)["id"]
        db = repo / ".beads" / "beads.db"

        run([sqlite3, str(db), "select count(*) from issues"], repo)
        result = run([br, "update", issue, "--priority", "3", "--json"], repo)
        check("a write after a stock sqlite3 reader succeeds (0.7.4 failed once)",
              result.returncode == 0 and "recovery in progress" not in result.stdout,
              (result.stdout + result.stderr).strip()[-300:])

        # A stock sqlite3 killed mid-write: a WAL holding frames, then no shm.
        stock = subprocess.Popen(
            [sqlite3, str(db)], stdin=subprocess.PIPE, stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL, text=True)
        assert stock.stdin is not None
        stock.stdin.write("PRAGMA wal_autocheckpoint=0;\n"
                          "update issues set title='crash';\n")
        stock.stdin.flush()
        time.sleep(1)
        stock.kill()
        stock.wait()
        shm = repo / ".beads" / "beads.db-shm"
        if shm.exists():
            shm.unlink()
        result = run([br, "update", issue, "--priority", "2", "--json"], repo)
        try:
            error = json.loads(result.stdout)["error"]
        except (ValueError, KeyError):
            error = {}
        check("a WAL with uncheckpointed frames is refused: exit 6, SYNC_CONFLICT",
              result.returncode == 6 and error.get("code") == "SYNC_CONFLICT",
              (result.stdout + result.stderr).strip()[-300:])
        check("...with a message, retryable false and stderr empty",
              bool(error.get("message")) and error.get("retryable") is False
              and result.stderr.strip() == "",
              (result.stdout + result.stderr).strip()[-300:])
        check("...and it is not the 0.7.4 recovery text BeadWriter retries on",
              "recovery in progress" not in result.stdout)


def test_beads_fix_from_a_worktree() -> None:
    """`beads-check.py --fix` fixes the export it checked, wherever it runs.

    Regression (vbx-p00): `--fix` called a bare `br update`, which from a
    worktree resolves to the main checkout's workspace. The shared tree's
    export was rewritten, the worktree's kept its wrong stamps, and the check
    went on failing straight after reporting a fix.
    """
    print("\nbeads-check --fix from a worktree")
    br = shutil.which("br")
    if not br:
        print("  skip  br is not on the PATH")
        return

    def run(args: list[str], cwd: Path, env: dict[str, str] | None = None
            ) -> subprocess.CompletedProcess[str]:
        base = {k: v for k, v in os.environ.items() if k != "BEADS_DB"}
        return subprocess.run(args, cwd=cwd, capture_output=True, text=True,
                              env={**base, **GIT_ENV, **(env or {})})

    with tempfile.TemporaryDirectory() as raw:
        repo = Path(raw).resolve() / "repo"
        (repo / "scripts").mkdir(parents=True)
        (repo / "scripts" / BEADS_CHECK.name).write_bytes(BEADS_CHECK.read_bytes())
        run(["git", "init", "-q", "-b", "main"], repo)
        run([br, "init", "--prefix", "tst"], repo)
        created = run([br, "create", "--title", "probe", "--json"], repo)
        payload = json.loads(created.stdout)
        issue = (payload[0] if isinstance(payload, list) else payload)["id"]
        run([br, "sync", "--flush-only"], repo)
        main_jsonl = repo / ".beads" / "issues.jsonl"
        # Stamp the main checkout correctly, so only the worktree is wrong.
        fixed = run([sys.executable, "scripts/" + BEADS_CHECK.name, "--fix"], repo)
        check("--fix in the main checkout succeeds", fixed.returncode == 0,
              (fixed.stdout + fixed.stderr).strip()[-300:])
        run(["git", "add", "-A"], repo)
        run(["git", "commit", "-q", "-m", "init"], repo)

        topic = repo / ".claude" / "worktrees" / "topic"
        run(["git", "worktree", "add", "-q", str(topic), "-b", "topic"], repo)
        topic_jsonl = topic / ".beads" / "issues.jsonl"
        rows = [json.loads(line) for line in topic_jsonl.read_text().splitlines() if line]
        for row in rows:
            row["source_repo"] = "some-topic"
            row["source_repo_path"] = "/gone/some-topic"
        topic_jsonl.write_text("".join(json.dumps(row) + "\n" for row in rows))
        main_before = main_jsonl.read_bytes()

        script = [sys.executable, "scripts/" + BEADS_CHECK.name]
        result = run([*script, "--fix"], topic)
        output = (result.stdout + result.stderr).strip()
        check("--fix from a worktree exits 0", result.returncode == 0, output[-400:])
        check("...names the database it wrote through",
              str(topic / ".beads" / "beads.db") in result.stdout, output[-400:])
        check("...fixes the worktree's export",
              jsonl_field(topic_jsonl, issue, "source_repo") == "repo",
              str(jsonl_field(topic_jsonl, issue, "source_repo")))
        check("...and leaves the main checkout's byte-identical",
              main_jsonl.read_bytes() == main_before)
        recheck = run(script, topic)
        check("...so the check passes afterwards", recheck.returncode == 0,
              (recheck.stdout + recheck.stderr).strip()[-300:])

        # A BEADS_DB that is not this export's database is honoured, and the
        # re-read catches that the fix landed somewhere else.
        topic_jsonl.write_text("".join(json.dumps(row) + "\n" for row in rows))
        elsewhere = {"BEADS_DB": str(repo / ".beads" / "beads.db")}
        result = run([*script, "--fix"], topic, elsewhere)
        output = (result.stdout + result.stderr).strip()
        check("a fix that lands elsewhere fails", result.returncode == 1, output[-400:])
        check("...naming BEADS_DB as the source", "from BEADS_DB" in result.stdout,
              output[-400:])
        check("...and saying the stamps did not land", "still carry" in result.stderr,
              output[-400:])


# Every file `br` writes beside its database. Names are the ones observed on
# disk — not paraphrased from a glob — so a rule that stops matching a real
# name fails here.
BR_SIDE_FILES = (
    # SQLite family, plus fsqlite 0.2+'s WAL durability sidecars (br 0.7).
    "beads.db", "beads.db-journal", "beads.db-shm", "beads.db-wal",
    "beads.db-wal-cert", "beads.db-wal-cert-head",
    "beads.db-fsqlite-ns-gate", "beads.db-fsqlite-ns-use",
    # fsqlite 0.3.6+ engine-upgrade bookkeeping.
    "beads.db.fsqlite-migration-state",
    # The vacuum copies `br doctor migrate-schema apply` leaves behind.
    ".beads.db.schema-migration-20261001T190951.278593Z-58810-0.vacuum-fsqlite-ns-gate",
    ".beads.db.schema-migration-20261001T190951.278593Z-58810-0.vacuum-fsqlite-ns-use",
    ".beads.db.schema-migration-20261001T190951.278593Z-58810-0.vacuum-wal-cert",
    ".beads.db.schema-migration-20261001T190951.278593Z-58810-0.vacuum-wal-cert-head",
    ".beads.db.schema-migration-20261001T190951.278593Z-58810-0.vacuum.fsqlite-migration-state",
    ".beads.vacuum.4242.tmp-fsqlite-ns-use",
    # Locks, including br 0.7's per-resource and transition locks.
    ".write.lock", ".sync.lock", ".beads.lock", ".bv.lock",
    ".br-db-openers-6314d5bd16bc0083c899e1ba.lock",
    ".br-db-openers-cac7a434a9d8fbe74e5abec6.transition.lock",
    ".br-db-write-e57ffe5bef90950c44307cec.lock",
    ".br-jsonl-write-a3726c57a39d2b6e1b871fb0.lock",
    ".write-waiters.lock/waiter",
    # Directories: history, recovery, and the WAL-index quarantines br 0.7
    # leaves beside the database (not in br's own canonical .gitignore).
    ".br_history/issues.20260823.jsonl",
    ".br_recovery/run-1/beads.db-wal.truncated-wal",
    ".br-wal-index-x7Q2a/receipt.json",
    # Odds and ends.
    "last-touched", "beads.base.jsonl", "sync_base.jsonl",
)

# What the workspace is: committed on purpose, and must stay committable.
BEADS_TRACKED = (".gitignore", "config.yaml", "issues.jsonl")


def test_beads_side_files_are_ignored() -> None:
    """`.beads/.gitignore` covers what `br` writes, and nothing it should not.

    br 0.7 added WAL-cert, migration-state and quarantine files the old rules
    let through, so they sat untracked in every checkout — one `git add .beads`
    from committing a machine's database state (vbx-1a7). `--no-index` asks
    about the *patterns*, so a tracked file is judged by the rules too rather
    than passing because it is already in the index.
    """
    print("\nbr's side files are ignored")

    def ignored(name: str) -> bool:
        return subprocess.run(
            ["git", "-C", str(ROOT), "check-ignore", "-q", "--no-index",
             f".beads/{name}"]).returncode == 0

    for name in BR_SIDE_FILES:
        check(f".beads/{name} is ignored", ignored(name),
              "a `git add .beads` would commit it")

    tracked = subprocess.run(
        ["git", "-C", str(ROOT), "ls-files", ".beads"],
        capture_output=True, text=True, check=True).stdout.split()
    check("the tracked set is exactly the workspace files",
          sorted(tracked) == sorted(f".beads/{n}" for n in BEADS_TRACKED),
          f"tracked: {tracked}")
    for name in BEADS_TRACKED:
        check(f".beads/{name} is NOT ignored", not ignored(name),
              "the rules would drop a file the workspace needs")


def run_notices_check(gomod: str, notices: str) -> subprocess.CompletedProcess[str]:
    """Run build-notices.py --check against a scratch go.mod and notices file."""
    with tempfile.TemporaryDirectory() as raw:
        scratch = Path(raw)
        (scratch / "scripts").mkdir()
        (scratch / "Engine" / "bridge").mkdir(parents=True)
        (scratch / "Resources").mkdir()
        target = scratch / "scripts" / NOTICES.name
        target.write_bytes(NOTICES.read_bytes())
        (scratch / "Engine" / "bridge" / "go.mod").write_text(gomod)
        (scratch / "Resources" / "ACKNOWLEDGEMENTS.md").write_text(notices)
        return subprocess.run([sys.executable, str(target), "--check"],
                              capture_output=True, text=True)


def notices_for(modules: dict[str, str]) -> str:
    """A minimal notices file in the generator's shape, rider included."""
    body = "".join(f"### {name}\n\nVersion {version}\n\n```\nlicence\n```\n\n"
                   for name, version in modules.items())
    return f"# Acknowledgements\n\nADDITIONAL RIDER / RESTRICTION\n\n{body}"


def test_notices_check_catches_version_drift() -> None:
    """Regression for 2026-10-01: stale notices passed `--check`.

    Bumping beads_viewer from v0.20.0 to v0.25.2 moved fourteen modules, and
    `build-notices.py --check` still passed against acknowledgements written
    for the old versions, because it only checked that each module was named.
    A module's licence can change between releases — bv's rider is part of
    its — so the version is part of what the notices attest to.
    """
    print("\nAcknowledgements")
    # The live-repo run is its own step in scripts/verify.sh (vbx-cbhs).
    gomod = ("module example\n\ngo 1.26.0\n\nrequire (\n"
             "\tgithub.com/Dicklesworthstone/beads_viewer v0.25.2\n"
             "\tmodernc.org/sqlite v1.58.0 // indirect\n)\n")
    current = {"github.com/Dicklesworthstone/beads_viewer": "v0.25.2",
               "modernc.org/sqlite": "v1.58.0"}

    agreeing = run_notices_check(gomod, notices_for(current))
    check("notices at go.mod's versions pass", agreeing.returncode == 0,
          (agreeing.stdout + agreeing.stderr).strip())

    stale = run_notices_check(
        gomod, notices_for({**current,
                            "github.com/Dicklesworthstone/beads_viewer": "v0.20.0"}))
    check("a module acknowledged at an old version is caught", stale.returncode == 1,
          (stale.stdout + stale.stderr).strip())
    check("...and the module and both versions are named",
          "beads_viewer (notices v0.20.0, go.mod v0.25.2)" in stale.stderr,
          stale.stderr.strip())

    missing = run_notices_check(
        gomod, notices_for({"github.com/Dicklesworthstone/beads_viewer": "v0.25.2"}))
    check("a module missing from the notices is caught", missing.returncode == 1)
    check("...and named", "modernc.org/sqlite" in missing.stderr, missing.stderr.strip())

    extra = run_notices_check(
        gomod, notices_for({**current, "github.com/gone/away": "v1.0.0"}))
    check("a module dropped from go.mod but still acknowledged is caught",
          extra.returncode == 1)
    check("...and named", "github.com/gone/away" in extra.stderr, extra.stderr.strip())

    riderless = run_notices_check(
        gomod, notices_for(current).replace("ADDITIONAL RIDER / RESTRICTION", ""))
    check("a missing rider is still caught", riderless.returncode == 1,
          riderless.stderr.strip())


def test_docs_html_check() -> None:
    """The generated HTML has to still match the Markdown it came from.

    `docs/html/` is committed, and before this nothing regenerated it when a
    release rewrote `docs/RELEASES.md` — so the page listing releases was the
    one guaranteed to go stale, and it was two releases behind when that was
    found.
    """
    print("\nGenerated docs")
    # The live-repo run is its own step in scripts/verify.sh (vbx-cbhs).

    # Offline, like every other --check in the verify block. Asserted on the
    # source because a network call that happens to fail looks like a pass.
    source = DOCS_BUILD.read_text()
    body = source[source.index("def check(") : source.index('if __name__ ==')]
    check("--check does not fetch", "fetch_mermaid()" not in body)
    check("...and says so where it renders", "vendor=False" in body)

    # And it can actually fail: a check that cannot is worse than none.
    # On a scratch copy: build-docs.py derives its root from its own location, and
    # editing the tracked page in place would race the live `--check` that
    # scripts/verify.sh runs in parallel (vbx-cbhs).
    with tempfile.TemporaryDirectory() as raw:
        scratch = Path(raw)
        (scratch / "scripts").mkdir()
        shutil.copy2(DOCS_BUILD, scratch / "scripts" / DOCS_BUILD.name)
        shutil.copytree(ROOT / "docs", scratch / "docs")
        page = scratch / "docs" / "html" / "RELEASES.html"
        page.write_bytes(page.read_bytes() + b"\n<!-- drift -->\n")
        drifted = subprocess.run(
            [sys.executable, str(scratch / "scripts" / DOCS_BUILD.name), "--check"],
            cwd=scratch, capture_output=True, text=True)
        check("stale HTML is caught", drifted.returncode != 0)
        check("...and the stale page is named", "RELEASES.html" in drifted.stderr,
              drifted.stderr.strip())


def test_bump_regenerates_the_html() -> None:
    """Recording a release must not leave its own HTML behind.

    The release rewrites `docs/RELEASES.md`; the HTML generated from it is
    committed. Regenerating in `version-bump.sh` rather than in `release.yml`
    is what makes a bump run by hand leave the same tree as one run by the
    workflow.
    """
    print("\nBump regenerates the docs")
    with tempfile.TemporaryDirectory() as raw:
        repo = Path(raw) / "docs"
        bump_repo(repo)
        commit(repo, "Do a thing")
        result = run_bump(repo)
        check("the bump ran", result.returncode == 0,
              (result.stdout + result.stderr).strip())

        rendered = repo / "docs" / "html" / "RELEASES.html"
        check("the release notes were rendered", rendered.exists())
        check("...and list the release",
              rendered.exists() and "0.0.1" in rendered.read_text())

        # In the same commit, not left dirty for someone to notice later.
        dirty = subprocess.run(
            ["git", "status", "--porcelain"], cwd=repo,
            capture_output=True, text=True, env={**os.environ, **GIT_ENV}).stdout.strip()
        check("the tree is clean afterwards", dirty == "", dirty)
        tracked = subprocess.run(
            ["git", "ls-files", "docs/html"], cwd=repo,
            capture_output=True, text=True, env={**os.environ, **GIT_ENV}).stdout
        check("the HTML is committed", "RELEASES.html" in tracked, tracked.strip())


def test_beads_only_does_not_release() -> None:
    """Writing a bead down is not shipping anything.

    Beads land as ordinary squash-merged PRs, so without this rule every
    `br create` that reached main would cut a patch — a release whose notes
    describe an issue rather than a change anyone can install.
    """
    print("\nBeads-only commits")
    text = BUMP.read_text()
    check("the rule tests the diff, not the subject", "git show --pretty=format:" in text)

    with tempfile.TemporaryDirectory() as raw:
        # Nothing but bookkeeping since the tag: no bump, and a line saying so
        # rather than silence, which is indistinguishable from a script that
        # failed to see the commit at all.
        only = Path(raw) / "only"
        bump_repo(only)
        commit(only, "Do a thing")
        run_bump(only)
        commit_bead(only, "Track a thing (#1)")
        result = run_bump(only, "--dry-run")
        check("a bead-only commit does not bump",
              "nothing to bump" in result.stdout, result.stdout.strip())
        check("...and is named as bookkeeping rather than passed over silently",
              "beads-only" in result.stdout, result.stdout.strip())
        check("...and cuts no tag",
              subprocess.run(["git", "tag"], cwd=only, capture_output=True,
                             text=True).stdout.split() == ["0.0.1"])

        # A real change alongside bookkeeping still releases, and the notes
        # carry the change rather than the bead.
        mixed = Path(raw) / "mixed"
        bump_repo(mixed)
        commit(mixed, "Do a thing")
        run_bump(mixed)
        commit_bead(mixed, "Track a thing (#1)")
        commit(mixed, "Fix a real thing (#2)")
        result = run_bump(mixed, "--dry-run")
        check("a real change still bumps past bookkeeping",
              "0.0.1 -> 0.0.2 (patch)" in result.stdout, result.stdout.strip())

        mixed_real = run_bump(mixed)
        notes = (mixed / "docs" / "RELEASES.md").read_text()
        check("the release records the change",
              "Fix a real thing" in notes, mixed_real.stdout.strip())
        check("...and not the bead", "Track a thing" not in notes)

        # A commit that edits a bead *and* code is a real change. The rule is
        # "no file outside .beads/", not "any file inside it".
        both = Path(raw) / "both"
        bump_repo(both)
        commit(both, "Do a thing")
        run_bump(both)
        beads = both / ".beads"
        beads.mkdir(exist_ok=True)
        (beads / "issues.jsonl").write_text('{"id":"vbx-1"}\n')
        commit(both, "Change code and its bead (#3)")
        result = run_bump(both, "--dry-run")
        check("a commit touching code and a bead still bumps",
              "0.0.1 -> 0.0.2 (patch)" in result.stdout, result.stdout.strip())


def test_no_v_prefix() -> None:
    """The tag is the version. Nothing may prepend a v, or strip one.

    A `v` on the tag is a prefix that then has to be removed everywhere the
    version is actually used — the plist, the .dmg filename, the cask. Each of
    those is a place the strip can be forgotten, and forgetting it produces a
    cask version of "v0.2.0" that brew compares wrongly. Checked across the
    scripts rather than in one, because the convention drifts back one script at
    a time.
    """
    print("\nNo v prefix")
    for script in (BUMP, NOTES, RELEASE, VERSION, BUILD_APP):
        code = "\n".join(
            line for line in script.read_text().splitlines()
            if not line.lstrip().startswith("#"))
        check(f"{script.name} does not prepend a v",
              'v$VERSION' not in code and 'v$NEXT' not in code
              and '"v$' not in code and "v{version}" not in code)
        check(f"{script.name} does not strip a v",
              "#v}" not in code and 'removeprefix("v")' not in code)
        check(f"{script.name} does not match tags on a v",
              "'v[0-9]" not in code and '"v[0-9]' not in code)


def test_release_notes() -> None:
    """The notes are generated from the tags, and --check is offline."""
    print("\nRelease notes")
    check("release-notes.py is executable", os.access(NOTES, os.X_OK))
    text = NOTES.read_text()
    # The verify block runs offline; a --check that reaches GitHub would fail on
    # a plane and pass in CI, which is worse than not having it.
    check("the notes are read from git, not GitHub",
          "gh " not in text and "Change:" in text)

    # The live-repo `--check` is its own step in scripts/verify.sh (vbx-cbhs).

    with tempfile.TemporaryDirectory() as raw:
        stale = Path(raw) / "stale"
        bump_repo(stale)
        commit(stale, "Do a thing")
        run_bump(stale)
        notes = stale / "docs" / "RELEASES.md"
        notes.write_text(notes.read_text() + "\nhand-edited\n")
        result = subprocess.run(["python3", str(stale / "scripts" / "release-notes.py"),
                                 "--check"], capture_output=True, text=True)
        check("a hand-edited file is caught", result.returncode != 0)
        check("...and says how to fix it", "release-notes.py" in result.stderr)

    # PR numbers link to GitHub up to the last release cut there, and stay plain
    # after it: Forgejo's numbering restarted, so the same link would name another
    # PR (ADR-033). Nothing reads `origin`, so no clone's remote can change the
    # file or leak a user name into it (vbx-b90a).
    import importlib.util
    spec = importlib.util.spec_from_file_location("release_notes", NOTES)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    last = module.LAST_GITHUB_RELEASE
    major, minor, patch = (int(part) for part in last.split("."))
    after = f"{major}.{minor}.{patch + 1}"
    text = module.render([(after, "2026-12-22", [("Fixes", "Mend it (#5)")]),
                          (last, "2026-12-21", [("Fixes", "Mend that (#5)")]),
                          ("0.9.0", "2026-10-01", [("Fixes", "Mend this (#4)")])])
    link = "https://github.com/michel-onstein/vbx/pull"
    check("a PR of the last GitHub release links to GitHub",
          f"- Mend that ([#5]({link}/5))" in text, text)
    check("...as does one of an older version that sorts higher as text",
          f"- Mend this ([#4]({link}/4))" in text, text)
    check("a PR merged on Forgejo stays plain text", "- Mend it (#5)\n" in text, text)
    check("the notes do not depend on the origin remote",
          "get-url" not in NOTES.read_text())

    # Regression (vbx-kgpj): CI tags nearly every merge, and a fetch brings the
    # tag of a PR this branch does not contain. Listing every tag made --check
    # demand a regeneration the branch must not commit.
    with tempfile.TemporaryDirectory() as raw:
        side = Path(raw) / "side"
        bump_repo(side)
        commit(side, "Do a thing")
        run_bump(side)
        env = {**os.environ, **GIT_ENV}
        home = subprocess.run(
            ["git", "branch", "--show-current"], cwd=side, check=True,
            capture_output=True, text=True, env=env).stdout.strip()
        subprocess.run(["git", "switch", "-q", "-c", "other"], cwd=side,
                       check=True, capture_output=True, env=env)
        commit(side, "Land elsewhere")
        run_bump(side)
        subprocess.run(["git", "switch", "-q", home], cwd=side, check=True,
                       capture_output=True, env=env)
        check("the side branch's tag exists",
              len(tags_in(side)) == 2, str(tags_in(side)))
        result = subprocess.run(
            ["python3", str(side / "scripts" / "release-notes.py"), "--check"],
            cwd=side, capture_output=True, text=True)
        check("a tag on another branch does not stale --check",
              result.returncode == 0, result.stderr.strip())
        check("...and is not listed",
              "(1 release)" in result.stdout, result.stdout.strip())


def test_release_workflow() -> None:
    """The workflow delegates rather than reimplementing the bump."""
    print("\nRelease workflow")
    workflow = ROOT / ".forgejo" / "workflows" / "release.yml"
    check("the workflow exists", workflow.exists())
    if not workflow.exists():
        return
    text = workflow.read_text()
    check("it runs the script rather than its own logic",
          "version-bump.sh" in text and "git tag -a" not in text)
    check("it fetches the tags the bump reads",
          "fetch -q --tags" in text and "--depth" not in text)
    # The job's own token gets a 500 from Forgejo on a protected branch, which is
    # how the first release after the move failed (ADR-033).
    push = text[text.index("- name: Push the tag"):]
    check("it pushes as the release bot, not with the job's token",
          "token $VBX_RELEASE_TOKEN" in push and "token $FORGEJO_TOKEN" not in push)
    # GitHub is a push mirror (ADR-033): a workflow left there would tag its main
    # the day somebody turns Actions back on, and the mirror would fight it.
    check("no workflow is left for the GitHub mirror to run",
          not list((ROOT / ".github" / "workflows").glob("*.y*ml")))
    check("two bumps cannot race", "concurrency:" in text)
    check("it can read the semver label", "pull-requests: read" in text)
    # Nothing is signed on a runner that holds no identity.
    steps = "\n".join(
        line for line in text.splitlines() if not line.lstrip().startswith("#"))
    check("it does not build or publish",
          "release.sh" not in steps and "notarytool" not in steps)


def test_stale_prefix_is_named() -> None:
    """A config from before the bvx -> vbx rename must say so, not read as unset.

    Every BVX_ key is simply unrecognised, so the scripts reported "no
    distribution channel is configured" — which reads as "you have not set this
    up yet" while a complete, correct config sat in the file. The real one in
    this checkout had been dead that way since the rename in #13.
    """
    print("\nStale config prefix")
    with tempfile.NamedTemporaryFile("w", suffix=".env", delete=False) as handle:
        handle.write("BVX_DEVELOPER_ID_APP=\"Developer ID Application: Nobody (X)\"\n")
        handle.write("BVX_NOTARY_PROFILE=old-profile\n")
        stale = handle.name
    try:
        result = subprocess.run(
            [str(PACKAGE), "--check"], capture_output=True, text=True,
            env={**os.environ, "VBX_SIGNING_CONFIG": stale})
        check("a BVX_ config is rejected", result.returncode != 0)
        check("...by name, not as 'unconfigured'",
              "BVX_" in result.stderr and "VBX_" in result.stderr,
              result.stderr.strip()[:200])
        check("...with the one-line fix", "sed" in result.stderr)
    finally:
        os.unlink(stale)

    # And the reverse: a VBX_ config must not trip the check.
    with tempfile.NamedTemporaryFile("w", suffix=".env", delete=False) as handle:
        handle.write(f'VBX_DEVELOPER_ID_APP="{FAKE["VBX_DEVELOPER_ID_APP"]}"\n')
        handle.write("VBX_NOTARY_PROFILE=test-notary-profile\n")
        current = handle.name
    try:
        result = subprocess.run(
            [str(PACKAGE), "--check"], capture_output=True, text=True,
            env={**os.environ, "VBX_SIGNING_CONFIG": current})
        check("a VBX_ config is not flagged", "pre-rename" not in result.stderr)
    finally:
        os.unlink(current)


def test_cask_lint() -> None:
    """brew style is the mechanical check that can run without a release."""
    print("\nCask lint")
    release = RELEASE.read_text()
    check("release.sh has a --lint-cask mode", "--lint-cask) LINT_CASK=1" in release)
    check("the template is rendered before linting, not linted raw",
          "render_cask" in release)
    check("the rendered release cask is linted too",
          release.count("brew style") >= 2)
    # brew audit takes a cask *name*, which only resolves for an installed tap,
    # so it is named rather than run. Without `--new`: that is the submission
    # audit for homebrew/homebrew-cask and it fails a personal tap on rules a
    # new project cannot act on.
    check("audit is named rather than run", "brew audit --cask michel" in release)

    if not shutil.which("brew"):
        print("  skip  brew is not on the PATH")
        return
    result = subprocess.run([str(RELEASE), "--lint-cask"],
                            capture_output=True, text=True, cwd=ROOT)
    # The verdict is read without colour: on CI, Homebrew colours "no offenses"
    # even into a pipe, and the escape codes split the phrase (vbx-cbhs).
    stdout = re.sub(r"\x1b\[[0-9;]*m", "", result.stdout)
    # The detail is brew style's own output, not the tail of the run: the tail is
    # release.sh's closing advice, which said nothing about why CI's lint failed.
    said = stdout.split("==> brew style", 1)[-1].split("\nLinted ", 1)[0]
    check("the cask passes brew style",
          result.returncode == 0 and "no offenses detected" in stdout,
          f"exit {result.returncode}: {said.strip()[-600:]} {result.stderr.strip()[-600:]}")


def test_built_bundle_carries_the_tag() -> None:
    """The plist a built app actually carries must match scripts/version.sh.

    This is the hop the Swift tests cannot reach: they run in a process whose
    `Bundle.main` is SwiftPM's helper binary, with no version keys at all. So
    the formatting is asserted over there and the stamping is asserted here,
    against a real bundle.

    Skipped rather than passed when no bundle has been built — a check that
    silently passes on a missing artefact is worse than one that says it did
    not run, which is the same reason parity-check.py reports skips.
    """
    print("\nBuilt bundle version")
    plist = ROOT / ".build" / "vbx.app" / "Contents" / "Info.plist"
    if not plist.exists():
        print("  skip  no .build/vbx.app — run ./scripts/build-app.sh")
        return

    def key(name: str) -> str:
        return subprocess.run(
            ["/usr/libexec/PlistBuddy", "-c", f"Print :{name}", str(plist)],
            capture_output=True, text=True).stdout.strip()

    expected = subprocess.run([str(VERSION)], capture_output=True, text=True,
                              cwd=ROOT).stdout.strip()
    expected_build = subprocess.run([str(VERSION), "--build"], capture_output=True,
                                    text=True, cwd=ROOT).stdout.strip()

    check("the bundle's marketing version is the tag",
          key("CFBundleShortVersionString") == expected,
          f"plist {key('CFBundleShortVersionString')!r} != version.sh {expected!r}")
    check("the bundle's build number is the commit count",
          key("CFBundleVersion") == expected_build,
          f"plist {key('CFBundleVersion')!r} != version.sh {expected_build!r}")
    # The literal that used to be here shipped as 0.1.0 in every build ever made.
    check("it is not the old hardcoded version",
          key("CFBundleShortVersionString") != "0.1.0"
          or expected == "0.1.0")


def test_notarization_accepts_an_api_key() -> None:
    """One credential should cover the certificate and the notarization.

    `notarytool store-credentials` writes a keychain profile from an Apple ID
    and an app-specific password. That works on one machine and nowhere else —
    a keychain profile cannot go to CI, and the app-specific password is a
    second thing to create and rotate. An App Store Connect API key is the same
    credential that creates the Developer ID certificate, and it travels.
    """
    print("\nNotarization credentials")
    text = PACKAGE.read_text()
    for name in ("VBX_NOTARY_KEY", "VBX_NOTARY_KEY_ID", "VBX_NOTARY_ISSUER"):
        check(f"{name} is read", name in text)

    # The identifiers are account data and end up beside build logs in issues.
    for name in ("NOTARY_KEY", "NOTARY_KEY_ID", "NOTARY_ISSUER"):
        check(f"{name} is masked in output", f'_mask "${name}"' in text)

    # Resolved in one place, so --check and the real submission cannot disagree
    # about which credential is in play.
    check("the credential is resolved once", "notary_auth()" in text)

    env = {**os.environ}
    for key in ("VBX_NOTARY_PROFILE", "VBX_NOTARY_KEY", "VBX_NOTARY_KEY_ID",
                "VBX_NOTARY_ISSUER", "VBX_DEVELOPER_ID_APP"):
        env.pop(key, None)
    env["VBX_SIGNING_CONFIG"] = "/nowhere/none.env"

    result = subprocess.run([str(PACKAGE), "--check"], capture_output=True, text=True, env=env)
    check("no credentials is reported as such",
          "no credentials" in result.stdout, result.stdout.strip()[-200:])

    # A .p8 that is not there fails inside notarytool minutes into a release,
    # after the build and the signing — so it is named before anything is built.
    missing = {**env, "VBX_NOTARY_KEY": "/nowhere/key.p8",
               "VBX_NOTARY_KEY_ID": "ABC123", "VBX_NOTARY_ISSUER": "iss"}
    result = subprocess.run([str(PACKAGE), "--check"], capture_output=True, text=True, env=missing)
    check("a missing key file is named before building",
          "API key file not found" in result.stdout, result.stdout.strip()[-200:])

    with tempfile.NamedTemporaryFile(suffix=".p8", delete=False) as handle:
        handle.write(b"not a key")
        fake_key = handle.name
    try:
        both = {**env, "VBX_NOTARY_KEY": fake_key, "VBX_NOTARY_KEY_ID": "ABC123",
                "VBX_NOTARY_ISSUER": "iss", "VBX_NOTARY_PROFILE": "some-profile"}
        result = subprocess.run(
            [str(PACKAGE), "--check"], capture_output=True, text=True, env=both)
        # The key wins when both are set: it is the form that behaves the same
        # everywhere, so a machine that has both should use the portable one.
        check("the API key is preferred over a keychain profile",
              "App Store Connect API key" in result.stdout,
              result.stdout.strip()[-200:])
    finally:
        os.unlink(fake_key)


def test_signing_setup_script() -> None:
    """Getting the certificate should be one command, not a wiki page."""
    print("\nSigning setup")
    check("signing-setup.sh exists", SIGNING_SETUP.exists())
    if not SIGNING_SETUP.exists():
        return
    check("it is executable", os.access(SIGNING_SETUP, os.X_OK))
    syntax = subprocess.run(["bash", "-n", str(SIGNING_SETUP)], capture_output=True, text=True)
    check("it parses", syntax.returncode == 0, syntax.stderr.strip())

    result = subprocess.run([str(SIGNING_SETUP), "--nonsense"], capture_output=True, text=True)
    check("an unknown flag is rejected", result.returncode == 2)

    result = subprocess.run([str(SIGNING_SETUP), "--check"], capture_output=True, text=True)
    check("--check succeeds", result.returncode == 0, result.stderr.strip())
    check("--check says whether the certificate exists",
          "Developer ID Application certificate" in result.stdout)
    # Apple restricts Developer ID creation to the Account Holder, and the
    # failure when an Admin key tries does not say so.
    check("--check names the Account Holder requirement",
          "Account Holder" in result.stdout or "certificate exists" in result.stdout)

    # A dry run must work with no credentials at all: reading the plan before
    # obtaining a key is when it is most useful. Run against a scratch HOME so
    # the answer does not depend on whether *this* machine already has the
    # certificate — an earlier version of this asserted the plan unconditionally
    # and started failing the moment one was installed.
    scratch = pathlib.Path(tempfile.mkdtemp())
    try:
        env = {**os.environ, "VBX_SIGNING_DIR": str(scratch / "sign")}
        result = subprocess.run([str(SIGNING_SETUP), "--dry-run"],
                                capture_output=True, text=True, env=env)
        check("--dry-run works without credentials",
              result.returncode == 0, (result.stdout + result.stderr).strip()[-200:])
        # Either it prints the plan, or it says there is nothing to do because
        # the certificate is already here. Both are "changed nothing".
        check("--dry-run changes nothing",
              "Would run:" in result.stdout or "already in the keychain" in result.stdout,
              result.stdout.strip()[:200])
        check("--dry-run really wrote nothing", not (scratch / "sign").exists())
    finally:
        shutil.rmtree(scratch, ignore_errors=True)

    text = SIGNING_SETUP.read_text()
    # This repository is public; ADR-009 is that no signing material is in it.
    check("the key is written outside the repository", "$HOME/.vbx-signing" in text)
    check("nothing is written into the checkout",
          "$ROOT/signing" not in text and "$ROOT/scripts/developer-id" not in text)
    check("the certificate type is the Developer ID one",
          "DEVELOPER_ID_APPLICATION" in text)


def test_signing_setup_portal_route() -> None:
    """The API route cannot work for most accounts, so the portal route must.

    Apple restricts Developer ID creation to the Account Holder, and a *Team*
    API key cannot hold that role — no configuration fixes it. Measured, not
    assumed: `asc certificates create` returned "This operation can only be
    performed by the Account Holder."
    """
    print("\nSigning setup: portal route")
    if not SIGNING_SETUP.exists():
        print("  skip  signing-setup.sh is absent")
        return

    scratch = pathlib.Path(tempfile.mkdtemp())
    try:
        env = {**os.environ, "VBX_SIGNING_DIR": str(scratch / "fresh")}
        result = subprocess.run([str(SIGNING_SETUP), "--csr"],
                                capture_output=True, text=True, env=env)
        check("--csr succeeds with no credentials", result.returncode == 0,
              (result.stdout + result.stderr).strip()[-200:])

        key = scratch / "fresh" / "developer-id.key"
        csr = scratch / "fresh" / "developer-id.csr"
        check("it writes a key and a request", key.exists() and csr.exists())
        # Without this the certificate that comes back cannot sign, and the
        # failure appears much later.
        check("the key is private to the user",
              oct(key.stat().st_mode)[-3:] == "600", oct(key.stat().st_mode))

        valid = subprocess.run(["openssl", "req", "-in", str(csr), "-noout", "-subject"],
                               capture_output=True, text=True)
        check("the request is a real CSR", valid.returncode == 0, valid.stderr.strip())

        # Re-running must not mint a second key: a new key would not match a
        # certificate issued for the first request, and the mismatch only shows
        # up at import.
        before = key.read_bytes()
        subprocess.run([str(SIGNING_SETUP), "--csr"],
                       capture_output=True, text=True, env=env)
        check("re-running reuses the same key", key.read_bytes() == before)

        # A certificate with no matching key is not an identity. AppKit will
        # import it happily and codesign cannot use it.
        empty = {**os.environ, "VBX_SIGNING_DIR": str(scratch / "empty")}
        result = subprocess.run([str(SIGNING_SETUP), "--import", str(csr)],
                                capture_output=True, text=True, env=empty)
        check("--import refuses without the private key", result.returncode == 1)
        check("...and says why", "private key" in result.stderr, result.stderr.strip()[:160])

        result = subprocess.run([str(SIGNING_SETUP), "--import", "/nowhere/missing.cer"],
                                capture_output=True, text=True, env=env)
        check("--import refuses a certificate that is not there", result.returncode == 1)
    finally:
        shutil.rmtree(scratch, ignore_errors=True)

    # The request has to be *reachable*. It is uploaded through a web form, and
    # macOS open dialogs do not show dot-directories — so a CSR that only exists
    # in ~/.vbx-signing is effectively unreachable without knowing about ⌘⇧G.
    home = pathlib.Path(tempfile.mkdtemp())
    try:
        (home / "Desktop").mkdir()
        env = {**os.environ, "HOME": str(home),
               "VBX_SIGNING_DIR": str(home / ".vbx-signing")}
        result = subprocess.run([str(SIGNING_SETUP), "--csr"],
                                capture_output=True, text=True, env=env)
        visible = home / "Desktop" / "vbx-developer-id.csr"
        canonical = home / ".vbx-signing" / "developer-id.csr"
        check("--csr puts the request where a picker can see it", visible.exists())
        check("...and points at it", str(visible) in result.stdout,
              result.stdout.strip()[:200])
        # A copy, not a move: the canonical pair stays together so --import has
        # one place to look, and deleting the visible copy breaks nothing.
        check("the canonical request is still there", canonical.exists())
        check("the copy is identical",
              visible.exists() and canonical.exists()
              and visible.read_bytes() == canonical.read_bytes())
        # The private key must not follow it out.
        check("the key is not copied anywhere visible",
              not (home / "Desktop" / "developer-id.key").exists()
              and (home / ".vbx-signing" / "developer-id.key").exists())
    finally:
        shutil.rmtree(home, ignore_errors=True)

    # No Desktop — a CI runner, a container. It must still work, and say how to
    # reach the file rather than inventing a location.
    bare = pathlib.Path(tempfile.mkdtemp())
    try:
        env = {**os.environ, "HOME": str(bare),
               "VBX_SIGNING_DIR": str(bare / ".vbx-signing")}
        result = subprocess.run([str(SIGNING_SETUP), "--csr"],
                                capture_output=True, text=True, env=env)
        check("--csr works with no Desktop", result.returncode == 0,
              (result.stdout + result.stderr).strip()[-200:])
        check("...and explains how to reach a hidden path",
              "Cmd-Shift-G" in result.stdout, result.stdout.strip()[:200])
        check("...without creating a Desktop", not (bare / "Desktop").exists())
    finally:
        shutil.rmtree(bare, ignore_errors=True)

    # The guidance has to name the route that works — and which route that is
    # depends on whether the certificate exists yet. Asserting only the
    # not-yet-created branch made this test fail the moment the certificate
    # appeared, which is a test that expires rather than one that holds.
    guidance = subprocess.run([str(SIGNING_SETUP), "--check"],
                              capture_output=True, text=True).stdout
    if "MISSING" in guidance:
        check("--check points at the portal route",
              "--csr" in guidance and "--import" in guidance, guidance.strip()[-200:])
        check("--check names the Account Holder refusal", "Account Holder" in guidance)
    else:
        check("--check says how to configure the certificate it found",
              "VBX_DEVELOPER_ID_APP" in guidance, guidance.strip()[-200:])
        check("--check does not still ask for a request",
              "--csr" not in guidance, guidance.strip()[-200:])

    # Both branches exist and are reachable, whichever this machine is in.
    check("the guidance covers the missing case",
          "--csr" in SIGNING_SETUP.read_text())
    check("the guidance covers the present case",
          "VBX_DEVELOPER_ID_APP" in SIGNING_SETUP.read_text())


def test_check_does_not_fail_closed_on_its_own_bugs() -> None:
    """Two false negatives, both of which sent someone to fix nothing.

    A check that reports a working setup as broken is worse than no check: it
    costs the time of investigating something that was never wrong. Both of
    these did exactly that, and both were found by disbelieving the check and
    running the underlying command by hand.
    """
    print("\nCheck accuracy")
    text = PACKAGE.read_text()

    # 1. `notarytool history` has no --limit. Passing one made the command fail
    #    for a reason unrelated to the credential, and a perfectly good API key
    #    was reported "configured but not usable".
    # Comments stripped first: the line explaining why --limit is absent
    # naturally mentions both, and a naive search reads the explanation as the
    # thing it warns against. Third time this trap has been hit in this file.
    history_lines = [
        line for line in text.splitlines()
        if "notarytool history" in line and not line.lstrip().startswith("#")
    ]
    check("notarytool history is called", bool(history_lines))
    check("...without a flag it does not have",
          all("--limit" not in line for line in history_lines), str(history_lines))

    # 2. `check-ignore` was run from $ROOT against a path that can be outside
    #    it. On a path in another checkout it answers "not ignored", turning
    #    "your config lives in the primary worktree" into "your secrets are
    #    about to be committed".
    check("check-ignore is asked of the tree that owns the file",
          'check-ignore -q "$CONFIG_FILE"' in text
          and 'git -C "$(dirname "$CONFIG_FILE")"' in text)


def test_config_is_found_from_a_worktree() -> None:
    """The config is gitignored, so it exists in exactly one checkout.

    This repository is worked in through linked worktrees, where
    `scripts/signing.env` does not exist. `--check` reported every setting as
    unset there, which reads as "you have not configured signing" rather than
    "the configuration is in the other tree".
    """
    print("\nConfig discovery")
    text = PACKAGE.read_text()
    check("the primary worktree is consulted", "--git-common-dir" in text)
    check("the fallback is visible in the output",
          "the primary checkout, not this worktree" in text)

    # An explicit override still wins over both.
    env = {**os.environ, "VBX_SIGNING_CONFIG": "/nowhere/none.env"}
    for key in ("VBX_DEVELOPER_ID_APP", "VBX_NOTARY_KEY", "VBX_NOTARY_KEY_ID",
                "VBX_NOTARY_ISSUER", "VBX_NOTARY_PROFILE", "VBX_TEAM_ID"):
        env.pop(key, None)
    result = subprocess.run([str(PACKAGE), "--check"], capture_output=True, text=True, env=env)
    check("VBX_SIGNING_CONFIG still overrides the search",
          "absent" in result.stdout, result.stdout.strip()[:200])


def main() -> int:
    print("Packaging and signing tests")
    check("package-app.sh is executable", os.access(PACKAGE, os.X_OK))
    syntax = subprocess.run(["bash", "-n", str(PACKAGE)], capture_output=True, text=True)
    check("package-app.sh parses", syntax.returncode == 0, syntax.stderr.strip())

    test_dry_runs_do_not_leak()
    test_redaction_covers_unrelated_identities()
    test_missing_config_is_a_clear_error()
    test_config_file_is_read_and_env_wins()
    test_app_store_entitlements_are_generated_not_committed()
    test_signing_env_is_ignored()
    test_no_tracked_file_carries_credentials()
    test_signing_config_resolves_from_a_linked_worktree()
    test_the_leak_scan_still_detects()
    test_example_holds_only_placeholders()
    test_short_values_are_not_masked()
    test_ad_hoc_cannot_be_notarized()
    test_real_app_store_run()
    test_check_reports_per_channel()
    test_a_certificate_of_the_wrong_kind_is_refused()
    test_help_and_bad_flags()
    test_build_app_forwards()
    test_universal_is_implied_and_verified()
    test_go_linker_gets_the_deployment_target()
    test_engine_archive_name_cannot_collide()
    test_version_comes_from_the_tag()
    test_cask_and_release_script()
    test_version_bump()
    test_beads_only_does_not_release()
    test_notices_check_catches_version_drift()
    test_docs_html_check()
    test_beads_source_repo_check()
    test_br_worktree_writes_land_in_the_main_checkout()
    test_br_failure_envelopes_vbx_recognises()
    test_beads_fix_from_a_worktree()
    test_beads_side_files_are_ignored()
    test_bump_regenerates_the_html()
    test_no_v_prefix()
    test_release_notes()
    test_release_workflow()
    test_stale_prefix_is_named()
    test_cask_lint()
    test_built_bundle_carries_the_tag()
    test_notarization_accepts_an_api_key()
    test_signing_setup_script()
    test_release_publishes_to_the_public_mirror()
    test_release_instructions_are_runnable()
    test_a_failed_release_takes_its_tag_back()
    test_signing_setup_portal_route()
    test_check_does_not_fail_closed_on_its_own_bugs()
    test_config_is_found_from_a_worktree()
    test_unchanged_engine_is_not_rebuilt()

    print()
    if failures:
        print(f"{len(failures)} failed, {passed} passed")
        for f in failures:
            print(f"  - {f}")
        return 1
    print(f"{passed} passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
