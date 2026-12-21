#!/usr/bin/env bash
# Read the workspace root and dependency directory names as separate arguments.
set -euo pipefail
cd -- "$1"
shift

# tar's --exclude also matches regular files, including loose Git refs. Walk
# without following links and give tar the exact list so it cannot descend
# into pruned directories. Preserve the entire Git administration directory.
exclude=(-false)
for name in "$@"; do
    exclude+=(-o -name "$name")
done
# A clone or linked worktree can itself have a cache name. Keep the
# checkout and continue pruning dependencies inside it.
find . -type d \( "${exclude[@]}" \) ! -path '*/.git/*' \
    ! -exec test -e '{}/.git' \; -prune -o -print0 |
    tar -czf - --no-recursion --null --files-from=-
