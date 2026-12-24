#!/usr/bin/env python3
"""Check the proposed PR merge tree and audit the PR's move commits."""

import argparse
from collections import Counter
from dataclasses import dataclass
from fnmatch import fnmatchcase
from html import escape
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys


POLICY_PATH = ".github/pr-policy.json"
ARCHGUARD_ALLOWLIST = "internal/archguard/allowlist.json"
COMMENT_ALLOWLIST = "internal/i18nguard/comment_allowlist.json"
CAP = re.compile(r"\s*([0-9]+)\s*:")
GO_TOKEN = re.compile(
    r"(?P<space>[ \t\r\n]+)|(?P<comment>//[^\n]*|/\*.*?\*/)|"
    r'(?P<path>"(?:[^"\\\n]|\\[^\n])*"|`[^`]*`)|'
    r"(?P<identifier>[^\W\d]\w*)|(?P<symbol>.)",
    re.DOTALL,
)


def git(repo, *args):
    return subprocess.check_output(["git", "-C", repo, *args])


def commit_id(value):
    if not re.fullmatch(r"[a-f0-9]{40}", value):
        raise ValueError("expected a full Git commit SHA")
    return value


def read_blob(repo, commit, filename):
    record = git(repo, "ls-tree", "-z", "--full-tree", commit, "--", f":(literal){filename}")
    if not record:
        return None
    mode, kind, blob = record.partition(b"\t")[0].split()
    if kind != b"blob" or mode not in (b"100644", b"100755"):
        raise ValueError(f"{filename!r} must be a regular file")
    return git(repo, "cat-file", "blob", blob.decode("ascii"))


def unique_keys(pairs):
    values = {}
    for key, value in pairs:
        if key in values:
            raise ValueError(f"duplicate JSON key {key!r}")
        values[key] = value
    return values


def read_json(repo, commit, filename):
    raw = read_blob(repo, commit, filename)
    if raw is None:
        return None
    try:
        value = json.loads(raw, object_pairs_hook=unique_keys)
        if not isinstance(value, dict):
            raise ValueError("expected a JSON object")
    except ValueError as error:
        raise ValueError(f"{filename!r}: {error}") from error
    return value


def read_allowlist(repo, commit, filename):
    entries = read_json(repo, commit, filename)
    if entries is None:
        return {}
    if any(not isinstance(reason, str) for reason in entries.values()):
        raise ValueError(f"{filename!r} must map each key to a reason string")
    return entries


def matches(path, pattern):
    if pattern.endswith("/**"):
        directory = pattern.removesuffix("/**")
        return path == directory or path.startswith(directory + "/")
    directory, _, basename = path.rpartition("/")
    prefix, _, glob = pattern.rpartition("/")
    return directory == prefix and fnmatchcase(basename, glob)


@dataclass
class Change:
    old_mode: str
    new_mode: str
    old_blob: str
    new_blob: str
    status: str
    source: str
    target: str


def changes(repo, before, after, *, renames=False):
    options = ["--find-renames=90%", "-l0"] if renames else ["--no-renames"]
    fields = iter(git(
        repo, "diff", "--raw", "-z", "--no-abbrev", "--no-ext-diff",
        "--no-textconv", *options, before, after, "--",
    ).rstrip(b"\0").split(b"\0"))
    for field in fields:
        if not field:
            continue
        old_mode, new_mode, old_blob, new_blob, status = field[1:].decode("ascii").split()
        source = os.fsdecode(next(fields))
        target = os.fsdecode(next(fields)) if status.startswith("R") else source
        yield Change(old_mode, new_mode, old_blob, new_blob, status, source, target)


def label_hint(label):
    return f"add the {label!r} label if the change has the required approval"


