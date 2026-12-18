"""Git operations for a single managed folder. Input is provided on stdin."""

import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(request["root"])
SPACES = ".grasp-spaces"
GIT_ENV = {**os.environ, "GIT_TERMINAL_PROMPT": "0", "GIT_OPTIONAL_LOCKS": "0"}
for key in ("GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"):
    GIT_ENV.pop(key, None)
UUID = re.compile(r"[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}")


class Failure(Exception):
    """Only stable error keys may cross the SSH boundary."""


def require(condition, error="unsafeDirectory"):
    if not condition:
        raise Failure(error)


def git(cwd, *args, allow_failure=False, limit=0):
    # Server-initiated checks must not launch project hooks, diff programs or
    # text converters. Keep stdout bounded for large patches and path lists.
    cmd = ["git", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", *args]
    with tempfile.TemporaryFile() as output:
        ret = subprocess.run(cmd, cwd=cwd, env=GIT_ENV, stdin=subprocess.DEVNULL,
                             stdout=output, stderr=subprocess.DEVNULL, timeout=240)
        if ret.returncode:
            if allow_failure:
                return None
            raise Failure("gitFailed")
        output.seek(0)
        if limit:
            return output.read(limit + 1)
        return output.read(16384).decode("utf-8", "replace").strip()


def catalog(files):
    # Same installer and scope checks as startup, with a private staging area.
    helper = "/opt/grasp-runtime/current/scripts/git-credentials.py"
    with tempfile.TemporaryDirectory() as stage:
        for name, body in files.items():
            require(re.fullmatch(r"(manifest\.json|\d+\.(secret|known_hosts))", name))
            path = Path(stage, name)
            path.write_text(body, encoding="utf-8")
            path.chmod(0o600)
        subprocess.run(["python3", helper, "install", stage, "/root"], check=True,
                       env={**GIT_ENV, "HOME": "/root", "GIT_CONFIG_GLOBAL": "/root/.gitconfig"},
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                       stdin=subprocess.DEVNULL, timeout=30)


def directory(path, create=False):
    require(path.resolve() == path)
    if create:
        path.mkdir(exist_ok=True, mode=0o700)
    require(path.is_dir() and not path.is_symlink())
    return path


def space(space_id, create=False):
    if not space_id:
        return ROOT
    require(UUID.fullmatch(space_id))
    return directory(directory(ROOT / SPACES, create) / space_id, create)


def base_repo(row, allow_clone=False):
    name = row["repo"]
    require(re.fullmatch(r"[A-Za-z0-9._-]+", name) and name not in (".", "..", ".git", SPACES))
    repo = ROOT / name
    if allow_clone and not repo.exists() and not repo.is_symlink():
        args = ["clone", "--quiet"]
        if row["defaultBranch"]:
            args += ["--branch", row["defaultBranch"]]
        if git(ROOT, *args, "--", row["url"], str(repo), allow_failure=True) is None:
            raise Failure("cloneFailed")
        for key in ("commitName", "commitEmail"):
            if row[key]:
                git(repo, "config", "--local", "user." + key[6:].lower(), row[key])
    directory(repo)
    directory(repo / ".git")
    require(git(repo, "config", "--local", "--get", "remote.origin.url") == row["url"])
    require(git(repo, "rev-parse", "--show-toplevel") == str(repo))
    return repo


def branch(repo):
    # --short changes its spelling when a tag has the same name.
    ref = git(repo, "symbolic-ref", "HEAD")
    prefix = "refs/heads/"
    require(ref.startswith(prefix))
    return ref[len(prefix):]


def commit(repo, ref="HEAD"):
    return git(repo, "rev-parse", "--verify", "--end-of-options", ref + "^{commit}")


def link_metadata(base, tree):
    # Check both links before trusting any worktree-controlled .git file.
    # An archive moved to another workspace can still point to the old root.
    link = tree / ".git"
    require(link.is_file() and not link.is_symlink())
    raw = link.read_text().strip()
    require(raw.startswith("gitdir: "))
    admin = Path(raw[8:])
    if not admin.is_absolute():
        admin = (tree / admin).resolve()
    require(re.fullmatch(r"[A-Za-z0-9._-]+", admin.name) and admin.name not in (".", ".."))
    require(admin.parts[-4:-1] == (base.name, ".git", "worktrees"))
    meta = directory(base / ".git" / "worktrees" / admin.name)
    backlink = meta / "gitdir"
    require(backlink.is_file() and not backlink.is_symlink())
    old = Path(backlink.read_text().strip())
    if not old.is_absolute():
        old = (meta / old).resolve()
    require(old.parts[-4:] == (SPACES, tree.parent.name, tree.name, ".git"))
    common = meta / "commondir"
    require(common.is_file() and not common.is_symlink() and
            (meta / common.read_text().strip()).resolve() == base / ".git")
    return meta, admin != meta or old != link


def replace_link(path, value):
    # Update only links inside this restored archive. Git's repair command
    # can follow an absolute path into an original checkout still on disk.
    with tempfile.TemporaryDirectory(dir=path.parent) as staging:
        replacement = Path(staging) / "link"
        replacement.write_text(value + "\n")
        os.replace(replacement, path)


def linked(base, row, repair=False, receipt=None):
    if not row["space"]:
        return base
    tree = directory(space(row["space"]) / row["repo"])
    meta, moved = link_metadata(base, tree)
    marker = meta / "grasp.json"
    require(marker.is_file() and not marker.is_symlink() and marker.stat().st_size <= 1024 * 1024)
    record = json.loads(marker.read_text())
    require(record["space"] == row["space"] and record["branch"] == row["branch"])
    require(not row["base"] or record["base"] == row["base"])
    require(re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", record["base"]))
    require(commit(base, record["base"]) == record["base"])
    if moved:
        require(repair)
        replace_link(tree / ".git", "gitdir: " + str(meta))
        replace_link(meta / "gitdir", str(tree / ".git"))
        require(not link_metadata(base, tree)[1])
    require(git(tree, "rev-parse", "--show-toplevel") == str(tree))
    require(git(tree, "rev-parse", "--path-format=absolute", "--git-common-dir") == str(base / ".git"))
    require(branch(tree) == row["branch"])
    commit(tree)
    if receipt is not None:
        paths = record["skipped"]
        require(isinstance(paths, list) and len(paths) <= 100 and all(isinstance(p, str) for p in paths))
        receipt.update(base=record["base"], skipped=paths, truncated=bool(record["truncated"]))
    return tree


def validate(trees):
    for row in trees:
        if not row["repo"]:
            space(row["space"])
            continue
        linked(base_repo(row), row, repair=True)


def resolve_commit(repo, ref):
    return git(repo, "rev-parse", "--verify", "--end-of-options", ref + "^{commit}", allow_failure=True)


def start_commit(row, source):
    if row["base"]:
        return commit(source, row["base"])
    ref = row["ref"]
    if not ref and not row["newRepo"]:
        return commit(source)
    if not ref:
        # A configured default always denotes a branch. Never let Git's
        # shorthand lookup pick a similarly named, possibly older tag.
        name = row["defaultBranch"]
        candidates = (["refs/heads/" + name, "refs/remotes/origin/" + name]
                      if name else ["refs/remotes/origin/HEAD"])
    else:
        require(not ref.startswith("-") and "\x00" not in ref and
                git(source, "check-ref-format", "--allow-onelevel", ref, allow_failure=True) is not None,
                "missingBase")
        if ref.startswith("refs/") or ref == "HEAD":
            candidates = [ref]
        else:
            # The local branch and its origin tracking ref are one choice,
            # with the local branch preferred. A tag requires disambiguation.
            local = "refs/heads/" + ref
            remote = "refs/remotes/origin/" + ref
            tree = resolve_commit(source, local) or resolve_commit(source, remote)
            tag = resolve_commit(source, "refs/tags/" + ref)
            tracking = resolve_commit(source, "refs/remotes/" + ref) if "/" in ref else None
            choices = [sha for sha in (tree, tag, tracking) if sha]
            require(len(choices) <= 1, "ambiguousBase")
            if choices:
                return choices[0]
            require(re.fullmatch("[a-fA-F0-9]{7,64}", ref), "missingBase")
            candidates = [ref]
    for name in candidates:
        sha = resolve_commit(source, name)
        if sha:
            return sha
    raise Failure("missingBase")


def status(repo):
    return git(repo, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=normal", limit=65536)


def checkout(row, result):
    require(row["space"])
    parent = space(row["space"], create=True)
    if not row["repo"]:
        return
    base = base_repo(row, row["allowClone"])
    target = parent / row["repo"]
    if target.exists() or target.is_symlink():
        # A lost response may leave a complete checkout. Reattach only when
        # identity matches this request; never remove an existing directory.
        linked(base, row, receipt=result)
        return
    source = linked(base, row["from"]) if row["from"] else base
    sha = start_commit(row, source)
    changed = status(source)
    paths = [entry[3:].decode("utf-8", "replace") for entry in changed.split(b"\0") if entry]
    result.update(space=row["space"], branch=row["branch"], base=sha,
                  skipped=paths[:100], truncated=len(paths) > 100 or len(changed) > 65536)
    name = row["branch"]
    require(not name.startswith("-") and name != "HEAD" and
            git(base, "check-ref-format", "refs/heads/" + name, allow_failure=True) is not None,
            "invalidBranch")
    require(git(base, "show-ref", "--verify", "--quiet", "refs/heads/" + name,
                allow_failure=True) is None, "branchConflict")
    git(base, "worktree", "add", "--quiet", "-b", name, "--", str(target), sha)
    meta, moved = link_metadata(base, target)
    require(not moved and branch(target) == name and commit(target) == sha)
    with (meta / "grasp.json").open("x", encoding="utf-8") as marker:
        json.dump(result, marker)


def prepare(row):
    result = {}
    try:
        checkout(row, result)
    except Failure as exc:
        result["error"] = str(exc)
    except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError):
        result["error"] = "gitFailed"
    return result


def compare(data, merge):
    origin, dest = data["source"], data["target"]
    require(origin["space"] and origin["space"] != dest["space"] and
            origin["repo"] == dest["repo"] and origin["url"] == dest["url"])
    base = base_repo(origin)
    source = linked(base, origin)
    target = linked(base, dest)
    source_sha, target_sha = commit(source), commit(target)
    snapshot = dict(headSha=source_sha, targetSha=target_sha, branch=branch(source),
                    targetBranch=branch(target), dirty=bool(status(source)), targetDirty=bool(status(target)))
    if not merge:
        cap = 512 * 1024
        patch = git(source, "diff", "--no-color", "--no-ext-diff", "--no-textconv",
                    target_sha + "..." + source_sha, "--", limit=cap)
        return dict(snapshot, diff=patch[:cap].decode("utf-8", "replace"), truncated=len(patch) > cap)
    require(not snapshot["dirty"] and not snapshot["targetDirty"], "dirty")
    for field in ("headSha", "targetSha", "branch", "targetBranch"):
        require(snapshot[field] == data["review"][field], "stale")
    require(git(target, "rev-parse", "--verify", "MERGE_HEAD", allow_failure=True) is None, "dirty")
    out = git(target, "merge", "--no-squash", "--commit", "--no-edit", "--no-overwrite-ignore", "--no-autostash",
              source_sha, allow_failure=True)
    if out is None:
        require(git(target, "rev-parse", "--verify", "MERGE_HEAD", allow_failure=True) == source_sha,
                "gitFailed")
        return dict(conflict=True, sha=commit(target))
    # A successful exit is insufficient if a branch-local merge option
    # left a staged merge. Report success only for the reviewed history.
    merged = commit(target)
    require(branch(target) == snapshot["targetBranch"] and
            git(target, "rev-parse", "--verify", "MERGE_HEAD", allow_failure=True) is None and
            git(target, "merge-base", "--is-ancestor", source_sha, merged, allow_failure=True) is not None,
            "gitFailed")
    return dict(conflict=False, sha=merged)


def run():
    directory(ROOT)
    require(ROOT.is_absolute() and ROOT != Path("/"))
    data = request["data"]
    operations = {"prepare": prepare, "validate": validate, "catalog": catalog,
                  "review": lambda pair: compare(pair, False), "merge": lambda pair: compare(pair, True)}
    return operations[request["operation"]](data)


try:
    print(json.dumps({"result": run()}))
except Failure as error:
    print(json.dumps({"error": str(error)}))
except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError):
    print(json.dumps({"error": "gitFailed"}))
