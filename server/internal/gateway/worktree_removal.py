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


def removable_tree(row, caches, parent):
    base = base_repo(row)
    tree = linked(base, row, parent=parent)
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


def removal_plan(data):
    require(data["spaces"])
    for item in data["spaces"]:
        space_id = item["space"]
        require(UUID.fullmatch(space_id))
        parent = ROOT / SPACES / space_id
        staging = ROOT / SPACES / ".removing" / space_id
        retained = ROOT / SPACES / ".retained" / space_id
        require(all(path.resolve() == path for path in (parent, staging, retained)))
        resume = item["allowMissing"]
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
        require(not live & staged and not saved & (live | staged)
                and live | staged | saved <= members.keys(), "dirty")
        trees = []
        pending = []
        for name, row in members.items():
            require(row["space"] == space_id)
            if name in saved:
                base = base_repo(row)
                linked(base, row, parent=retained, retained=True)
                pending.append((row, base, retained))
                continue
            if resume and name not in live | staged:
                continue
            base, tree = removable_tree(row, data["caches"], staging if name in staged else parent)
            trees.append((row, base, tree))
        if trees or pending or parent.exists() or staging.exists():
            yield parent, staging, trees, pending


def detach_retained(row, base, parent):
    # A crash after "worktree move" leaves HEAD attached. Revalidate the
    # receipt and both Git links even if the original directory is gone.
    saved = linked(base, row, parent=parent, retained=True)
    ref = git(saved, "rev-parse", "--symbolic-full-name", "HEAD")
    if ref != "HEAD":
        require(ref == "refs/heads/" + row["branch"])
        head = commit(saved)
        git(saved, "update-ref", "--no-deref", "HEAD", head, head)


def remove_worktrees(data):
    plan = list(removal_plan(data))
    if data["checkOnly"]:
        return True

    # Move each checkout with Git so the administrative backlink stays
    # valid. A crash between moves leaves a deterministic path for retry.
    # Do not unlink anything until every isolated checkout passes again.
    parked = []
    try:
        for parent, staging, trees, pending in plan:
            for row, base, retained in pending:
                detach_retained(row, base, retained)
            if trees:
                directory(staging.parent, create=True)
                directory(staging, create=True)
            for row, base, tree in trees:
                target = staging / tree.name
                if tree != target:
                    require(not os.path.lexists(target))
                    git(base, "worktree", "move", "--", str(tree), str(target))
                parked.append((row, base, target, parent / tree.name))
        for row, base, target, original in parked:
            removable_tree(row, data["caches"], target.parent)
        for parent, staging, _, _ in plan:
            require(not parent.exists() or not any(directory(parent).iterdir()), "dirty")
        # A shell can keep writing through its cwd or an open descriptor
        # even after a rename. Keep the entire checkout until the sandbox
        # owner can quiesce writers and inspect it before reclamation.
        if not parked and not plan:
            return True
        retained = directory(ROOT / SPACES / ".retained", create=True)
        for row, base, target, original in parked:
            saved = directory(retained / row["space"], create=True) / target.name
            require(not os.path.lexists(saved), "dirty")
            git(base, "worktree", "move", "--", str(target), str(saved))
            # Release the branch without a checkout/reset or touching files.
            detach_retained(row, base, saved.parent)
        for parent, staging, _, _ in plan:
            for path in (staging, parent):
                if path.exists():
                    directory(path).rmdir()
    except Exception:
        # Never overwrite a concurrently recreated path. If a move back
        # fails, leave the worktree in .removing for recovery or retry.
        for _, base, target, original in reversed(parked):
            if target.is_dir() and not target.is_symlink() and not os.path.lexists(original):
                git(base, "worktree", "move", "--", str(target), str(original), allow_failure=True)
        raise
    return True