def check_paths(repo, base, candidate, policy, labels, violations):
    architecture_label = policy["labels"]["architecture"]
    schema_label = policy["labels"]["schema"]
    for change in changes(repo, base, candidate):
        path = change.source
        if architecture_label not in labels and any(matches(path, glob) for glob in policy["protected_paths"]):
            violations.append(f"{path!r}: protected path changed; {label_hint(architecture_label)}")
        if schema_label not in labels and matches(path, policy["schema_snapshot"]):
            violations.append(f"{path!r}: schema snapshot changed; {label_hint(schema_label)}")


def cap_increases(old, new):
    for key in sorted(old.keys() & new.keys()):
        before = CAP.match(old[key])
        after = CAP.match(new[key])
        if after and (not before or int(after[1]) > int(before[1])):
            yield key, before[1] if before else "none", after[1]


def comment_occurrences(entries):
    counts = Counter()
    for key, reason in entries.items():
        filename, _, fingerprint = key.rpartition("#")
        count, separator, note = reason.partition(":")
        if (not filename.endswith(".go") or not re.fullmatch(r"[a-f0-9]{64}", fingerprint)
                or not separator or not re.fullmatch(r"[1-9][0-9]*", count) or not note.strip()):
            raise ValueError(f"{COMMENT_ALLOWLIST!r}: {key!r} needs a Go file, SHA-256 fingerprint, positive count, and reason")
        counts[fingerprint] += int(count)
    return counts


def check_allowlists(repo, base, candidate, policy, labels, violations):
    architecture_label = policy["labels"]["architecture"]
    summary = [
        "### PR policy allowlists",
        "",
        "| File | Added keys | Removed keys |",
        "| --- | ---: | ---: |",
    ]
    for path in policy["allowlists"]:
        try:
            old = read_allowlist(repo, base, path)
            new = read_allowlist(repo, candidate, path)
            # A base without the file registers it for the first time; the
            # added-key check below requires the label for that.
            if path == COMMENT_ALLOWLIST and read_blob(repo, base, path) is not None:
                before = comment_occurrences(old)
                after = comment_occurrences(new)
                for fingerprint in sorted(after - before):
                    violations.append(
                        f"{path!r}: Chinese comment occurrences for {fingerprint} "
                        f"increased from {before[fingerprint]} to {after[fingerprint]}"
                    )
        except ValueError as error:
            summary.append(f"| `{path}` | — | — |")
            violations.append(str(error))
            continue
        added = sorted(new.keys() - old.keys())
        removed = old.keys() - new.keys()
        summary.append(f"| `{path}` | {len(added)} | {len(removed)} |")
        if architecture_label in labels:
            continue
        for key in added:
            violations.append(f"{path!r}: added allowlist key {key!r}; {label_hint(architecture_label)}")
        if path == ARCHGUARD_ALLOWLIST:
            for key, before, after in cap_increases(old, new):
                violations.append(
                    f"{path!r}: raised cap for {key!r} from {before} to {after}; "
                    f"{label_hint(architecture_label)}"
                )
    return summary


def manifest_changes(old, new, registrations):
    """Count new registrations and list every other manifest change."""
    if old is None or new is None:
        return 0, ["manifest added" if old is None else "manifest removed"]
    changes = [
        f"changed top-level {key!r}"
        for key in sorted((old.keys() | new.keys()) - {"modules"})
        if old.get(key) != new.get(key)
    ]
    old_modules, new_modules = old.get("modules", {}), new.get("modules", {})
    if not isinstance(old_modules, dict) or not isinstance(new_modules, dict):
        raise ValueError("'modules' must be a JSON object")
    changes += [f"added module {name!r}" for name in sorted(new_modules.keys() - old_modules.keys())]
    changes += [f"removed module {name!r}" for name in sorted(old_modules.keys() - new_modules.keys())]
    added = 0
    for name in sorted(old_modules.keys() & new_modules.keys()):
        before, after = old_modules[name], new_modules[name]
        if not isinstance(before, dict) or not isinstance(after, dict):
            raise ValueError(f"module {name!r} must be a JSON object")
        for field in sorted(before.keys() | after.keys()):
            was, now = before.get(field), after.get(field)
            if was == now:
                continue
            if field in registrations and isinstance(was if was is not None else [], list) and isinstance(now, list):
                previous = was or []
                changes += [
                    f"removed {item!r} from {field!r} of module {name!r}"
                    for item in previous if item not in now
                ]
                added += sum(item not in previous for item in now)
            else:
                changes.append(f"changed {field!r} of module {name!r}")
    return added, changes


