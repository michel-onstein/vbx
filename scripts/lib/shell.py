# Copyright (c) 2026 Q-Jam B.V. All rights reserved.
# First written in m1, much of it after md1; an `m1-…` or `md1-…` id below is a bead in that repository's tracker.
"""What the landing and beads tools share (md1-wg5jw, m1-6q2): one way to run
a command, one way to run git, one usage error, one fast-forward of the main
checkout.

    from shell import CommandFailed, Parser, fast_forward_main, git, run
    result = run(["br", "show", ...])                           # raises on non-zero
    result = git(["ls-remote", ...], check=False)                 # returns it either way
    git(["commit", "-F", "-"], cwd=tree, input=message)

`run` captures the output as text and gives the command `timeout` seconds —
**one call's** bound, never a whole wait: `pr_wait`'s CI loop and `land`'s
`pr-wait.sh` run for most of an hour and are not run through here with a
bound. `timeout=None` means none. `git` is `run` of git, unbounded unless the
caller says otherwise: the beads scripts promise that exit 1 means nothing was
pushed, and a push stopped at a bound may have reached the remote all the same.

It raises one exception, `CommandFailed`, for the three ways a command fails:
it could not start, it outlived its timeout (`code` is None for both, and
`detail` says which), or it exited non-zero with `check` (`code` is its status).
`detail` is the first line of its stderr, else of its stdout, `output` the
whole of that, stripped, and `message` the sentence a script prints for it.
Without `check` it returns a `CommandResult`, whose `complaint` is that same
stripped stderr-else-stdout, for the caller that words the failure itself.
Each module maps `CommandFailed` to its own error where its callers depend on
the type.

`throwaway_worktree` is the detached worktree on a remote's branch that the
beads scripts and the release commit and push from, under the main checkout's
`.claude/worktrees/`, removed and pruned however the block ends.

`trailers_from` reads the `--trailer` lines and an environment variable's
lines into one list, the way every script that commits to main takes them.

`Parser` is argparse with the usage error every script here exits with: 64,
not argparse's 2, after `<tag>: <message>`.

`fast_forward_main` brings the main checkout up to the remote's branch after a
merge or a push, when it is on that branch and can fast-forward — never a
reset or a checkout, because that tree is shared — and returns the line to
print. It never raises: by then the change has landed.
"""

import argparse
import contextlib
import os
import shutil
import subprocess
import sys
import time

DEFAULT_TIMEOUT = 90
USAGE = 64


class CommandFailed(Exception):
    def __init__(self, argv, code, detail, output=""):
        super().__init__(detail)
        self.argv = list(argv)
        self.code = code
        self.detail = detail
        self.output = output

    @property
    def ran(self):
        """Whether the command ran to an exit status, rather than failing to
        start or being stopped at its timeout."""
        return self.code is not None

    @property
    def message(self):
        command = " ".join(self.argv)
        if not self.ran:
            return f"{command} could not run: {self.detail}"
        return f"{command} failed: {self.output}"


class CommandResult(subprocess.CompletedProcess):
    @property
    def complaint(self):
        """Its stderr, else its stdout, stripped: what a failed command said."""
        return (self.stderr or self.stdout or "").strip()


def first_line(text):
    lines = text.strip().splitlines()
    return lines[0] if lines else ""


def run(argv, cwd=None, timeout=DEFAULT_TIMEOUT, check=True, input=None):
    try:
        ran = subprocess.run(argv, cwd=cwd, capture_output=True, text=True,
                             timeout=timeout, input=input)
    except (OSError, subprocess.TimeoutExpired) as error:
        raise CommandFailed(argv, None, str(error))
    result = CommandResult(ran.args, ran.returncode, ran.stdout, ran.stderr)
    if check and result.returncode != 0:
        raise CommandFailed(argv, result.returncode, first_line(result.complaint), result.complaint)
    return result


def git(args, cwd=None, timeout=None, check=True, input=None):
    return run(["git"] + list(args), cwd=cwd, timeout=timeout, check=check, input=input)


def trailers_from(arguments, variable):
    """The `--trailer` lines, then each line of `$variable` not among them."""
    lines = list(arguments or [])
    for line in os.environ.get(variable, "").splitlines():
        if line.strip() and line.strip() not in lines:
            lines.append(line.strip())
    return lines


class Parser(argparse.ArgumentParser):
    """Usage errors print `<tag>: <message>` and exit 64, not argparse's 2."""

    def __init__(self, *args, tag, **kwargs):
        super().__init__(*args, **kwargs)
        self.tag = tag

    def error(self, message):
        self.print_usage(sys.stderr)
        print(f"{self.tag}: {message}", file=sys.stderr)
        sys.exit(USAGE)


def main_checkout(cwd=None, timeout=None):
    """The main checkout, from any worktree of it."""
    common = git(["rev-parse", "--path-format=absolute", "--git-common-dir"],
                 cwd=cwd, timeout=timeout).stdout.strip()
    return os.path.dirname(common) if os.path.basename(common) == ".git" else common


@contextlib.contextmanager
def throwaway_worktree(name, ref, cwd=None, add=None):
    """A detached worktree on `ref`, yielded as its path, at
    `<main checkout>/.claude/worktrees/<name>-<pid>-<time>`; removed by force,
    deleted if anything is left, and pruned however the block ends.

    `add` runs the `git worktree add` arguments it is given and raises if they
    fail, so a caller keeps its own error for a worktree it could not make;
    by default it is `git`, raising `CommandFailed`. Nothing is cleaned up
    then, because nothing was made. The git commands run in `cwd`, the current
    directory by default."""
    worktree = os.path.join(main_checkout(cwd), ".claude", "worktrees",
                            f"{name}-{os.getpid()}-{int(time.time())}")
    os.makedirs(os.path.dirname(worktree), exist_ok=True)
    add_args = ["worktree", "add", "--quiet", "--detach", worktree, ref]
    if add is None:
        git(add_args, cwd=cwd)
    else:
        add(add_args)
    try:
        yield worktree
    finally:
        git(["worktree", "remove", "--force", worktree], cwd=cwd, check=False)
        if os.path.isdir(worktree):
            shutil.rmtree(worktree, ignore_errors=True)
        git(["worktree", "prune"], cwd=cwd, check=False)


def fast_forward_main(remote, branch, cwd=None, timeout=None):
    """Fast-forward the main checkout to `remote/branch` if it is on `branch`
    and can; the line saying what happened, or why not."""
    ref = f"{remote}/{branch}"
    try:
        root = main_checkout(cwd, timeout)
        git(["fetch", "--quiet", remote, branch], cwd=root, timeout=timeout)
        on = git(["symbolic-ref", "--quiet", "--short", "HEAD"], cwd=root, timeout=timeout,
                 check=False).stdout.strip()
        if on != branch:
            return f"did not pull: the main checkout {root} is not on {branch}"
        moved = git(["merge", "--ff-only", "--quiet", ref], cwd=root, timeout=timeout, check=False)
        if moved.returncode != 0:
            return (f"did not pull: {root} cannot fast-forward to {ref}: "
                    f"{moved.complaint}")
        head = git(["rev-parse", "--short=12", "HEAD"], cwd=root, timeout=timeout).stdout.strip()
        return f"pulled {root} to {head}"
    except CommandFailed as failure:
        return f"did not pull: {failure.message}"
