#!/usr/bin/env python3
"""Report architecture checkpoint metrics for a Git commit.

Use the report produced by ARCHGUARD_REPORT on the selected commit. The Git
tree and its reachable history supply the source counts, independent of local
edits. The 90-day window ends at that commit's committer timestamp.
"""

import argparse
from collections import Counter
from datetime import datetime, timedelta, timezone
from io import BytesIO
import os
from pathlib import Path
import re
from statistics import median
import subprocess

from code_health import git, markdown_table


SERVER = ("server/", "cmd/", "internal/", "plugins/", "kernel/")
SCOPES = {
    "server + web": SERVER + ("web/",),
    "server": SERVER,
    "web": ("web/",),
}
ARCHGUARD_HEADERS = ("Archguard check", "Allowlist entries")
BASE_ARCHGUARD_CHECKS = {"layers", "cycles", "tables", "package lines"}


def commit_changes(repo, ref, start, end):
    log = git(
        repo, "log", "--no-merges", "--root", "--no-show-signature", "--find-renames", "--name-status", "-z",
        "--format=commit:%H", f"--since-as-filter={start.isoformat()}", f"--until={end.isoformat()}", ref,
    )
    entries = iter(log.removesuffix(b"\0").split(b"\0")) if log else iter(())
    current = None
    for entry in entries:
        if entry.startswith(b"commit:"):
            if current is not None:
                yield current
            current = []
            continue

        status = entry.lstrip(b"\n")[:1]
        path = os.fsdecode(next(entries))
        if status == b"R":
            # A rename is one file change and can affect two packages.
            paths = (path, os.fsdecode(next(entries)))
        elif status == b"C":
            # A copied file changes only its destination.
            paths = (os.fsdecode(next(entries)),)
        else:
            paths = (path,)
        current.append(paths)
    if current is not None:
        yield current


def package_directory(path):
    directory, _, filename = path.rpartition("/")
    if path.startswith("web/"):
        return directory
    if filename.endswith(".go") and not filename.startswith((".", "_")) and not any(
        segment in {"testdata", "vendor"} or segment.startswith((".", "_"))
        for segment in directory.split("/")
    ):
        return directory
    return None


def change_spread(commits):
    samples = {scope: [] for scope in SCOPES}
    for commit in commits:
        for scope, prefixes in SCOPES.items():
            touched = [paths for paths in commit if any(path.startswith(prefixes) for path in paths)]
            packages = {
                package
                for paths in touched
                for path in paths
                if path.startswith(prefixes) and (package := package_directory(path)) is not None
            }
            if touched:
                samples[scope].append((len(packages), len(touched)))
    for scope, counts in samples.items():
        if counts:
            packages, files = zip(*counts)
            yield scope, len(counts), f"{median(packages):g}", f"{median(files):g}"
        else:
            yield scope, 0, "n/a", "n/a"


def package_sizes(repo, ref):
    sources = []
    tree = git(repo, "ls-tree", "-r", "-z", ref, "--", *SERVER)
    for entry in tree.removesuffix(b"\0").split(b"\0") if tree else ():
        metadata, name = entry.split(b"\t", 1)
        mode, _, oid = metadata.split()
        path = os.fsdecode(name)
        if mode not in (b"100644", b"100755") or path.endswith("_test.go"):
            continue
        directory = package_directory(path)
        if directory is not None:
            sources.append((directory, oid))

    lines = Counter()
    if not sources:
        return lines
    blobs = BytesIO(subprocess.check_output(
        ["git", "-C", repo, "cat-file", "--batch"],
        input=b"".join(oid + b"\n" for _, oid in sources),
    ))
    for directory, oid in sources:
        header = blobs.readline().split()
        if len(header) != 3 or header[:2] != [oid, b"blob"]:
            raise ValueError(f"unexpected Git blob response for {oid.decode()}")
        size = int(header[2])
        source = blobs.read(size)
        if len(source) != size or blobs.read(1) != b"\n":
            raise ValueError(f"incomplete Git blob response for {oid.decode()}")
        lines[directory] += source.count(b"\n") + int(bool(source) and not source.endswith(b"\n"))
    return lines