def combine_manifests(global_rules, plugins):
    """Resolve plugin-local declarations without executing code from a PR."""
    modules, paths = {}, {}
    for base, rules in [(PurePosixPath("."), global_rules), *plugins]:
        if base.parts and rules.keys() - {"modules", "packages"}:
            raise ValueError(f"{base}: plugin cannot change global architecture rules")
        declared, overrides = rules.get("modules", {}), rules.get("packages", {})
        if not isinstance(declared, dict) or not isinstance(overrides, dict):
            raise ValueError(f"{base}: expected modules and packages objects")
        for name, module in declared.items():
            if name in modules or not re.fullmatch(r"[a-z][a-z0-9]*(?:-[a-z0-9]+)*", name):
                raise ValueError(f"{base}: invalid or duplicate module {name!r}")
            if not isinstance(module, dict) or "paths" in module:
                raise ValueError(f"{base}: invalid module {name!r}")
            directory = local_path(base, module.get("dir", ""))
            modules[name] = {**module, "dir": directory, "paths": []}
            if directory in paths:
                raise ValueError(f"duplicate ownership of {directory!r}")
            paths[directory] = name
        for local, name in overrides.items():
            directory = local_path(base, local)
            if directory in paths:
                raise ValueError(f"duplicate ownership of {directory!r}")
            paths[directory] = name
    for directory, name in sorted(paths.items()):
        if not isinstance(name, str) or name not in modules:
            raise ValueError(f"{directory}: unknown module {name!r}")
        modules[name]["paths"].append(directory)
    return {**{k: v for k, v in global_rules.items() if k != "packages"}, "modules": modules}


def local_path(base, local):
    if not isinstance(local, str) or not local or any(char in local for char in "\\*?["):
        raise ValueError(f"{base}: invalid package {local!r}")
    path = PurePosixPath(local)
    if path.is_absolute() or ".." in path.parts or str(path) != local:
        raise ValueError(f"{base}: invalid package {local!r}")
    return str(base / path)


def read_manifest(repo, commit, manifest):
    root = read_json(repo, commit, manifest["architecture"])
    listing = git(repo, "ls-tree", "-rz", "--name-only", commit, "--", "plugins/")
    files = [PurePosixPath(os.fsdecode(raw)) for raw in listing.split(b"\0") if raw]
    plugins = [(f.parent, read_json(repo, commit, str(f))) for f in files
               if len(f.parts) == 3 and f.match(manifest["plugins"])]
    if root is None:
        if plugins:
            raise ValueError("missing root architecture.json")
        return None
    return combine_manifests(root, plugins)


def local_modules(repo):
    root = Path(repo)
    files = sorted(root.glob("plugins/*/architecture.json"))
    plugins = [(PurePosixPath(f.parent.relative_to(root)), json.loads(f.read_text(), object_pairs_hook=unique_keys))
               for f in files]
    return combine_manifests(json.loads((root / "architecture.json").read_text(), object_pairs_hook=unique_keys),
                             plugins)["modules"]


def package_owner(directory, modules):
    # Overrides apply to a single package. Only module roots own descendants.
    for name, module in modules.items():
        if directory in module["paths"]:
            return name
    return max(((len(m["dir"]), name) for name, m in modules.items()
                if directory.startswith(m["dir"] + "/")), default=(0, None))[1]


