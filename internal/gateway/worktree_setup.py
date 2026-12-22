# Included before worktree.py in the guest. Copy only regular ignored files
# through directory handles. A worktree can be edited while setup is running.

from contextlib import contextmanager


# Cover all names accepted by the previous 120,000-character bound,
# including four-byte UTF-8 characters and each path's NUL separator.
INCLUDE_PATH_BYTES = 512 * 1024


@contextmanager
def _include_parent(root, parts, *, create=False):
    parent = os.dup(root)
    try:
        for name in parts[:-1]:
            if create:
                try:
                    os.mkdir(name, 0o700, dir_fd=parent)
                except FileExistsError:
                    pass
            child = os.open(name, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
            os.close(parent)
            parent = child
        yield parent
    finally:
        os.close(parent)


def _publish_include(root, parts, data):
    import secrets
    with _include_parent(root, parts, create=True) as parent:
        tmp = ".grasp-include-" + secrets.token_hex(16)
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                     0o600, dir_fd=parent)
        try:
            with os.fdopen(fd, "wb") as writer:
                writer.write(data)
            # Link only after close succeeds. Never replace a user's file,
            # even one created while we were writing.
            try:
                os.link(tmp, parts[-1], src_dir_fd=parent, dst_dir_fd=parent,
                        follow_symlinks=False)
            except FileExistsError:
                return False
            return True
        finally:
            os.unlink(tmp, dir_fd=parent)


def _read_include(root, parts, limit):
    import stat
    with _include_parent(root, parts) as parent:
        fd = os.open(parts[-1], os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=parent)
    with os.fdopen(fd, "rb") as reader:
        require(stat.S_ISREG(os.fstat(reader.fileno()).st_mode))
        return reader.read(limit + 1)


def _copy_includes(src, dst, paths, verify):
    # Read the entire bounded set before creating any destination. Existing
    # files count toward the same limit on every retry. Writing the bytes we
    # checked also avoids reopening a source that may have changed meanwhile.
    budget = 32 * 1024 * 1024
    copies = []
    for rel in sorted(paths):
        parts = rel.split("/")
        data = _read_include(src, parts, budget)
        require(len(data) <= budget)
        budget -= len(data)
        if verify:
            require(_read_include(dst, parts, len(data)) == data, "dirty")
        else:
            copies.append((parts, data))
    if verify:
        return len(paths)
    return sum(_publish_include(dst, parts, data) for parts, data in copies)


def included_files(base, tree):
    import stat
    rules = base / ".worktreeinclude"
    if not rules.exists():
        return set()
    require(not rules.is_symlink() and rules.is_file())
    with os.fdopen(os.open(rules, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW), "rb") as inp:
        require(stat.S_ISREG(os.fstat(inp.fileno()).st_mode))
        raw = inp.read(65537)
        require(len(raw) <= 65536)
    entries = [s.strip().rstrip("/") for s in raw.decode("utf-8").splitlines()
               if s.strip() and not s.lstrip().startswith("#")]
    # Expand only explicitly named, ignored paths. Never scan unrelated trees
    # for wildcards, follow symlinks, or export Git administration data.
    require(len(entries) <= 256)
    visited = set()

    def collect(rel):
        if rel in visited:
            return
        require(len(visited) < 4096)
        visited.add(rel)
        parts = rel.split("/")
        require(len(parts) <= 48 and all(p not in ("", ".", "..", ".git") for p in parts))
        require("\\" not in rel and "\x00" not in rel and not rel.startswith("!"))
        path = base / rel
        require(path.resolve() == path)
        if not path.exists():
            return
        if path.is_dir():
            for entry in path.iterdir():
                require(len(files) < 1024)
                collect(rel + "/" + entry.name)
        elif path.is_file():
            files.add(rel)
        else:
            raise Failure("unsafeDirectory")
    files = set()
    for entry in set(entries):
        require(not any(c in entry for c in "*?["))
        collect(entry)
    if not files:
        return set()
    # Files must be ignored on BOTH sides, including when the two checkouts
    # have different tracked files or .gitignore rules.
    paths = b"".join(os.fsencode(f) + b"\0" for f in files)
    require(len(files) <= 1024 and len(paths) <= INCLUDE_PATH_BYTES)
    def ignored(root):
        result = subprocess.run(["git", "-c", "core.fsmonitor=false", "check-ignore",
                                 "--stdin", "-z"], cwd=root, env=GIT_ENV,
                                input=paths,
                                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=20)
        require(result.returncode in (0, 1))
        return {os.fsdecode(p) for p in result.stdout.split(b"\0") if p}
    return files & ignored(base) & ignored(tree)


