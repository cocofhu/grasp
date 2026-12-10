#!/usr/bin/env python3
"""Fail when a pull request adds or worsens a gocognit or funlen finding.

Compare golangci-lint JSON reports of the merge base and the candidate. A
candidate finding passes only when the base already reported the same function
for the same rule with an equal or higher value. Functions are matched by name,
first in the same file (following renames), then anywhere in the base report,
and each base finding is used at most once. Function bodies are compared, not
the changed lines, so growing an existing function past the limit fails even
when its declaration line is untouched.
"""

import argparse
from dataclasses import dataclass
import json
from pathlib import Path
import re
import subprocess
import sys


PATTERNS = (
    ("gocognit", "cognitive", re.compile(r"cognitive complexity (\d+) of func `([^`]+)` is high")),
    ("funlen", "lines", re.compile(r"Function '([^']+)' is too long \((\d+) > \d+\)")),
    ("funlen", "statements", re.compile(r"Function '([^']+)' has too many statements \((\d+) > \d+\)")),
)


@dataclass(frozen=True)
class Finding:
    rule: str
    function: str
    path: str
    line: int
    value: int


def parse_report(path):
    data = json.loads(Path(path).read_text(encoding="utf-8") or "{}")
    findings = []
    for issue in data.get("Issues") or []:
        linter, text = issue.get("FromLinter"), issue.get("Text", "")
        for name, kind, pattern in PATTERNS:
            if linter != name or not (match := pattern.search(text)):
                continue
            if name == "gocognit":
                value, function = int(match[1]), match[2]
            else:
                function, value = match[1], int(match[2])
            position = issue.get("Pos") or {}
            findings.append(Finding(f"{name}/{kind}", function, position.get("Filename", ""), position.get("Line", 0), value))
            break
        else:
            raise ValueError(f"unrecognized {linter} finding: {text!r}")
    return findings


def renames(repo, base, head):
    output = subprocess.check_output(
        ["git", "-C", repo, "diff", "--name-status", "-z", "--find-renames", base, head, "--"],
    ).decode("utf-8")
    fields = iter(output.rstrip("\0").split("\0"))
    mapping = {}
    for status in fields:
        if not status:
            continue
        if status.startswith(("R", "C")):
            source, target = next(fields), next(fields)
            mapping[source] = target
        else:
            next(fields)
    return mapping


def compare(base_findings, head_findings, moved):
    unused = list(base_findings)

    def take(predicate):
        for index, candidate in enumerate(unused):
            if predicate(candidate):
                return unused.pop(index)
        return None

    regressions = []
    pending = []
    for finding in head_findings:
        same_file = take(lambda old: (old.rule, old.function) == (finding.rule, finding.function)
                         and moved.get(old.path, old.path) == finding.path)
        if same_file is None:
            pending.append(finding)
        elif finding.value > same_file.value:
            regressions.append((finding, same_file))
    for finding in pending:
        elsewhere = take(lambda old: (old.rule, old.function) == (finding.rule, finding.function))
        if elsewhere is None or finding.value > elsewhere.value:
            regressions.append((finding, elsewhere))
    return sorted(regressions, key=lambda item: (item[0].path, item[0].line, item[0].rule))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base", required=True, help="merge base commit")
    parser.add_argument("--head", default="HEAD")
    parser.add_argument("--base-report", required=True)
    parser.add_argument("--head-report", required=True)
    args = parser.parse_args()

    try:
        base_findings = parse_report(args.base_report)
        head_findings = parse_report(args.head_report)
        moved = renames(args.repo, args.base, args.head)
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        print(f"complexity-ratchet: {error}", file=sys.stderr)
        return 2

    regressions = compare(base_findings, head_findings, moved)
    print(f"complexity-ratchet: {len(head_findings)} findings on the candidate, "
          f"{len(base_findings)} on the merge base, {len(regressions)} new or worse.")
    for finding, previous in regressions:
        before = f"was {previous.value}" if previous else "new"
        print(f"{finding.path}:{finding.line}: {finding.rule} {finding.function} = {finding.value} ({before})")
    return 1 if regressions else 0


if __name__ == "__main__":
    sys.exit(main())
