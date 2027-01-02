"""Git operations for a single managed project. Input is provided on stdin."""

import fcntl
import hashlib
import os
import stat
import time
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


def require(condition, error="unsafeDirectory"):
    if not condition:
        raise Failure(error)


@contextmanager
def catalog_lock(operation):
    # A replacement rewrites the helper and its files. Concurrent clones may
    # share one catalog, but must not observe a partially installed one.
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


def git(cwd, *args, allow_failure=False, limit=0, pass_fds=()):
    # Disable project hooks and keep output bounded for long path lists.
    cmd = ["git", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", *args]
    with tempfile.TemporaryFile() as output:
        ret = subprocess.run(cmd, cwd=cwd, env=GIT_ENV, stdin=subprocess.DEVNULL,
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
    # Never use the new chat branch for the source clone.
    requested = row.get("sourceBranch", "") if row["space"] else row["branch"]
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


def paused_rebase(tree, meta):
    # A stopped rebase temporarily detaches HEAD. Accept it only for validation
    # and only when the recorded local branch still has its original tip.
    for name in ("rebase-merge", "rebase-apply"):
        state = meta / name
        if not state.exists():
            continue
        directory(state)
        head, original = state / "head-name", state / "orig-head"
        require(all(p.is_file() and not p.is_symlink() and p.stat().st_size <= 4096
                    for p in (head, original)))
        ref = head.read_text().strip()
        return (ref.startswith("refs/heads/") and
                git(tree, "rev-parse", "--symbolic-full-name", "HEAD") == "HEAD" and
                original.read_text().strip() == commit(tree, ref))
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


def linked(base, row, *, repair=False, receipt=None, parent=None, retained=False, validating=False):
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
    if retained:
        # A resumed removal may detach only the branch parked by that removal.
        expected = record.get("retainedBranch", expected)
    if validating:
        recorded = record.get("isolated")
        if recorded is None:
            recorded = os.path.lexists(tree.parent.parent / ".snapshots" / tree.parent.name)
        require(recorded == row.get("isolated", False))
    if receipt is not None:
        paths = record["skipped"]
        require(isinstance(paths, list) and len(paths) <= 100 and all(isinstance(p, str) for p in paths))
        require(isinstance(record["truncated"], bool))
    if moved:
        require(repair)
        if not validating:
            # Read the restored metadata explicitly before relinking.
            # Invoking Git inside tree would still use the old archive.
            head = git(base, "--git-dir=" + str(meta), "rev-parse", "--symbolic-full-name", "HEAD")
            if retained:
                require(head in ("HEAD", "refs/heads/" + expected))
            else:
                require(head.startswith("refs/heads/"))
        replace_link(tree / ".git", "gitdir: " + str(meta))
        replace_link(meta / "gitdir", str(tree / ".git"))
        require(not link_metadata(base, tree)[1])
    require(git(tree, "rev-parse", "--show-toplevel") == str(tree))
    require(git(tree, "rev-parse", "--path-format=absolute", "--git-common-dir") == str(base / ".git"))
    # The receipt binds the checkout to a repository, directory and starting
    # point. A user may freely rename or switch branches after publication.
    if receipt is not None:
        require(branch(tree) == expected)
    elif retained:
        ref = git(tree, "rev-parse", "--symbolic-full-name", "HEAD")
        require(ref in ("HEAD", "refs/heads/" + expected))
    elif not (validating and paused_rebase(tree, meta)):
        branch(tree)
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
    # Older isolated directories carry a snapshot receipt. New ones record
    # their kind in each linked checkout and do not publish snapshots.
    if os.path.lexists(receipt):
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
                linked(base_repo(row), row, parent=parent, repair=repair, validating=True)
        except Failure:
            if repair:
                raise
            # The server looks up the failed directory in its own catalog.
            return dict(checked=index)
    return dict(checked=len(trees))


def resolve_commit(repo, ref):
    return git(repo, "rev-parse", "--verify", "--end-of-options", ref + "^{commit}", allow_failure=True)


def sync_source(base, row):
    # Refresh only the selected remote branch, without changing any chat
    # refs. A local merge or a reset could silently consume a user's edits.
    name = row.get("sourceBranch")
    if not name:
        # A blank project selection followed the remote default at clone time.
        # Never infer the selection from the user's current local checkout.
        origin = git(base, "symbolic-ref", "-q", "refs/remotes/origin/HEAD", allow_failure=True)
        require(origin and origin.startswith("refs/remotes/origin/"), "sourceChanged")
        name = origin[len("refs/remotes/origin/"):]
    check_branch(base, name)
    local = "refs/heads/" + name
    remote = "refs/remotes/origin/" + name
    require(git(base, "symbolic-ref", "-q", "HEAD", allow_failure=True) == local, "sourceChanged")
    with catalog_lock(fcntl.LOCK_SH) as fd:
        fetched = git(base, "fetch", "--no-tags", "--no-recurse-submodules",
                      "--no-write-fetch-head", "origin", "+" + local + ":" + remote,
                      allow_failure=True, pass_fds=(fd,))
    require(fetched is not None, "sourceFetchFailed")
    upstream = commit(base, remote)
    before = commit(base)
    require(branch(base) == name and not git(base, "status", "--porcelain=v1",
            "--untracked-files=no", "--ignore-submodules=none", limit=1), "sourceChanged")
    if before != upstream:
        require(git(base, "merge-base", "--is-ancestor", before, upstream,
                    allow_failure=True) is not None, "sourceChanged")
        require(git(base, "merge", "--ff-only", "--no-edit", "--no-autostash",
                    "--no-overwrite-ignore", "--", upstream, allow_failure=True) is not None,
                "sourceChanged")
    require(branch(base) == name and commit(base) == upstream, "sourceChanged")
    return upstream


def start_commit(row, source, fresh):
    # A retry after a failed branch creation keeps its resolved commit.
    if row["base"]:
        return commit(source, row["base"])
    upstream = commit(source) if fresh else sync_source(source, row)
    ref = row["ref"]
    if not ref:
        return upstream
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


@contextmanager
def prepared_ref(repo, command):
    # Git holds the ref lock while rollback checks other worktrees.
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
    if not row["repo"]:
        yield
        return
    key_path = repo_path(row)
    key = hashlib.sha256(os.fsencode(key_path)).hexdigest()
    path = Path(tempfile.gettempdir()) / ("grasp-checkout-" + key)
    fd = os.open(path, os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        deadline = time.monotonic() + 35
        while True:
            try:
                fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if request["operation"] != "prepare" or time.monotonic() >= deadline:
                    raise
                time.sleep(0.05)
        yield
    finally:
        os.close(fd)


def checkout_receipt(row):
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
    linked(base_repo(row), row, receipt=result)
    return result


def checkout_worktree(base, target, row, result, *, fresh=False):
    sha = start_commit(row, base, fresh)
    changed = status(base)
    paths = [entry[3:].decode("utf-8", "replace") for entry in changed.split(b"\0") if entry]
    result.update(space=row["space"], isolated=row.get("isolated", False),
                  requestedBranch=row["branch"], ref=row["ref"], base=sha,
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
        meta = checkout_worktree(base, tree, row, result, fresh=True)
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
        checkout(row, result)
    except Failure as exc:
        result["error"] = str(exc)
    except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError):
        result["error"] = "gitFailed"
    return result


def run():
    directory(ROOT)
    require(ROOT.is_absolute() and ROOT != Path("/") and ROOT != SOURCE)
    directory(SOURCE)
    data = request["data"]
    operations = {"prepare": prepare, "checkoutReceipt": checkout_receipt,
                  "validate": lambda trees: validate(trees, repair=True),
                  "preflight": lambda trees: validate(trees, repair=False), "catalog": catalog,
                  "setup": inspect_setup, "runSetup": run_setup, "remove": remove_worktrees}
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
