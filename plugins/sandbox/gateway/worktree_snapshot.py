"""Copy one complete task at the source HEAD, including its live index and working files."""

import stat


def file_state(path, root):
    mode = path.lstat().st_mode
    if stat.S_ISLNK(mode):
        link = os.readlink(path)
        require(not os.path.isabs(link) and path.resolve().is_relative_to(root))
        return mode, link
    if stat.S_ISDIR(mode):
        return mode, None
    require(stat.S_ISREG(mode))
    digest = hashlib.sha256()
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as file:
        require(stat.S_ISREG(os.fstat(file.fileno()).st_mode))
        for chunk in iter(lambda: file.read(1024 * 1024), b""):
            digest.update(chunk)
    return mode, digest.digest()


def ordinary_files(source, repos):
    files = {}

    def visit(directory):
        for path in sorted(directory.iterdir()):
            if directory == source and path.name in repos:
                continue
            if source == ROOT and directory == ROOT and path.name == SPACES:
                continue
            require(path.name != ".git")
            entry = file_state(path, source)
            files[path.relative_to(source)] = entry
            if stat.S_ISDIR(entry[0]):
                visit(path)

    visit(source)
    return files


def intent_paths(source, limit):
    # A real staged empty file has the same index object as an intent entry.
    # Hiding intent entries removes additions and exposes deletions when
    # a tracked file was removed from the index and added back with -N.
    def changes(visibility):
        data = git(source, "diff", "--cached", "--no-ext-diff", "--no-textconv",
                   "--no-renames", "--diff-filter=AD", "--name-status", "-z", visibility, limit=limit)
        require(len(data) <= limit)
        fields = iter(data.split(b"\0"))
        return {(status, name) for status, name in zip(fields, fields)}
    visible = changes("--ita-visible-in-index")
    hidden = changes("--ita-invisible-in-index")
    paths = {name for status, name in visible - hidden if status == b"A"}
    paths.update(name for status, name in hidden - visible if status == b"D")
    return b"".join(name + b"\0" for name in sorted(paths))


def repo_files(source):
    # No source-side add, stash, write-tree or index refresh. The staged
    # objects are available in the common Git directory of the worktrees.
    limit = 64 * 1024 * 1024
    index = git(source, "ls-files", "--stage", "-z", limit=limit)
    listed = git(source, "ls-files", "--cached", "--others", "--exclude-standard", "-z", limit=limit)
    require(max(len(listed), len(index)) <= limit and not sparse_checkout(source))
    for record in index.split(b"\0"):
        if record:
            require(record.split(b"\t", 1)[0].endswith(b" 0") and not record.startswith(b"160000 "))
    files = {}
    for name in listed.split(b"\0"):
        if not name:
            continue
        rel = Path(os.fsdecode(name))
        require(not rel.is_absolute() and not {".git", ".."}.intersection(rel.parts))
        path = source / rel
        # Replaced directories may now be symlinks or ordinary files.
        if path.parent.resolve() != path.parent or not os.path.lexists(path):
            continue
        entry = file_state(path, source)
        if stat.S_ISDIR(entry[0]):
            # Git lists an untracked embedded repository as one directory,
            # without enumerating any of the drafts inside it.
            if name.endswith(b"/") or os.path.lexists(path / ".git"):
                raise NestedRepository(source.name / rel)
        else:
            files[rel] = entry
    # The stage listing omits per-entry flags. Manual skip-worktree
    # entries also occur outside sparse checkouts, including absent paths.
    marked = git(source, "ls-files", "-v", "-z", limit=limit).split(b"\0")
    flags = tuple(b"".join(item[2:] + b"\0" for item in marked if item and flag(item[:1]))
                  for flag in (lambda tag: tag.upper() == b"S", bytes.islower))
    return commit(source), index, intent_paths(source, limit), flags, files


def restore_intent(tree, index, intent):
    # Git needs working files to create intent entries. Use the staged
    # modes in an empty temporary worktree even for deleted or edited paths.
    paths = set(intent.split(b"\0"))
    with tempfile.TemporaryDirectory(dir=tree.parent) as tmp:
        for record in index.split(b"\0"):
            if not record:
                continue
            meta, name = record.split(b"\t", 1)
            if name not in paths:
                continue
            path = Path(tmp) / os.fsdecode(name)
            path.parent.mkdir(parents=True, exist_ok=True)
            if meta.startswith(b"120000 "):
                path.symlink_to(".")
            else:
                path.touch(mode=0o755 if meta.startswith(b"100755 ") else 0o644)
        git(tree, "update-index", "--force-remove", "-z", "--stdin", payload=intent)
        git(tree, "--work-tree=" + tmp, "--literal-pathspecs", "add", "-f", "-N",
            "--pathspec-from-file=-", "--pathspec-file-nul", payload=intent)