def process_includes(base, tree, verify_paths=None):
    # Verification reuses the same ignore rules, bounds and no-follow
    # traversal as setup. It never creates a directory or writes a file.
    accepted = included_files(base, tree)
    if verify_paths is not None:
        require(verify_paths <= accepted, "dirty")
        accepted = verify_paths
    if not accepted:
        return {}
    src = os.open(base, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        dst = os.open(tree, os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            count = _copy_includes(src, dst, accepted, verify_paths is not None)
        finally:
            os.close(dst)
    finally:
        os.close(src)
    return dict(copied=count)


def inspect_setup(row):
    return _locked_setup(row)


def run_setup(row):
    require(0 < len(row["script"]) <= 8192)
    return _locked_setup(row, row["script"])


@contextmanager
def _setup_lock(tree):
    # Setup and removal share the same directory inode across Git moves.
    fd = os.open(tree, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            yield None
            return
        # A removal could have moved the tree between open and flock.
        require(os.path.samestat(os.fstat(fd), tree.lstat()))
        yield fd
    finally:
        os.close(fd)


def _locked_setup(row, script=None):
    require(row["space"])
    base = base_repo(row)
    tree = linked(base, row)
    # The guest may outlive both the SSH session and the controller's lease.
    # Pass the same open file description to Bash so even killing Python
    # keeps the checkout locked.
    with _setup_lock(tree) as fd:
        if fd is None:
            return dict(failed=True, log="Setup is still running in this worktree. Retry after it finishes.")
        if script is None:
            return process_includes(base, tree)
        result = _run_setup_command(base, tree, script, fd)
        # Bash has exited. A detached child can still hold a copy of the
        # descriptor, so closing our copy alone would block future retries.
        fcntl.flock(fd, fcntl.LOCK_UN)
        return result


def _run_setup_command(base, tree, script, lock_fd):
    import signal
    # Neither checkout paths nor the command are interpolated into a shell wrapper.
    env = {**GIT_ENV, "GRASP_REPO_ROOT": str(base), "GRASP_WORKTREE_ROOT": str(tree)}
    # Keep only a short tail. Unbounded install logs must not fill the guest
    # disk or an HTTP response. Apply one wall-clock limit even on silent jobs.
    import selectors
    import time
    with subprocess.Popen(["bash", "-e", "-o", "pipefail", "-c", script],
                          cwd=tree, env=env, stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                          pass_fds=(lock_fd,), start_new_session=True) as proc, selectors.DefaultSelector() as reader:
        reader.register(proc.stdout, selectors.EVENT_READ)
        deadline = time.monotonic() + 240
        data = b""
        try:
            while True:
                remaining = deadline - time.monotonic()
                if remaining <= 0 or not reader.select(remaining):
                    raise subprocess.TimeoutExpired("setup", 240)
                block = os.read(proc.stdout.fileno(), 65536)
                if not block:
                    break
                data = (data + block)[-4096:]
            status = proc.wait(timeout=max(0, deadline - time.monotonic()))
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            return dict(failed=True, log="Setup timed out.")
        if status:
            data += ("\nExit code " + str(status)).encode()
        log = data[-4096:].decode("utf-8", "replace").replace("\x00", "")
        return dict(failed=status != 0, log=log)