def inherited_moves(repo, base, old, new):
    """Catch transfers hidden by an added override on an existing package."""
    files = git(repo, "ls-tree", "-rz", "--name-only", base, "--", "cmd", "internal", "kernel", "plugins")
    existing = {str(PurePosixPath(os.fsdecode(f)).parent) for f in files.split(b"\0") if f.endswith(b".go")}
    for name, module in sorted(new.items()):
        for directory in module["paths"]:
            owner = package_owner(directory, old)
            if owner and owner != name and directory in existing and directory not in old[owner]["paths"]:
                yield f"transferred package {directory!r} from module {owner!r} to {name!r}"


def check_manifest(repo, base, candidate, policy, labels, violations):
    """New registrations in an existing module pass; other manifest changes need the label."""
    manifest = policy.get("manifest")
    if not manifest:
        return []
    architecture_label = policy["labels"]["architecture"]
    path = manifest["architecture"]
    try:
        old = read_manifest(repo, base, manifest)
        new = read_manifest(repo, candidate, manifest)
        if old == new:
            return []
        added, changes = manifest_changes(old, new, set(manifest["registrations"]))
        if old and new:
            changes.extend(inherited_moves(repo, base, old["modules"], new["modules"]))
    except ValueError as error:
        violations.append(f"{path!r}: {error}")
        return []
    if architecture_label not in labels:
        violations.extend(f"{path!r}: {change}; {label_hint(architecture_label)}" for change in changes)
    return [
        "",
        "### Module manifest",
        "",
        f"`{path}`: {added} new registrations, {len(changes)} changes that need the {architecture_label!r} label.",
    ]


class GoHeader:
    """Scan only Go's package and import declarations. Leave the body untouched."""

    def __init__(self, raw):
        self.source = raw.decode("utf-8")
        self.offset = int(self.source.startswith("\ufeff"))
        self.skip_layout()

    def token(self):
        return GO_TOKEN.match(self.source, self.offset)

    def take(self, value=None, kind=None):
        token = self.token()
        if token is None or (value is not None and token[0] != value) or (kind and token.lastgroup != kind):
            return False
        self.offset = token.end()
        return True

    def require(self, value=None, kind=None):
        if not self.take(value=value, kind=kind):
            raise ValueError("invalid Go package or import declaration")

    def skip_layout(self):
        newline = False
        while (token := self.token()) is not None and token.lastgroup in ("space", "comment"):
            newline |= "\n" in token[0]
            self.offset = token.end()
        return newline

    def end_statement(self, *, in_group=False):
        end = self.offset
        newline = self.skip_layout()
        if not newline and self.take(";"):
            end = self.offset
            self.skip_layout()
        elif not newline and (token := self.token()) is not None and not (in_group and token[0] == ")"):
            raise ValueError("missing separator in Go package or import declaration")
        return end

    def import_spec(self):
        if self.take("."):
            self.skip_layout()
        elif self.take(kind="identifier") and self.skip_layout():
            raise ValueError("missing Go import path after alias")
        token = self.token()
        self.require(kind="path")
        return token[0]

    def outside_declarations(self):
        start = self.offset
        self.require("package")
        self.skip_layout()
        self.require(kind="identifier")
        end = self.end_statement()
        cgo_declarations = []
        while self.take("import"):
            declaration_start = end
            self.skip_layout()
            paths = []
            if self.take("("):
                self.skip_layout()
                while not self.take(")"):
                    paths.append(self.import_spec())
                    self.end_statement(in_group=True)
            else:
                paths.append(self.import_spec())
            end = self.end_statement()
            # A comment adjacent to import "C" supplies code to cgo.
            cgo_paths = ('"C"', '`C`', r'"\x43"', r'"\103"', r'"\u0043"', r'"\U00000043"')
            if any(path.replace("\r", "") in cgo_paths for path in paths):
                cgo_declarations.append(self.source[declaration_start:end])
        comments = [token[0] for token in GO_TOKEN.finditer(self.source, start, end) if token.lastgroup == "comment"]
        return self.source[:start], comments, cgo_declarations, self.source[end:]


