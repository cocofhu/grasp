#!/usr/bin/env python3
"""Report weekly repository trends and duplication, without judging thresholds."""

import argparse
from collections import Counter
from datetime import date, datetime, time, timedelta, timezone
from html import escape
from itertools import combinations
import json
import os
from pathlib import Path, PurePosixPath
import subprocess

from pr_policy import combine_manifests, local_modules, package_owner


MANIFEST = "modules.json"
ARCHITECTURE = "architecture.json"
MODULES = "modules"
ALLOWLIST = "internal/archguard/allowlist.json"
ALLOWLIST_COLUMNS = (
    "Layers", "Cycles", "Tables", "Transactions", "Package caps", "API caps", "API imports", "Connections", "Other",
)


def git(repo, *args):
    return subprocess.check_output(["git", "-C", repo, *args])


def changed_files(repo, window):
    log = git(repo, "log", "--no-merges", *window, "--format=%x00", "--name-only", "-z", "HEAD")
    # A commit begins with an extra NUL and a format separator newline.
    # Filenames themselves are NUL-delimited and may contain newlines.
    for entry in log.split(b"\0\0\n"):
        files = {os.fsdecode(path) for path in entry.strip(b"\0").split(b"\0") if path}
        if files:
            yield files


def owner_of(filename, modules):
    return package_owner(str(PurePosixPath(filename).parent), modules)


def line_count(path):
    if path.is_symlink() or not path.is_file():
        return 0
    source = path.read_bytes()
    if not source or b"\0" in source:
        return 0
    return source.count(b"\n") + int(not source.endswith(b"\n"))


def hotspots(repo, counts):
    tracked = {os.fsdecode(path) for path in git(repo, "ls-tree", "-rz", "--name-only", "HEAD").split(b"\0")}
    rows = []
    for filename, changes in counts.items():
        if filename in tracked:
            lines = line_count(repo / filename)
            if lines:
                rows.append((filename, changes, lines, changes * lines))
    return sorted(rows, key=lambda row: (-row[-1], row[0]))[:20]


def manifest_modules(repo, ref=None):
    """Historical reports also read manifests from before the plugin migration."""
    if ref is None:
        return local_modules(repo)
    architecture = git_json(repo, ref, ARCHITECTURE)
    if architecture is not None and "modules" in architecture:
        listing = git(repo, "ls-tree", "-rz", "--name-only", ref, "--", "plugins/")
        plugins = []
        for raw in listing.split(b"\0"):
            path = PurePosixPath(os.fsdecode(raw))
            if len(path.parts) != 3 or path.name != ARCHITECTURE:
                continue
            rules = git_json(repo, ref, str(path))
            # During migration, plugin manifests also declared assembly edges.
            # These do not affect historical module ownership or table counts.
            rules.pop("assembly", None)
            plugins.append((path.parent, rules))
        return combine_manifests(architecture, plugins)["modules"]
    if architecture is None:
        return (git_json(repo, ref, MANIFEST) or {}).get("modules", {})
    listing = git(repo, "ls-tree", "-z", "--name-only", ref, "--", MODULES + "/").split(b"\0")
    modules = {}
    for raw in listing:
        name = os.fsdecode(raw)
        if name.endswith(".json"):
            modules[PurePosixPath(name).stem] = git_json(repo, ref, name)
    return modules


def git_json(repo, ref, path):
    result = subprocess.run(
        ["git", "-C", repo, "show", f"{ref}:{path}"], capture_output=True, check=False,
    )
    if result.returncode != 0:
        return None
    return json.loads(result.stdout)


def allowlist_counts(allowlist, modules):
    tables = {table for metadata in modules.values() for table in metadata.get("tables", [])}
    categories = Counter()
    for key, reason in allowlist.items():
        _, arrow, target = key.partition(" -> ")
        if key.startswith(("cycle: ", "app cycle: ")):
            category = "Cycles"
        elif key.startswith("api: "):
            category = "API imports"
        elif key.startswith("connection: "):
            category = "Connections"
        elif arrow and (target in tables or target[:1].isupper()):
            category = "Tables"
        elif arrow and target in modules:
            category = "Layers"
        elif "#" in key:
            category = "Transactions"
        elif reason.partition(":")[0].strip().isdigit():
            category = "API caps" if key.endswith("/api") else "Package caps"
        else:
            category = "Other"
        categories[category] += 1
    return tuple(categories[category] for category in ALLOWLIST_COLUMNS)


