"""Git operations for a single managed project. Input is provided on stdin."""

import fcntl
import hashlib
import os
import shutil
import signal
from contextlib import contextmanager
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(request["root"])
SOURCE = ROOT.with_name("source")
SPACES = ".grasp-spaces"
GIT_ENV = {**os.environ, "GIT_TERMINAL_PROMPT": "0", "GIT_OPTIONAL_LOCKS": "0"}
for key in ("GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"):
    GIT_ENV.pop(key, None)
UUID = re.compile(r"[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}")


class Failure(Exception):
    """Only stable error keys may cross the SSH boundary."""


class BranchMismatch(Failure):
    def __init__(self, repo):
        super().__init__("unsafeDirectory")
        self.repo = repo


class NestedRepository(Failure):
    def __init__(self, path):
        super().__init__("nestedRepository")
        self.path = str(path).encode("utf-8", "replace").decode()


def require(condition, error="unsafeDirectory"):
    if not condition:
        raise Failure(error)


@contextmanager
def catalog_lock(operation):
    # A replacement rewrites the helper and its files. Concurrent clones may
    # share one catalog, but must not observe a partially installed one.
    import time
    fd = os.open(ROOT, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        # A disconnected writer must not publish long after its lease.
        deadline = time.monotonic() + (245 if operation == fcntl.LOCK_EX else 35)
        while True:
            try:
                fcntl.flock(fd, operation | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                require(time.monotonic() < deadline, "gitFailed")
                time.sleep(0.05)
        yield fd
    finally:
        os.close(fd)


def git(cwd, *args, allow_failure=False, limit=0, env=GIT_ENV, pass_fds=(), payload=None):
    # Server-initiated checks must not launch project hooks, diff programs or
    # text converters. Keep stdout bounded for large patches and path lists.
    cmd = ["git", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", *args]
    with tempfile.TemporaryFile() as output:
        ret = subprocess.run(cmd, cwd=cwd, env=env, input=payload, stdin=subprocess.DEVNULL if payload is None else None,
                             stdout=output,
                             stderr=subprocess.DEVNULL, timeout=240, pass_fds=pass_fds)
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
        with catalog_lock(fcntl.LOCK_EX) as fd:
            subprocess.run(["python3", helper, "install", stage, "/root"], check=True,
                           env={**GIT_ENV, "HOME": "/root", "GIT_CONFIG_GLOBAL": "/root/.gitconfig"},
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                           stdin=subprocess.DEVNULL, timeout=30, pass_fds=(fd,))


def directory(path, create=False):
    require(path.resolve() == path)
    if create:
        path.mkdir(exist_ok=True, mode=0o700)
    require(path.is_dir() and not path.is_symlink())
    return path


def space(space_id, create=False):
    if not space_id:
        return SOURCE
    require(UUID.fullmatch(space_id))
    return directory(directory(ROOT / SPACES, create) / space_id, create)


def repo_path(row):
    name = row["repo"]
    require(re.fullmatch(r"[A-Za-z0-9._-]+", name) and name not in (".", "..", ".git", SPACES))
    return SOURCE / name


def clone_base(row, repo):
    # A workspace branch belongs to the linked worktree. Only an initial
    # project checkout selects the branch of the base clone itself.
    requested = "" if row["space"] else row["branch"]
    args = []
    if requested:
        check_branch(ROOT, requested)
        args = ["--branch", requested]
    with catalog_lock(fcntl.LOCK_SH) as fd:
        if git(ROOT, "clone", "--quiet", *args, "--", row["url"], str(repo),
               allow_failure=True, pass_fds=(fd,)) is None:
            raise Failure("cloneFailed")
    for key in ("commitName", "commitEmail"):
        if row[key]:
            git(repo, "config", "--local", "user." + key[6:].lower(), row[key])
    return base_repo(row, repo)


def base_repo(row, repo=None):
    repo = repo or repo_path(row)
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
    if admin != meta or old != link:
        # For an archived checkout both links must describe the same
        # workspace and removal phase under a single previous root. Never
        # follow either absolute path back into the original checkout.
        relative = link.relative_to(ROOT)
        require(relative.parts[0] == SPACES and ".." not in admin.parts and ".." not in old.parts)
        if admin != meta:
            require(admin.parents[3].name == SOURCE.name)
            require(old == admin.parents[4] / ROOT.name / relative)
        else:
            # A previous repair can stop after replacing the forward link.
            require(old.parts[-len(relative.parts):] == relative.parts)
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


def paused_rebase(tree, meta, expected):
    # A stopped rebase temporarily detaches HEAD. Accept it only for validation
    # and only when Git recorded this worktree's own branch and original tip.
    ref = "refs/heads/" + expected
    for name in ("rebase-merge", "rebase-apply"):
        state = meta / name
        if not state.exists():
            continue
        directory(state)
        head, original = state / "head-name", state / "orig-head"
        require(all(p.is_file() and not p.is_symlink() and p.stat().st_size <= 4096
                    for p in (head, original)))
        return (git(tree, "rev-parse", "--symbolic-full-name", "HEAD") == "HEAD" and
                head.read_text().strip() == ref and original.read_text().strip() == commit(tree, ref))
    return False


def checkout_branch_from_receipt(base, row, record):
    # Reattach a lost checkout reply only for the original request. Once
    # accepted, its starting object can be pruned after a rebase.
    require(record["ref"] == row["ref"], "branchConflict")
    require(commit(base, record["base"]) == record["base"])
    expected = row["branch"]
    require(record["requestedBranch"] == expected, "branchConflict")
    if row["autoBranch"]:
        # A lost reply may predate persisting the generated collision suffix.
        require(re.fullmatch(re.escape(expected) + r"(?:-[0-9]+)?", record["branch"]))
        return record["branch"]
    return expected


def linked(base, row, *, repair=False, receipt=None, parent=None, retained=False, allow_rebase=False):
    if not row["space"]:
        return base
    tree = directory((parent or space(row["space"])) / row["repo"])
    meta, moved = link_metadata(base, tree)
    marker = meta / "grasp.json"
    require(marker.is_file() and not marker.is_symlink() and marker.stat().st_size <= 1024 * 1024)
    record = json.loads(marker.read_text())
    require(isinstance(record, dict) and record["space"] == row["space"])
    require(re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", record["base"]))
    require(not row["base"] or record["base"] == row["base"])
    expected = checkout_branch_from_receipt(base, row, record) if receipt is not None else row["branch"]
    require(record["branch"] == expected)
    if receipt is not None:
        paths = record["skipped"]
        require(isinstance(paths, list) and len(paths) <= 100 and all(isinstance(p, str) for p in paths))
        require(isinstance(record["truncated"], bool))
    if moved:
        require(repair)
        if not allow_rebase:
            # Read the restored metadata explicitly before relinking.
            # Invoking Git inside tree would still use the old archive.
            head = git(base, "--git-dir=" + str(meta), "rev-parse", "--symbolic-full-name", "HEAD")
            require(head == "refs/heads/" + expected or retained and head == "HEAD")
        replace_link(tree / ".git", "gitdir: " + str(meta))
        replace_link(meta / "gitdir", str(tree / ".git"))
        require(not link_metadata(base, tree)[1])
    require(git(tree, "rev-parse", "--show-toplevel") == str(tree))
    require(git(tree, "rev-parse", "--path-format=absolute", "--git-common-dir") == str(base / ".git"))
    if retained:
        require(git(tree, "rev-parse", "--symbolic-full-name", "HEAD") in
                ("HEAD", "refs/heads/" + expected))
    elif not (allow_rebase and paused_rebase(tree, meta, expected)):
        if branch(tree) != expected:
            raise BranchMismatch(row["repo"])
    commit(tree)
    if receipt is not None:
        receipt.update(base=record["base"], branch=expected, skipped=paths, truncated=record["truncated"])
    return tree


def validate_retained(row, repair):
    # Completed removals have no live membership, but Git still needs both
    # ends of the registration until the checkout is explicitly reclaimed.
    require(UUID.fullmatch(row["space"]))
    parent = ROOT / SPACES / ".retained" / row["space"]
    base = repo_path(row)
    tree = parent / base.name
    require(tree.resolve() == tree)
    if not os.path.lexists(tree):
        return
    directory(base / ".git")
    meta, _ = link_metadata(base, directory(tree))
    head = meta / "HEAD"
    require(head.is_file() and not head.is_symlink() and head.stat().st_size <= 128)
    require(re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", head.read_text().strip()))
    linked(base, row, repair=repair, parent=parent, retained=True)
    return base


def validate_space(row):
    parent = space(row["space"])
    if parent == SOURCE:
        require(not row.get("isolated"))
        return parent
    receipts = parent.parent / ".snapshots"
    if os.path.lexists(receipts):
        directory(receipts)
    receipt = receipts / parent.name
    if not row.get("isolated"):
        require(not os.path.lexists(receipt))
        return parent
    # Later edits belong to the copy. Check the publication receipt without
    # comparing current files to the contents at the time of the fork.
    require(receipt.is_file() and not receipt.is_symlink())
    with os.fdopen(os.open(receipt, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as stamp:
        require(re.fullmatch(rb"v2:[0-9a-f]{64}", stamp.read(68)))
    return parent


def validate(trees, *, repair):
    for index, row in enumerate(trees):
        try:
            if row.get("retained"):
                validate_retained(row, repair)
                continue
            parent = validate_space(row)
            if row["repo"]:
                linked(base_repo(row), row, parent=parent, repair=repair, allow_rebase=True)
        except Failure:
            if repair:
                raise
            # The server supplies the directory and expected branch from
            # its own catalog. Only return the position of the failed check.
            return dict(checked=index)
    return dict(checked=len(trees))


def resolve_commit(repo, ref):
    return git(repo, "rev-parse", "--verify", "--end-of-options", ref + "^{commit}", allow_failure=True)


def start_commit(row, source):
    if row["base"]:
        return commit(source, row["base"])
    ref = row["ref"]
    if not ref:
        # UI lineage is independent of Git history. Even a nested workspace
        # prefers main to its parent's HEAD. Avoid same-named tags.
        candidates = ["refs/heads/main", "refs/remotes/origin/main"]
        name = row["defaultBranch"]
        if name and name != "main":
            candidates.extend(["refs/heads/" + name, "refs/remotes/origin/" + name])
        candidates.append("refs/remotes/origin/HEAD")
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
    return git(repo, "status", "--porcelain=v1", "-z", "--no-renames",
               "--ignore-submodules=none", "--untracked-files=normal", limit=65536)


def occupied(base, name):
    # A branch like task/docs also prevents creating a branch named task.
    return bool(git(base, "for-each-ref", "--count=1", "--format=%(refname)",
                    "refs/heads/" + name, "refs/remotes/origin/" + name, "refs/tags/" + name))


def checkout_branch(base, tree, stem, auto):
    attempts = 1000 if auto else 1
    for number in range(1, attempts + 1):
        name = stem if number == 1 else f"{stem}-{number}"
        if auto and occupied(base, name):
            continue
        if git(tree, "switch", "--quiet", "--no-track", "-c", name, allow_failure=True) is not None:
            return name
        # Only a concurrent ref creation can justify a new candidate.
        require(occupied(base, name) and
                git(tree, "rev-parse", "--symbolic-full-name", "HEAD") == "HEAD", "gitFailed")
    raise Failure("branchConflict")


def discard_staging(base, tree, name, sha):
    # Only the private checkout can release the ref it created. Keep the
    # original error and leave the branch alone if ownership is uncertain.
    try:
        if not name or link_metadata(base, tree)[1] or branch(tree) != name:
            return
        # Restore only the temporary checkout's detached HEAD. An external
        # ref update would otherwise make its unchanged index look dirty.
        git(tree, "update-ref", "--no-deref", "HEAD", sha)
        git(base, "worktree", "remove", "--", str(tree))
        ref = "refs/heads/" + name
        with prepared_ref(base, f"option no-deref\ndelete {ref} {sha}"):
            # Another checkout may now use the same ref, even at the same tip.
            limit = 1024 * 1024
            listing = git(base, "worktree", "list", "--porcelain", limit=limit)
            require(len(listing) <= limit and b"branch " + os.fsencode(ref) not in listing.splitlines())
    except (Failure, OSError, ValueError, subprocess.SubprocessError):
        pass
    finally:
        if tree.exists():
            git(base, "worktree", "remove", "--", str(tree), allow_failure=True)


def check_branch(base, stem):
    require(stem and not stem.startswith("-") and stem != "HEAD" and "\x00" not in stem and
            git(base, "check-ref-format", "refs/heads/" + stem, allow_failure=True) is not None,
            "invalidBranch")


def add_worktree(base, target, sha, row, result):
    stem = row["branch"]
    check_branch(base, stem)
    if not row["autoBranch"]:
        require(git(base, "show-ref", "--verify", "--quiet", "refs/heads/" + stem,
                    allow_failure=True) is None, "branchConflict")

    # worktree add -b creates a ref even when checkout subsequently fails.
    # Finish checkout first. Move the prepared directory into place only
    # after recording its branch. Never clean up a user-visible path.
    with tempfile.TemporaryDirectory(dir=target.parent.parent) as staging:
        tree = Path(staging) / target.name
        git(base, "worktree", "add", "--quiet", "--detach", "--", str(tree), sha)
        name = None
        try:
            require(not os.path.lexists(target))
            name = checkout_branch(base, tree, stem, row["autoBranch"])
            result["branch"] = name
            meta, moved = link_metadata(base, tree)
            require(not moved and branch(tree) == name and commit(tree) == sha)
            with (meta / "grasp.json").open("x", encoding="utf-8") as marker:
                json.dump(result, marker)
            require(not os.path.lexists(target))
            git(base, "worktree", "move", "--", str(tree), str(target))
            require(link_metadata(base, target) == (meta, False))
            return meta
        finally:
            if tree.exists():
                discard_staging(base, tree, name, sha)


def root_receipt(base, requested):
    ref = git(base, "symbolic-ref", "-q", "HEAD", allow_failure=True)
    require(ref and ref.startswith("refs/heads/"), "missingBase")
    name = ref[len("refs/heads/"):]
    require(not requested or name == requested)
    sha = resolve_commit(base, "HEAD")
    if sha:
        return dict(branch=name, base=sha)
    # Only an empty repository can start without a commit. A broken remote
    # HEAD with branches available must be corrected before publication.
    require(not requested and not git(base, "for-each-ref", "--count=1", "--format=%(refname)",
                                      "refs/heads", "refs/remotes"), "missingBase")
    return dict(unborn=True)


@contextmanager
def checkout_lock(row):
    # A disconnected SSH worker can still be about to publish a directory.
    # Check absence and prepare under the same guest-local lock. Keep the
    # inode outside the workspace, stable across workers and out of backups.
    if row.get("snapshot"):
        require(UUID.fullmatch(row["space"]))
        key_path = ROOT / SPACES / row["space"]
    elif row["repo"]:
        key_path = repo_path(row)
    else:
        yield
        return
    key = hashlib.sha256(os.fsencode(key_path)).hexdigest()
    path = Path(tempfile.gettempdir()) / ("grasp-checkout-" + key)
    fd = os.open(path, os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(fd)


def checkout_receipt(row, *, repair=False):
    # Standalone probes are read-only. Only a published snapshot retry
    # can restore the paired links after a cold move.
    target = repo_path(row)
    if row["space"]:
        require(UUID.fullmatch(row["space"]))
        target = ROOT / SPACES / row["space"] / target.name
    require(target.resolve() == target and not target.is_symlink())
    if not target.exists():
        return {}
    if not row["space"]:
        return root_receipt(base_repo(row), row["branch"])
    result = {}
    linked(base_repo(row), row, receipt=result, repair=repair)
    return result


def checkout_worktree(base, target, row, result):
    source = linked(base, row["from"]) if row["from"] else base
    sha = start_commit(row, source)
    changed = status(source)
    paths = [entry[3:].decode("utf-8", "replace") for entry in changed.split(b"\0") if entry]
    result.update(space=row["space"], requestedBranch=row["branch"], ref=row["ref"], base=sha,
                  skipped=paths[:100], truncated=len(paths) > 100 or len(changed) > 65536)
    return add_worktree(base, target, sha, row, result)


@contextmanager
def reserve_directory(path):
    # Reserve an empty destination exclusively. On failure only release our
    # own empty reservation, never a published checkout or a writer's files.
    directory(path.parent)
    try:
        path.mkdir(mode=0o700)
    except FileExistsError as exc:
        raise Failure("unsafeDirectory") from exc
    identity = path.lstat()
    try:
        yield
    finally:
        try:
            if os.path.samestat(path.lstat(), identity):
                path.rmdir()
        except OSError:
            pass


def publish_first_worktree(base, repo, tree, target):
    # Publish a usable base before exposing a link to it. If the second
    # rename fails, a writer may already have opened the clone. Move only
    # our own inode out of the way and keep it outside automatic cleanup.
    with reserve_directory(target), reserve_directory(repo):
        identity = base.lstat()
        require(identity.st_dev == repo.lstat().st_dev and tree.lstat().st_dev == target.lstat().st_dev)
        base.rename(repo)
        try:
            tree.rename(target)
        except OSError:
            if os.path.samestat(repo.lstat(), identity):
                parked = Path(tempfile.mkdtemp(prefix=".grasp-checkout-", dir=SOURCE))
                repo.rename(parked / repo.name)
            raise


def first_checkout(repo, target, row):
    # Keep both checkouts private until Git has resolved the start, created
    # the branch and recorded its receipt. An excluded failure must not pin
    # a directory, URL or resolved commit for the next selection.
    with tempfile.TemporaryDirectory(dir=SOURCE) as staging, tempfile.TemporaryDirectory(dir=ROOT) as work:
        base = clone_base(row, Path(staging) / "checkout")
        if target is None:
            result = root_receipt(base, row["branch"])
            with reserve_directory(repo):
                base.rename(repo)
            return result

        result = {}
        tree = Path(work) / target.name
        meta = checkout_worktree(base, tree, row, result)
        # Both Git links are still private. Point them at the final paths
        # before moving either directory, under the checkout/receipt lock.
        replace_link(tree / ".git", "gitdir: " + str(repo / meta.relative_to(base)))
        replace_link(meta / "gitdir", str(target / ".git"))
        publish_first_worktree(base, repo, tree, target)
        return result


def checkout(row, result):
    verify = row.get("verifyOnly", False)
    parent = space(row["space"], create=not verify)
    if not row["repo"]:
        return
    repo = repo_path(row)
    target = parent / repo.name if row["space"] else None
    if not verify and row["allowClone"] and not os.path.lexists(repo):
        require(target is None or not os.path.lexists(target))
        result.update(first_checkout(repo, target, row))
        return
    base = base_repo(row)
    if target is None:
        result.update(root_receipt(base, row["branch"]))
    elif os.path.lexists(target):
        # Restore skips unconfirmed checkouts. Only a retry matching the
        # original receipt may repair their links in the restored copy.
        linked(base, row, repair=True, receipt=result)
    else:
        require(not verify)
        checkout_worktree(base, target, row, result)


def prepare(row):
    result = {}
    try:
        if row.get("snapshot"):
            result["members"] = snapshot_workspace(row)
        else:
            checkout(row, result)
    except Failure as exc:
        result["error"] = str(exc)
        if isinstance(exc, NestedRepository):
            result["errorPath"] = exc.path
        if isinstance(exc, BranchMismatch) and row.get("snapshot"):
            # One-based ordinal in the server's snapshot input. Do not
            # expose branch names or change the persisted checkout error.
            for number, member in enumerate(row["snapshot"]["members"], 1):
                if member["repo"] == exc.repo:
                    result["branchMismatchMember"] = number
                    break
    except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError):
        result["error"] = "gitFailed"
    return result


@contextmanager
def merged_tree(base, target, target_sha, source_sha, *, publish):
    # Use the same merge strategy for review and publication. Review writes
    # only to scratch objects. A confirmed merge must retain the resulting
    # tree in the repository so commit-tree can reference it.
    with tempfile.TemporaryDirectory() as scratch:
        fmt = "sha256" if len(source_sha) == 64 else "sha1"
        git(scratch, "init", "--quiet", "--template=", "--object-format=" + fmt)
        git(scratch, "config", "--local", "core.splitIndex", "false")
        # Honor the destination worktree's marker style without importing its
        # hooks, external merge drivers or other executable configuration.
        style = git(target, "config", "--get", "merge.conflictStyle", allow_failure=True)
        if style is not None:
            git(scratch, "config", "--local", "merge.conflictStyle", style)
        objects = directory(base / ".git" / "objects")
        env = GIT_ENV
        if publish:
            env = {**GIT_ENV, "GIT_OBJECT_DIRECTORY": str(objects)}
        else:
            require("\n" not in str(objects))
            Path(scratch, ".git/objects/info/alternates").write_text(str(objects) + "\n")
        git(scratch, "checkout", "--quiet", "--detach", target_sha, env=env)
        out = git(scratch, "-c", "user.name=Review", "-c", "user.email=review@example.invalid",
                  "merge", "--no-commit", "--no-ff", source_sha, env=env, allow_failure=True)
        if out is None:
            require(git(scratch, "ls-files", "--unmerged", limit=1, env=env), "gitFailed")
            yield scratch, None
        else:
            yield scratch, git(scratch, "write-tree", env=env)


def sparse_checkout(repo):
    # Linked worktrees can have their own core.sparseCheckout value.
    return git(repo, "config", "--bool", "--default=false", "--get", "core.sparseCheckout") == "true"


def review_merge(base, target, snapshot):
    if snapshot["targetSparse"]:
        return False, False
    old, tip = snapshot["targetSha"], snapshot["headSha"]
    ancestor = git(base, "merge-base", old, tip)
    if ancestor == tip:
        return False, False

    def can_install(repo, tree):
        if snapshot["dirty"] or snapshot["targetDirty"]:
            return False
        try:
            merge_paths(target, old, tree, repo=repo)
            return True
        except Failure as error:
            if str(error) != "pathBlocked":
                raise
            snapshot["pathBlocked"] = True
            return False

    if ancestor == old:
        return False, can_install(base, tip)
    # Paths added by both branches can already be tracked by the target.
    # Only protect paths the actual merge would add to that checkout.
    with merged_tree(base, target, old, tip, publish=False) as (repo, tree):
        return (True, False) if tree is None else (False, can_install(repo, tree))


def apply_sparse_selection(repo, scratch, env, head, limit):
    # Ask Git to apply the checkout's own patterns to a fresh HEAD index.
    # The same tree is already in that index. Keep -u confined to an empty
    # worktree so even a manually skipped deletion inside the cone is visible.
    empty = Path(scratch, "worktree")
    empty.mkdir()
    private = dict(env, GIT_DIR=git(repo, "rev-parse", "--absolute-git-dir"), GIT_WORK_TREE=str(empty))
    git(repo, "-c", "core.splitIndex=false", "read-tree", "-m", "-u", head, env=private)
    entries = git(repo, "ls-files", "-t", "-z", limit=limit, env=env)
    require(len(entries) <= limit, "gitFailed")
    # Some Git versions also ignore materialized paths outside the cone.
    root = os.fsencode(repo)
    visible = b"".join(entry[2:] + b"\0" for entry in entries.split(b"\0")
                       if entry.startswith(b"S ") and os.path.lexists(os.path.join(root, entry[2:])))
    if visible:
        git(repo, "-c", "core.splitIndex=false", "update-index", "--no-skip-worktree",
            "-z", "--stdin", env=env, payload=visible)


def hidden_changes(repo):
    # A clean status can hide local edits to tracked files. Only pay for
    # a full comparison against HEAD when the index can conceal changes.
    limit = 64 * 1024 * 1024
    entries = git(repo, "ls-files", "-v", "-z", limit=limit)
    if len(entries) <= limit and not re.search(rb"(?:^|\0)[a-zS] ", entries):
        return False
    with tempfile.TemporaryDirectory() as scratch:
        env = dict(GIT_ENV, GIT_INDEX_FILE=os.path.join(scratch, "index"))
        head = commit(repo)
        git(repo, "-c", "core.splitIndex=false", "read-tree", head, env=env)
        if sparse_checkout(repo):
            apply_sparse_selection(repo, scratch, env, head, limit)
        return git(repo, "diff", "--quiet", "--no-ext-diff", "--no-textconv",
                   "--ignore-submodules=none", "HEAD", "--", env=env, allow_failure=True) is None


def dirty(repo):
    if status(repo) or hidden_changes(repo):
        return True
    # Even an empty cherry-pick can have a clean index. Resolve the current
    # worktree's own administrative directory, including for linked trees.
    admin = Path(git(repo, "rev-parse", "--absolute-git-dir"))
    return any(os.path.lexists(admin / marker) for marker in (
        "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge",
        "rebase-apply", "sequencer", "BISECT_START",
    ))


def compare(data, merge):
    origin, dest = data["source"], data["target"]
    require(origin["space"] and origin["space"] != dest["space"] and
            origin["repo"] == dest["repo"] and origin["url"] == dest["url"])
    base = base_repo(origin)
    source = linked(base, origin)
    target = linked(base, dest)
    source_sha, target_sha = commit(source), commit(target)
    snapshot = dict(headSha=source_sha, targetSha=target_sha, branch=branch(source),
                    targetBranch=branch(target), dirty=dirty(source), targetDirty=dirty(target),
                    targetSparse=sparse_checkout(target))
    if not merge:
        cap = 512 * 1024
        patch = b""
        if not data.get("summaryOnly"):
            patch = git(source, "diff", "--no-color", "--no-ext-diff", "--no-textconv",
                        "--ignore-submodules=none", "--submodule=short",
                        target_sha + "..." + source_sha, "--", limit=cap)
        conflict, mergeable = review_merge(base, target, snapshot)
        return dict(snapshot, diff=patch[:cap].decode("utf-8", "replace"), truncated=len(patch) > cap,
                    conflict=conflict, mergeable=mergeable)
    require(not snapshot["dirty"] and not snapshot["targetDirty"], "dirty")
    require(not snapshot["targetSparse"], "pathBlocked")
    for field in ("headSha", "targetSha", "branch", "targetBranch"):
        require(snapshot[field] == data["review"][field], "stale")
    return publish_merge(base, source, target, snapshot)


@contextmanager
def prepared_ref(repo, command):
    # Git holds the ref locks until commit or EOF (abort). Checking HEAD
    # again *after* prepare also catches a switch between two equal tips.
    with subprocess.Popen(["git", "-c", "core.hooksPath=/dev/null", "update-ref", "--stdin"],
                          cwd=repo, env=GIT_ENV, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, text=True) as proc:
        proc.stdin.write("start\n" + command + "\nprepare\n")
        proc.stdin.flush()
        require(proc.stdout.readline() == "start: ok\n" and
                proc.stdout.readline() == "prepare: ok\n", "stale")
        yield
        proc.stdin.write("commit\n")
        proc.stdin.flush()
        require(proc.stdout.readline() == "commit: ok\n", "gitFailed")


@contextmanager
def merge_candidate(base, target, target_sha, source_sha):
    ancestor = git(base, "merge-base", target_sha, source_sha)
    require(ancestor != source_sha, "stale")
    if ancestor == target_sha:
        yield source_sha, None
        return
    with merged_tree(base, target, target_sha, source_sha, publish=True) as (repo, tree):
        if tree is None:
            # The ort strategy records the worktree including conflict
            # markers. Protect those paths just like a clean merge.
            require(git(repo, "rev-parse", "--verify", "MERGE_HEAD") == source_sha, "gitFailed")
            yield git(repo, "rev-parse", "--verify", "AUTO_MERGE"), Path(repo, ".git")
        else:
            yield git(base, "commit-tree", tree, "-p", target_sha, "-p", source_sha,
                      "-m", "Merge commit " + source_sha), None


def merge_paths(target, old, new, *, repo=None):
    # Raw, NUL-delimited records pair the destination mode with each path.
    # A gitlink cannot be published with link(2), even on a clean checkout.
    limit = 4 * 1024 * 1024
    raw = git(repo or target, "diff-tree", "-r", "-z", "--no-renames", "--raw",
              "--ignore-submodules=none", "--diff-filter=ADMT", old, new, "--", limit=limit)
    require(len(raw) <= limit, "dirty")
    incoming, outgoing = [], []
    added, removed, removed_dirs = [], set(), set()
    records = iter(raw.split(b"\0"))
    for header in records:
        if not header:
            break
        name = os.fsdecode(next(records))
        before, after, _, _, kind = header.split()
        if before == b":160000":
            # An existing submodule pointer changes only in the index.
            require(after in (b"000000", b"160000"), "pathBlocked")
            continue
        require(after != b"160000", "pathBlocked")
        if kind != b"D":
            incoming.append(name)
        if kind != b"A":
            outgoing.append(name)
        if kind == b"A":
            added.append(name)
        elif kind == b"D":
            removed.add(target / name)
            removed_dirs.update(target / parent for parent in Path(name).parents)
    for name in added:
        path = target
        for part in Path(name).parts:
            path /= part
            if path in removed or not os.path.lexists(path):
                break
            require(not path.is_symlink() and path.is_dir(), "pathBlocked")
        else:
            # A directory can become a file only if Git will remove every
            # entry. Never follow a link into an unrelated checkout.
            # Git leaves untracked empty directories in place, including
            # empty siblings of tracked files about to be removed.
            require(path in removed_dirs, "pathBlocked")
            for entry in path.rglob("*"):
                require(entry in removed or (entry in removed_dirs and not entry.is_symlink()
                                             and entry.is_dir()), "pathBlocked")
    return incoming, outgoing, removed_dirs


def link_file(source, dest):
    require(dest.parent.resolve() == dest.parent, "dirty")
    dest.parent.mkdir(parents=True, exist_ok=True)
    # Exclusive even if a writer races the last check. Preserve executable
    # bits and symlinks without following the link's target.
    os.link(source, dest, follow_symlinks=False)


def check_parked_file(path):
    if path.is_symlink():
        return
    require(path.is_file(), "dirty")
    # A writer can still hold a descriptor after rename. Probe for it with
    # a Linux read lease on the private inode, before comparing its contents.
    # The public path no longer opens this inode. Never wait on a writer.
    with path.open("rb") as file:
        fcntl.fcntl(file, fcntl.F_SETLEASE, fcntl.F_RDLCK)


@contextmanager
def park_tracked(target, admin, old, outgoing, env):
    if not outgoing:
        yield
        return
    # Keep originals outside automatic scratch cleanup. A failed rollback
    # must preserve both the parked copy and a concurrently recreated path.
    saved = Path(tempfile.mkdtemp(prefix="grasp-merge-", dir=admin))
    moved = []
    cleanup = False
    try:
        signal.signal(signal.SIGIO, signal.SIG_IGN)
        for name in outgoing:
            path, parked = target / name, saved / name
            require(path.parent.resolve() == path.parent and (path.is_symlink() or path.is_file()), "dirty")
            parked.parent.mkdir(parents=True, exist_ok=True)
            path.rename(parked)
            moved.append(name)
            check_parked_file(parked)
        # Use a fresh index to force a comparison with the reviewed blobs,
        # including Git attributes, modes, and the targets of symlinks.
        verify = {**env, "GIT_WORK_TREE": str(saved), "GIT_LITERAL_PATHSPECS": "1"}
        git(target, "read-tree", old, env=verify)
        for i in range(0, len(moved), 128):
            git(target, "diff", "--quiet", "--no-ext-diff", "--no-textconv",
                "--", *moved[i:i + 128], env=verify)
        require(not any(os.path.lexists(target / name) for name in moved), "dirty")
        yield
    except Exception as error:
        restored = True
        for name in moved:
            try:
                link_file(saved / name, target / name)
            except (Failure, OSError):
                # An installed file may already have an editor. Never
                # unlink it to roll back an incomplete publication.
                restored = False
        cleanup = restored
        raise Failure("dirty") from error
    else:
        cleanup = True
    finally:
        if cleanup:
            shutil.rmtree(saved, ignore_errors=True)


@contextmanager
def stage_conflict(admin, conflict):
    # Publish the index and merge state from the exact invocation that wrote
    # AUTO_MERGE. Running merge again against the live index can leave a
    # different set of conflict markers, or an unreported merge in progress.
    if conflict is None:
        yield
        return
    locks = {}
    try:
        for name in ("index", "ORIG_HEAD", "AUTO_MERGE", "MERGE_MODE", "MERGE_MSG", "MERGE_HEAD"):
            dest = admin / name
            require(not dest.is_dir(), "dirty")
            lock = admin / (name + ".lock")
            with lock.open("xb") as out:
                locks[dest] = lock
                with (conflict / name).open("rb") as src:
                    shutil.copyfileobj(src, out)
        require(not os.path.lexists(admin / "MERGE_HEAD"), "dirty")
        yield
        # Keep the index locked until all other files are installed.
        for dest in sorted(locks, key=lambda path: path.name == "index"):
            locks[dest].replace(dest)
            del locks[dest]
    finally:
        for lock in locks.values():
            lock.unlink(missing_ok=True)


def install_merge(target, old, new, conflict):
    incoming, outgoing, removed_dirs = merge_paths(target, old, new)
    admin = directory(Path(git(target, "rev-parse", "--absolute-git-dir")))
    with tempfile.TemporaryDirectory(dir=admin) as scratch:
        stage = Path(scratch)
        files = directory(stage / "incoming", create=True)
        env = {**GIT_ENV, "GIT_DIR": str(admin), "GIT_INDEX_FILE": str(stage / "index"),
               "GIT_WORK_TREE": str(files)}
        # Git checks tracked paths in a batch before writing them. Confine
        # its checkout to a private worktree so a late edit cannot be lost.
        git(target, "read-tree", old, env=env)
        git(target, "read-tree", "-m", "-u", old, new, env=env)
        # A successful read-tree can omit paths. Check the complete private
        # checkout before moving even the first original or staging conflicts.
        require(not sparse_checkout(target), "pathBlocked")
        for name in incoming:
            path = files / name
            require(path.parent.resolve() == path.parent and
                    (path.is_symlink() or path.is_file()), "pathBlocked")
        with stage_conflict(admin, conflict):
            require(not dirty(target), "dirty")
            with park_tracked(target, admin, old, outgoing, env):
                # Only empty directories can give way to a file. A new local
                # entry blocks rmdir or the exclusive link below.
                for path in sorted(removed_dirs, reverse=True):
                    if path != target and path.parent.resolve() == path.parent:
                        try:
                            path.rmdir()
                        except OSError:
                            pass
                for name in incoming:
                    link_file(files / name, target / name)
                if conflict is None:
                    git(target, "read-tree", "-i", "-m", old, new)


def publish_merge(base, source, target, snapshot):
    old, tip = snapshot["targetSha"], snapshot["headSha"]
    ref = "refs/heads/" + snapshot["targetBranch"]
    # Use a separate prepared transaction on the source worktree so
    # its own symbolic HEAD and its branch are both pinned during publish.
    with merge_candidate(base, target, old, tip) as (tree, conflict):
        new = old if conflict else tree
        with prepared_ref(source, "verify HEAD " + tip), prepared_ref(target, f"update {ref} {new} {old}"):
            # Refresh stat data after an archive restore or an index-only
            # update without staging any local edits.
            git(target, "update-index", "--refresh")
            require(not dirty(source) and not dirty(target), "dirty")
            require(branch(source) == snapshot["branch"] and branch(target) == snapshot["targetBranch"]
                    and commit(source) == tip and commit(target) == old, "stale")
            install_merge(target, old, tree, conflict)
    return dict(conflict=conflict is not None, sha=new)


def run():
    directory(ROOT)
    require(ROOT.is_absolute() and ROOT != Path("/") and ROOT != SOURCE)
    directory(SOURCE)
    data = request["data"]
    operations = {"prepare": prepare, "checkoutReceipt": checkout_receipt,
                  "validate": lambda trees: validate(trees, repair=True),
                  "preflight": lambda trees: validate(trees, repair=False), "catalog": catalog,
                  "setup": inspect_setup, "runSetup": run_setup, "remove": remove_worktrees,
                  "review": lambda pair: compare(pair, False), "merge": lambda pair: compare(pair, True)}
    operation = request["operation"]
    if operation in ("prepare", "checkoutReceipt"):
        with checkout_lock(data):
            return operations[operation](data)
    return operations[operation](data)


try:
    print(json.dumps({"result": run()}))
except Failure as error:
    print(json.dumps({"error": str(error)}))
except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError):
    print(json.dumps({"error": "gitFailed"}))