def move_problem(repo, change):
    if change.old_mode != change.new_mode:
        if change.status in ("A", "D"):
            return "additions and deletions are allowed only as renames of at least 90% similarity"
        return "file mode changed"
    if change.status.startswith("R") and change.old_blob == change.new_blob:
        return None
    go_change = (
        change.status.startswith(("M", "R"))
        and change.old_mode in ("100644", "100755")
        and change.source.endswith(".go")
        and change.target.endswith(".go")
    )
    if go_change:
        old = git(repo, "cat-file", "blob", change.old_blob)
        new = git(repo, "cat-file", "blob", change.new_blob)
        try:
            if GoHeader(old).outside_declarations() == GoHeader(new).outside_declarations():
                return None
        except ValueError:
            return "could not verify the Go package and import declarations"
    return "changed content outside Go package and import declarations"


def check_move_commits(repo, base, head, violations):
    commits = git(repo, "log", "--reverse", "-z", "--format=%H%x00%s", f"{base}..{head}", "--")
    fields = iter(commits.split(b"\0"))
    for commit, subject in zip(fields, fields):
        if not subject.startswith(b"move:"):
            continue
        commit = commit.decode("ascii")
        parents = git(repo, "show", "-s", "--format=%P", commit).decode("ascii").split()
        if not parents:
            violations.append(f"move commit {commit[:12]}: root commit has no files to rename; split this commit")
            continue
        for change in changes(repo, parents[0], commit, renames=True):
            problem = move_problem(repo, change)
            if problem:
                path = repr(change.source)
                if change.target != change.source:
                    path += f" -> {change.target!r}"
                violations.append(f"move commit {commit[:12]}, {path}: {problem}; split this commit")


def check_candidate(repo, base, head, candidate):
    if candidate == head:
        if git(repo, "merge-base", base, head).decode("ascii").strip() == base:
            return
    elif git(repo, "show", "-s", "--format=%P", candidate).decode("ascii").split() == [base, head]:
        return
    raise ValueError("candidate must be the tested merge of the event's base and head commits")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--event", type=Path, required=True)
    parser.add_argument("--policy-ref", required=True)
    parser.add_argument("--candidate", required=True)
    args = parser.parse_args()

    try:
        repo = Path.cwd()
        event = json.loads(args.event.read_text(encoding="utf-8"))["pull_request"]
        base = commit_id(event["base"]["sha"])
        head = commit_id(event["head"]["sha"])
        candidate = commit_id(args.candidate)
        policy_ref = commit_id(args.policy_ref)
        check_candidate(repo, base, head, candidate)

        if policy_ref != base:
            bootstrap = policy_ref == head and read_blob(repo, base, POLICY_PATH) is None
            if not bootstrap:
                raise ValueError("use the base branch policy except when first registering it on that branch")
        policy = read_json(repo, policy_ref, POLICY_PATH)
        if policy is None:
            raise ValueError(f"missing policy configuration {POLICY_PATH!r}")
        labels = {label["name"] for label in event["labels"]}
        violations = []
        check_paths(repo, base, candidate, policy, labels, violations)
        summary = check_allowlists(repo, base, candidate, policy, labels, violations)
        summary += check_manifest(repo, base, candidate, policy, labels, violations)
        check_move_commits(repo, base, head, violations)
    except (OSError, ValueError, KeyError, TypeError, subprocess.CalledProcessError) as error:
        print(f"pr-policy: {error}", file=sys.stderr)
        return 1

    for violation in violations:
        print(f"pr-policy: {violation}", file=sys.stderr)
    if violations:
        summary.extend(("", "### PR policy violations", ""))
        summary.extend(f"- {escape(violation)}" for violation in violations)
    report = "\n".join(summary) + "\n"
    if summary_file := os.environ.get("GITHUB_STEP_SUMMARY"):
        with Path(summary_file).open("a", encoding="utf-8") as output:
            output.write(report)
    print(report, end="")
    return bool(violations)


if __name__ == "__main__":
    sys.exit(main())