def table_cells(line):
    line = line.strip()
    if not line.startswith("|") or not line.endswith("|"):
        return ()
    return tuple(cell.strip() for cell in line[1:-1].split("|"))


def archguard_counts(report):
    lines = report.read_text(encoding="utf-8").splitlines()
    headers = [i for i, line in enumerate(lines) if table_cells(line) == ARCHGUARD_HEADERS]
    if not headers:
        raise ValueError(f"{report}: missing Archguard allowlist table")
    start = headers[-1]
    separator = table_cells(lines[start + 1]) if start + 1 < len(lines) else ()
    if len(separator) != 2 or not all(re.fullmatch(r":?-{3,}:?", cell) for cell in separator):
        raise ValueError(f"{report}:{start + 2}: invalid Archguard table separator")

    counts = {}
    for index, line in enumerate(lines[start + 2:], start + 3):
        if not line.lstrip().startswith("|"):
            break
        cells = table_cells(line)
        if len(cells) != 2 or not cells[0] or not re.fullmatch(r"[0-9]+", cells[1]):
            raise ValueError(f"{report}:{index}: invalid Archguard count row")
        check, count = cells
        if check in counts:
            raise ValueError(f"{report}:{index}: duplicate Archguard check {check!r}")
        counts[check] = int(count)

    missing = BASE_ARCHGUARD_CHECKS - counts.keys()
    if missing:
        raise ValueError(f"{report}: missing Archguard checks {', '.join(sorted(missing))}")
    return counts


def report(repo, ref, counts):
    sha = git(repo, "rev-parse", "--verify", "--end-of-options", f"{ref}^{{commit}}").decode().strip()
    end = datetime.fromisoformat(git(repo, "show", "-s", "--format=%cI", sha).decode().strip().replace("Z", "+00:00")).astimezone(timezone.utc)
    start = end - timedelta(days=90)
    commits = list(commit_changes(repo, sha, start, end))
    sizes = package_sizes(repo, sha)
    largest = sorted(sizes.items(), key=lambda item: (-item[1], item[0]))[:5]
    return "\n\n".join((
        "# Architecture metrics",
        f"Commit `{sha}`. The 90-day UTC window runs from {start.isoformat()} through {end.isoformat()} "
        f"and contains {len(commits)} non-merge commits.",
        "## Change spread",
        "Each row samples commits with changes in its scope. A rename counts as one file in a scope, "
        "and both sides can contribute package directories. Deleted files count in their former directories. "
        "Server packages are directories of changed Go files, including tests. Web packages are the "
        "immediate directories of changed web files. The server package count excludes testdata, "
        "vendor and hidden or underscore-prefixed paths.",
        markdown_table(("Scope", "Sampled commits", "Median packages", "Median files"), change_spread(commits)),
        "## Server source lines",
        f"`internal/services` has **{sizes['internal/services']}** non-test Go lines.",
        "The five largest package directories are measured from tracked non-test Go files. "
        "Line counts include comments and blank lines across all build tags.",
        markdown_table(("Package directory", "Non-test Go lines"), largest),
        "## Archguard allowlist",
        markdown_table(ARCHGUARD_HEADERS, counts.items()),
    ))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[2], help="Repository to measure")
    parser.add_argument("--ref", default="HEAD", help="Git commit to measure (default HEAD)")
    parser.add_argument("--archguard-report", type=Path, default=os.environ.get("ARCHGUARD_REPORT"),
                        help="Markdown report for this commit (defaults to ARCHGUARD_REPORT)")
    args = parser.parse_args()
    if args.archguard_report is None:
        parser.error("provide --archguard-report or set ARCHGUARD_REPORT")
    try:
        print(report(args.repo, args.ref, archguard_counts(args.archguard_report)))
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        parser.exit(1, f"arch_metrics: {exc}\n")


if __name__ == "__main__":
    main()
