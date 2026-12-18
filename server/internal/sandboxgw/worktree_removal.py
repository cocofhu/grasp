def removable_tree(row, caches):
    base = base_repo(row)
    tree = linked(base, row)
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


def remove_worktrees(data):
    require(data["spaces"])
    trees = []
    directories = []
    for item in data["spaces"]:
        space_id = item["space"]
        require(UUID.fullmatch(space_id))
        parent = ROOT / SPACES / space_id
        require(parent.resolve() == parent)
        if item["allowMissing"] and not parent.exists():
            continue
        directories.append(space(space_id))
        members = {row["repo"]: row for row in item["trees"]}
        remaining = {p.name for p in parent.iterdir()}
        require(remaining <= members.keys(), "dirty")
        for name, row in members.items():
            require(row["space"] == space_id)
            if item["allowMissing"] and name not in remaining:
                continue
            trees.append(removable_tree(row, data["caches"]))

    if not data["checkOnly"]:
        for base, tree in trees:
            # Never use --force or delete a branch. Even commits that have not
            # been merged stay reachable through the original named ref.
            git(base, "worktree", "remove", "--", str(tree))
        for parent in directories:
            # A concurrent extra file must block cleanup instead of being lost.
            parent.rmdir()
    return True