def copy_entries(source, dest, entries):
    for rel, state in entries.items():
        old, new = source / rel, dest / rel
        require(old.parent.resolve() == old.parent and new.parent.resolve() == new.parent)
        new.parent.mkdir(parents=True, exist_ok=True)
        mode, value = state
        if stat.S_ISLNK(mode):
            new.symlink_to(value)
        elif stat.S_ISDIR(mode):
            new.mkdir(mode=0o700)
        else:
            with os.fdopen(os.open(old, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as src:
                require(stat.S_ISREG(os.fstat(src.fileno()).st_mode))
                with new.open("xb") as out:
                    shutil.copyfileobj(src, out)
            new.chmod(stat.S_IMODE(mode) & 0o777)
            require(file_state(new, dest) == state, "snapshotChanged")

    # Apply directory permissions last, so read-only trees can be copied.
    for rel, (mode, _) in reversed(entries.items()):
        if stat.S_ISDIR(mode):
            (dest / rel).chmod(stat.S_IMODE(mode) & 0o777)


def snapshot_digest(snapshot, plain, states, *, legacy=False):
    # An isolated copy starts at the source HEAD. Its receipt must not
    # depend on a later edit to the repository's default clone branch.
    if not legacy:
        snapshot = dict(snapshot, members=[dict(member, defaultBranch="") for member in snapshot["members"]])
    digest = hashlib.sha256(json.dumps(snapshot, sort_keys=True).encode())

    def add_files(entries):
        for path, (mode, value) in sorted(entries.items()):
            content = value.hex() if isinstance(value, bytes) else value
            digest.update(json.dumps([str(path), mode, content]).encode())

    add_files(plain)
    for head, index, intent, flags, entries in states:
        digest.update(json.dumps([head, hashlib.sha256(index).hexdigest(), hashlib.sha256(intent).hexdigest()]).encode())
        if any(flags):
            digest.update(json.dumps([hashlib.sha256(paths).hexdigest() for paths in flags]).encode())
        add_files(entries)
    return ("" if legacy else "v2:") + digest.hexdigest()


def snapshot_workspace(row):
    snapshot = row["snapshot"]
    members = snapshot["members"]
    require(UUID.fullmatch(row["space"]) and snapshot["source"] != row["space"])
    parent = directory(ROOT / SPACES, True)
    target = parent / row["space"]
    receipt = directory(parent / ".snapshots", True) / row["space"]
    names = {repo_path(member).name for member in members}
    require(len(names) == len(members) and all(member["space"] == row["space"] for member in members))
    if os.path.lexists(target):
        # Only a previously published batch can be reused after loss of
        # the SSH response. A partially checked out directory is never ready.
        directory(target)
        require(receipt.is_file() and not receipt.is_symlink())
        results = [checkout_receipt(member, repair=True) for member in members]
        require(all(result.get("base") for result in results))
        plain = ordinary_files(target, names)
        states = [repo_files(target / member["repo"]) for member in members]
        with os.fdopen(os.open(receipt, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "r") as stamp:
            # Unversioned receipts bound the full checkout input. Verify
            # those exactly as written, including the original default.
            saved = stamp.read(68)
            require(saved == snapshot_digest(snapshot, plain, states, legacy=len(saved) == 64))
        return results
    require(not row.get("verifyOnly"))
    source = space(snapshot["source"])
    roots = []
    for member in members:
        base = base_repo(member)
        origin = linked(base, member["from"]) if member["from"] else base
        require(origin.parent == source)
        roots.append((base, origin))
    if source == ROOT:
        # Other tasks can introduce new bases after the default workspace
        # was created. Exclude only validated project clones.
        for name, url in row.get("baseURLs", {}).items():
            if name not in names:
                base = {"repo": name, "url": url}
                path = repo_path(base)
                if not path.is_symlink() and os.path.lexists(path / ".git"):
                    names.add(base_repo(base, path).name)
        for tree in row.get("retainedBases", []):
            if tree["repo"] not in names and validate_retained(tree, repair=False):
                names.add(tree["repo"])
    plain = ordinary_files(source, names)
    states = [repo_files(origin) for _, origin in roots]
    results, prepared = [], []
    with tempfile.TemporaryDirectory(dir=parent) as tmp:
        stage = directory(Path(tmp) / "copy", True)
        try:
            copy_entries(source, stage, plain)
            for member, (base, origin), (head, index, intent, flags, entries) in zip(members, roots, states):
                tree = stage / origin.name
                result = dict(space=row["space"], requestedBranch=member["branch"],
                              ref=member["ref"], base=head, skipped=[], truncated=False)
                meta = add_worktree(base, tree, head, member, result)
                prepared.append((base, tree, meta, result))
                # This is a private, freshly created checkout. Rebuild its
                # working files separately from its index to preserve both.
                for child in tree.iterdir():
                    if child.name != ".git":
                        if child.is_symlink() or not child.is_dir():
                            child.unlink()
                        else:
                            shutil.rmtree(child)
                git(tree, "read-tree", "--empty")
                if index:
                    git(tree, "update-index", "-z", "--index-info", payload=index)
                if intent:
                    restore_intent(tree, index, intent)
                copy_entries(origin, tree, entries)
                for option, paths in zip(("--skip-worktree", "--assume-unchanged"), flags):
                    if paths:
                        git(tree, "update-index", option, "-z", "--stdin", payload=paths)
                if intent or any(flags):
                    require(repo_files(tree) == (head, index, intent, flags, entries), "snapshotChanged")
                results.append(result)
            for (_, origin), state in zip(roots, states):
                require(repo_files(origin) == state, "snapshotChanged")
            require(ordinary_files(source, names) == plain, "snapshotChanged")
            with reserve_directory(target):
                stamp = stage.parent / "receipt"
                stamp.write_text(snapshot_digest(snapshot, plain, states))
                os.replace(stamp, receipt)
                for _, tree, meta, _ in prepared:
                    replace_link(meta / "gitdir", str(target / tree.name / ".git"))
                os.replace(stage, target)
            return results
        finally:
            # Work exclusively on unpublished staging directories. A
            # successful atomic rename leaves nothing here to roll back.
            for base, tree, meta, result in prepared:
                if tree.exists():
                    replace_link(meta / "gitdir", str(tree / ".git"))
                    git(tree, "reset", "--hard", result["base"], allow_failure=True)
                    git(tree, "clean", "-fdx", allow_failure=True)
                    discard_staging(base, tree, result["branch"], result["base"])
