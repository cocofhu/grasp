def removable_tree(row, caches, parent):
    base = base_repo(row)
    tree = linked(base, row, parent=parent)
    meta, moved = link_metadata(base, tree)
    require(not moved and not any((meta / name).exists() for name in (
        "locked", "index.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD",
        "rebase-merge", "rebase-apply", "sequencer", "BISECT_START")), "dirty")
    # A clean status can hide edits to skip-worktree or assume-unchanged
    # paths. Reject these and submodules, which have their own Git state.
    with tempfile.TemporaryFile() as index:
        subprocess.run(["git", "-c", "core.fsmonitor=false", "ls-files", "-v", "--stage"],
                       cwd=tree, env=GIT_ENV, check=True, stdin=subprocess.DEVNULL,
                       stdout=index, stderr=subprocess.DEVNULL, timeout=240)
        index.seek(0)
        require(all(line.startswith(b"H ") and not line.startswith(b"H 160000 ")
                    for line in index), "dirty")

    require(not git(tree, "status", "--porcelain=v1", "-z", "--untracked-files=normal",
                    "--ignore-submodules=none", limit=1), "dirty")
    # Git normally removes ignored files too. Keep edited configuration and
    # unknown ignored files safe, even within an ignored parent directory.
    excludes = [":(exclude,glob)**/" + name + "/**" for name in caches]
    ignored = git(tree, "ls-files", "-z", "--others", "--ignored", "--exclude-standard",
                  "--", *excludes, limit=128000)
    require(len(ignored) <= 128000, "dirty")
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
        require(parent.resolve() == parent and staging.resolve() == staging)
        resume = item["allowMissing"]
        if resume and not parent.exists() and not staging.exists():
            continue
        parent = space(space_id)
        members = {row["repo"]: row for row in item["trees"]}
        live = {p.name for p in parent.iterdir()}
        staged = set()
        if staging.exists():
            require(resume)
            staged = {p.name for p in directory(staging).iterdir()}
        require(not live & staged and live | staged <= members.keys(), "dirty")
        trees = []
        for name, row in members.items():
            require(row["space"] == space_id)
            if resume and name not in live | staged:
                continue
            base, tree = removable_tree(row, data["caches"], staging if name in staged else parent)
            trees.append((row, base, tree))
        yield parent, staging, trees


def remove_worktrees(data):
    plan = list(removal_plan(data))
    if data["checkOnly"]:
        return True

    # Move each checkout with Git so the administrative backlink stays
    # valid. A crash between moves leaves a deterministic path for retry.
    # Do not unlink anything until every isolated checkout passes again.
    parked = []
    try:
        for parent, staging, trees in plan:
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
        for parent, staging, trees in plan:
            require(not any(parent.iterdir()), "dirty")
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
            git(saved, "update-ref", "--no-deref", "HEAD", commit(saved))
        for parent, staging, trees in plan:
            staging.rmdir()
            parent.rmdir()
    except Exception:
        # Never overwrite a concurrently recreated path. If a move back
        # fails, leave the worktree in .removing for recovery or retry.
        for _, base, target, original in reversed(parked):
            if target.is_dir() and not target.is_symlink() and not os.path.lexists(original):
                git(base, "worktree", "move", "--", str(target), str(original), allow_failure=True)
        raise
    return True