def allowlist_trend(repo, start, window):
    format_arg = "--format=%H %cI"
    baseline = git(repo, "log", "--first-parent", "-1", f"--before={start.isoformat()}", format_arg, "HEAD")
    changes = git(repo, "log", "--first-parent", "--reverse", *window, format_arg, "HEAD", "--", MANIFEST, ARCHITECTURE, MODULES, "plugins/*/architecture.json", ALLOWLIST)
    previous = None
    for item in (baseline + changes).decode().splitlines():
        ref, timestamp = item.split(" ", 1)
        allowlist = git_json(repo, ref, ALLOWLIST)
        if allowlist is None:
            continue
        modules = manifest_modules(repo, ref)
        counts = allowlist_counts(allowlist, modules)
        if counts != previous:
            commit_date = datetime.fromisoformat(timestamp.replace("Z", "+00:00")).astimezone(timezone.utc).date()
            yield commit_date, ref[:12], *counts
            previous = counts


def markdown_table(headers, rows):
    output = [headers, ("---",) * len(headers), *rows]
    return "\n".join(
        "| " + " | ".join(escape(str(cell)).replace("|", "&#124;").replace("\n", "\\n") for cell in row) + " |"
        for row in output
    )


def duplication(jscpd, dupl):
    if jscpd is not None:
        total = json.loads(jscpd.read_text())["statistics"]["total"]
        percentage = round(total["percentage"], 2)
        yield f"- Web (jscpd) **{total['clones']}** clone pairs, **{total['duplicatedLines']}** duplicate lines ({percentage}%)."
    if dupl is not None:
        matches = len(dupl.read_text().splitlines())
        yield f"- Go (dupl) **{matches}** reported clone locations."


def report(repo, as_of, jscpd=None, dupl=None):
    start = as_of - timedelta(days=90)
    window = [f"--since-as-filter={start.isoformat()}", f"--until={as_of.isoformat()}"]
    modules = manifest_modules(repo)
    file_counts = Counter()
    coupling_counts = Counter()
    owners = {}
    for files in changed_files(repo, window):
        file_counts.update(files)
        for filename in files - owners.keys():
            owners[filename] = owner_of(filename, modules)
        touched_modules = sorted({owners[filename] for filename in files} - {None})
        coupling_counts.update(combinations(touched_modules, 2))

    coupling = sorted(coupling_counts.items(), key=lambda pair: (-pair[1], pair[0]))[:20]
    sections = [
        "# Weekly code health",
        f"UTC reporting window {start.date()} through {as_of.date()}. Change frequency counts non-merge commits.",
        "## Hotspots (changes × current source lines)",
        markdown_table(("File", "Changes", "Lines", "Score"), hotspots(repo, file_counts)),
        "## Module pairs that change together",
        markdown_table(("Module A", "Module B", "Shared commits"), ((*pair, count) for pair, count in coupling)),
        "## Archguard allowlist counts",
        markdown_table(("Date", "Commit", *ALLOWLIST_COLUMNS), allowlist_trend(repo, start, window)),
    ]
    if jscpd is not None or dupl is not None:
        sections.extend(("## Duplication", "\n".join(duplication(jscpd, dupl))))
    return "\n\n".join(sections)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument("--as-of", type=date.fromisoformat, help="Use this UTC date as the end of the reporting window")
    parser.add_argument("--jscpd", type=Path, help="Read a jscpd JSON report")
    parser.add_argument("--dupl", type=Path, help="Read a dupl plumbing report")
    args = parser.parse_args()
    as_of = datetime.combine(args.as_of, time.max, timezone.utc) if args.as_of else datetime.now(timezone.utc)
    print(report(args.repo, as_of, args.jscpd, args.dupl))


if __name__ == "__main__":
    main()
