def check_removal_index(tree, index):
    # Use NUL-delimited paths so tabs, newlines and non-ASCII names retain
    # their filesystem spelling. Bound memory even for very large indexes.
    tail = b""
    for chunk in iter(lambda: index.read(65536), b""):
        records = (tail + chunk).split(b"\0")
        tail = records.pop()
        for record in records:
            require(record.startswith(b"H "), "dirty")
            if record.startswith(b"H 160000 "):
                # A plain gitlink in a new worktree has no checkout. Even
                # ignored files or an initialized submodule must block removal.
                path = tree / os.fsdecode(record.split(b"\t", 1)[1])
                if os.path.lexists(path):
                    require(path.is_dir() and path.resolve() == path and not any(path.iterdir()), "dirty")
    require(not tail, "dirty")


def removable_tree(row, caches, parent, *, repair=False):
    base = base_repo(row)
    tree = linked(base, row, parent=parent, repair=repair)
    meta, moved = link_metadata(base, tree)
    require(not moved and not any((meta / name).exists() for name in (
        "locked", "index.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD",
        "rebase-merge", "rebase-apply", "sequencer", "BISECT_START")), "dirty")
    # A clean status can hide edits to skip-worktree or assume-unchanged
    # paths. Verify those flags and each submodule directory independently.
    with tempfile.TemporaryFile() as index:
        subprocess.run(["git", "-c", "core.fsmonitor=false", "ls-files", "-v", "--stage", "-z"],
                       cwd=tree, env=GIT_ENV, check=True, stdin=subprocess.DEVNULL,
                       stdout=index, stderr=subprocess.DEVNULL, timeout=240)
        index.seek(0)
        check_removal_index(tree, index)

    require(not git(tree, "status", "--porcelain=v1", "-z", "--untracked-files=normal",
                    "--ignore-submodules=none", limit=1), "dirty")
    # Git normally removes ignored files too. Keep edited configuration and
    # unknown ignored files safe, even within an ignored parent directory.
    excludes = [":(exclude,glob)**/" + name + "/**" for name in caches]
    ignored = git(tree, "ls-files", "-z", "--others", "--ignored", "--exclude-standard",
                  "--", *excludes, limit=INCLUDE_PATH_BYTES)
    require(len(ignored) <= INCLUDE_PATH_BYTES, "dirty")
    if ignored:
        process_includes(base, tree, {os.fsdecode(path) for path in ignored.split(b"\0") if path})
    return base, tree


def removal_plan(data, locks):
    require(data["spaces"])
    for item in data["spaces"]:
        space_id = item["space"]
        require(UUID.fullmatch(space_id))
        parent = ROOT / SPACES / space_id
        staging = ROOT / SPACES / ".removing" / space_id
        retained = ROOT / SPACES / ".retained" / space_id
        require(all(path.resolve() == path for path in (parent, staging, retained)))
        resume = item["allowMissing"]
        repair = resume and not data["checkOnly"]
        members = {row["repo"]: row for row in item["trees"]}
        live = set()
        if parent.exists() or not resume:
            live = {p.name for p in space(space_id).iterdir()}
        staged = set()
        if staging.exists():
            require(resume)
            staged = {p.name for p in directory(staging).iterdir()}
        saved = set()
        if retained.exists():
            require(resume)
            saved = {p.name for p in directory(retained).iterdir()}
        present = live | staged | saved
        require(not live & staged and not saved & (live | staged)
                and present <= members.keys(), "dirty")
        trees = []
        pending = []
        for name, row in members.items():
            require(row["space"] == space_id)
            if name not in present:
                require(resume)
                continue
            source = staging if name in staged else parent
            if name in saved:
                source = retained
            fd = locks.enter_context(_setup_lock(source / name))
            require(fd is not None, "dirty")
            if name in saved:
                base = base_repo(row)
                linked(base, row, parent=retained, retained=True, repair=repair)
                pending.append((row, base, retained, fd))
                continue
            base, tree = removable_tree(row, data["caches"], source, repair=repair)
            trees.append((row, base, tree, fd))
        if trees or pending or parent.exists() or staging.exists():
            yield parent, staging, trees, pending


def detach_retained(row, base, parent, fd):
    # A crash after "worktree move" leaves HEAD attached. Revalidate the
    # receipt and both Git links even if the original directory is gone.
    saved = linked(base, row, parent=parent, retained=True)
    ref = git(saved, "rev-parse", "--symbolic-full-name", "HEAD")
    if ref != "HEAD":
        require(ref.startswith("refs/heads/"))
        head = commit(saved)
        git(saved, "update-ref", "--no-deref", "HEAD", head, head, pass_fds=(fd,))


def remove_worktrees(data):
    from contextlib import ExitStack
    # A disconnected Bash may still hold the lock after its lease expires.
    # Reacquire the entire selection after preflight and keep it locked
    # through both moves, branch detachment and any rollback.
    with ExitStack() as locks:
        plan = list(removal_plan(data, locks))
        if data["checkOnly"]:
            return True
        return _remove_locked(data, plan)


def _remove_locked(data, plan):
    # Move each checkout with Git so the administrative backlink stays
    # valid. A crash between moves leaves a deterministic path for retry.
    # Do not unlink anything until every isolated checkout passes again.
    parked = []
    try:
        for parent, staging, trees, pending in plan:
            for row, base, retained, fd in pending:
                detach_retained(row, base, retained, fd)
            if trees:
                directory(staging.parent, create=True)
                directory(staging, create=True)
            for row, base, tree, fd in trees:
                target = staging / tree.name
                if tree != target:
                    require(not os.path.lexists(target))
                    git(base, "worktree", "move", "--", str(tree), str(target), pass_fds=(fd,))
                parked.append((row, base, target, parent / tree.name, fd))
        for row, _, target, _, _ in parked:
            removable_tree(row, data["caches"], target.parent)
        for parent, staging, _, _ in plan:
            require(not parent.exists() or not any(directory(parent).iterdir()), "dirty")
        # A shell can keep writing through its cwd or an open descriptor
        # even after a rename. Keep the entire checkout until the sandbox
        # owner can quiesce writers and inspect it before reclamation.
        if not parked and not plan:
            return True
        retained = directory(ROOT / SPACES / ".retained", create=True)
        for row, base, target, _, fd in parked:
            saved = directory(retained / row["space"], create=True) / target.name
            require(not os.path.lexists(saved), "dirty")
            # Preserve the live branch at the point of removal even if the
            # worktree switched branches after its initial checkout.
            meta, _ = link_metadata(base, target)
            marker = meta / "grasp.json"
            record = json.loads(marker.read_text())
            record["retainedBranch"] = branch(target)
            replace_link(marker, json.dumps(record))
            git(base, "worktree", "move", "--", str(target), str(saved), pass_fds=(fd,))
            # Release the branch without a checkout/reset or touching files.
            detach_retained(row, base, saved.parent, fd)
        for parent, staging, _, _ in plan:
            for path in (staging, parent):
                if path.exists():
                    directory(path).rmdir()
            receipts = parent.parent / ".snapshots"
            if receipts.exists():
                (directory(receipts) / parent.name).unlink(missing_ok=True)
    except Exception:
        # Never overwrite a concurrently recreated path. If a move back
        # fails, leave the worktree in .removing for recovery or retry.
        for _, base, target, original, fd in reversed(parked):
            if target.is_dir() and not target.is_symlink() and not os.path.lexists(original):
                git(base, "worktree", "move", "--", str(target), str(original),
                    allow_failure=True, pass_fds=(fd,))
        raise
    return True
