#!/usr/bin/env python3
"""Per-module Go statement coverage with committed floors.

Read a `go test -coverprofile` file of the server module, attribute every
package to the registered module whose path is the longest prefix of the
package directory, and compare each module's statement coverage with
server/coverage-floors.json. A module below its floor fails. A registered
module that has Go statements but no floor also fails, so new modules start
with an explicit floor. `--update` rewrites the floors to the current values
rounded down to whole percent, minus one point of headroom for
scheduling-dependent paths; lowering a floor is a protected change.
"""

import argparse
from collections import defaultdict
import json
import math
import os
from pathlib import Path
import sys


GO_MODULE = "github.com/cocofhu/grasp/"


def module_paths(modules_dir):
    paths = {}
    for manifest in sorted(Path(modules_dir).glob("*.json")):
        data = json.loads(manifest.read_text(encoding="utf-8"))
        for path in data.get("paths", []):
            paths[path.rstrip("/")] = manifest.stem
    return paths


def owner(package_dir, paths):
    best = None
    for path, name in paths.items():
        if (package_dir == path or package_dir.startswith(path + "/")) and (best is None or len(path) > len(best[0])):
            best = (path, name)
    return best[1] if best else None


def parse_profile(profile):
    blocks = {}
    lines = Path(profile).read_text(encoding="utf-8").splitlines()
    if not lines or not lines[0].startswith("mode:"):
        raise ValueError(f"{profile}: not a Go cover profile")
    for line in lines[1:]:
        if not line.strip():
            continue
        location, statements, count = line.rsplit(" ", 2)
        # The same block appears once per test binary that compiled it; covered in any counts.
        key = location
        covered = int(count) > 0
        previous = blocks.get(key)
        blocks[key] = (int(statements), covered or (previous is not None and previous[1]))
    return blocks


def coverage_by_module(blocks, paths):
    totals = defaultdict(lambda: [0, 0])
    for location, (statements, covered) in blocks.items():
        filename = location.split(":", 1)[0]
        if not filename.startswith(GO_MODULE):
            continue
        package_dir = filename[len(GO_MODULE):].rsplit("/", 1)[0]
        name = owner(package_dir, paths)
        if name is None:
            continue
        totals[name][0] += statements
        totals[name][1] += statements if covered else 0
    return {name: (covered * 100.0 / total if total else 100.0, total) for name, (total, covered) in totals.items()}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", required=True)
    parser.add_argument("--modules", default="server/modules")
    parser.add_argument("--floors", default="server/coverage-floors.json")
    parser.add_argument("--update", action="store_true")
    args = parser.parse_args()

    try:
        paths = module_paths(args.modules)
        measured = coverage_by_module(parse_profile(args.profile), paths)
        floors_path = Path(args.floors)
        floors = json.loads(floors_path.read_text(encoding="utf-8")) if floors_path.exists() else {}
    except (OSError, ValueError) as error:
        print(f"module-coverage: {error}", file=sys.stderr)
        return 2

    if args.update:
        updated = {name: max(math.floor(pct) - 1, 0) for name, (pct, _) in sorted(measured.items())}
        floors_path.write_text(json.dumps(updated, indent=2) + "\n", encoding="utf-8")
        print(f"module-coverage: wrote {len(updated)} floors to {floors_path}")
        return 0

    failures = []
    rows = ["| Module | Statements | Coverage | Floor |", "| --- | ---: | ---: | ---: |"]
    for name, (pct, statements) in sorted(measured.items()):
        floor = floors.get(name)
        rows.append(f"| {name} | {statements} | {pct:.1f}% | {'—' if floor is None else f'{floor}%'} |")
        if floor is None:
            failures.append(f"{name}: {pct:.1f}% has no floor; add it to {args.floors}")
        elif pct < floor:
            failures.append(f"{name}: {pct:.1f}% is below its floor of {floor}%")
    for name in sorted(floors.keys() - measured.keys()):
        failures.append(f"{name}: has a floor but no measured statements; remove it from {args.floors}")

    report = "### Server coverage by module\n\n" + "\n".join(rows) + "\n"
    if summary := os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(summary, "a", encoding="utf-8") as output:
            output.write(report)
    print(report)
    for failure in failures:
        print(f"::error::module coverage: {failure}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
