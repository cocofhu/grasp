#!/usr/bin/env python3
"""Exercise the sandbox cleanup command against real detached Git worktrees."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "sandbox/scripts/retained-worktrees.py"
SPACE = "98199168-074e-43c8-a8e2-e0e32afdab09"


class RetainedWorktreesTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve() / "project with spaces"
        self.root.mkdir()
        self.env = {"HOME": tmp.name, "PATH": os.environ["PATH"], "WORKSPACE_DIR": str(self.root)}
        self.saved = self.root / ".grasp-spaces" / ".retained" / SPACE
        self.source = self.root.with_name("source")
        self.source.mkdir()
        self.base = self.source / "web"
        self.tree = self.checkout("web")
        self.meta = Path(self.git(self.tree, "rev-parse", "--git-dir"))
        self.remove = ["--remove", SPACE, "web"]

    def git(self, cwd, *args):
        return subprocess.check_output(["git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                                        *args], cwd=cwd, env=self.env, text=True).strip()

    def checkout(self, name):
        base = self.source / name
        self.git(self.source, "init", "-q", "-b", "main", name)
        (base / "tracked").write_text("original")
        (base / ".gitignore").write_text(".env\nignored/\n")
        self.git(base, "add", ".")
        self.git(base, "commit", "-qm", "base")
        active = self.root / ".grasp-spaces" / SPACE / name
        self.git(base, "worktree", "add", "-q", "-b", "feature", active)
        meta = Path(self.git(active, "rev-parse", "--git-dir"))
        (meta / "grasp.json").write_text(json.dumps({"space": SPACE, "branch": "feature"}))
        self.saved.mkdir(parents=True, exist_ok=True)
        retained = self.saved / name
        self.git(base, "worktree", "move", "--", active, retained)
        self.git(retained, "update-ref", "--no-deref", "HEAD", "HEAD")
        return retained

    def invoke(self, *args, confirm=SPACE):
        return subprocess.run([sys.executable, SCRIPT, *args], input=confirm + "\n", text=True,
                              env=self.env, capture_output=True, timeout=10)

    def reject(self, *args, confirm=SPACE):
        result = self.invoke(*(args or self.remove), confirm=confirm)
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertTrue(self.tree.is_dir())

    def test_default_preview_and_explicit_removal_leave_branches_and_siblings_alone(self):
        sibling = self.checkout("api")
        before = self.git(self.base, "show-ref", "--heads")
        preview = self.invoke()
        self.assertEqual(preview.returncode, 0, preview.stderr)
        self.assertIn(f" bytes\t{self.tree}", preview.stdout)
        self.assertIn(f" bytes\t{sibling}", preview.stdout)
        self.reject(confirm=SPACE[:8])
        self.reject(confirm="")
        result = self.invoke(*self.remove)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.tree.exists())
        self.assertFalse(self.meta.exists())
        self.assertNotIn(str(self.tree), self.git(self.base, "worktree", "list", "--porcelain"))
        self.assertEqual(self.git(self.base, "show-ref", "--heads"), before)
        self.assertEqual((sibling / "tracked").read_text(), "original")

    def test_rejects_traversal_symlinks_and_unregistered_checkouts(self):
        self.reject("--remove", SPACE, "../web")
        self.reject("--remove", SPACE + "/..", "web")
        (self.saved / "alias").symlink_to(self.tree)
        self.reject("--remove", SPACE, "alias")
        link = self.tree / ".git"
        original = self.root / "link"
        link.rename(original)
        self.reject()
        link.symlink_to(original)
        self.reject()
        link.unlink()
        original.rename(link)
        (self.meta / "gitdir").write_text(str(self.base / ".git"))
        self.reject()
        (self.meta / "gitdir").write_text(str(link))
        (self.meta / "grasp.json").unlink()
        self.reject()

    def test_preserves_dirty_untracked_ignored_and_hidden_index_changes(self):
        for rel in (".env", "ignored/local", "untracked"):
            with self.subTest(path=rel):
                path = self.tree / rel
                path.parent.mkdir(exist_ok=True)
                path.write_text("private")
                self.reject()
                self.assertEqual(path.read_text(), "private")
                path.unlink()
        tracked = self.tree / "tracked"
        tracked.write_text("edit")
        self.reject()
        self.git(self.tree, "update-index", "--assume-unchanged", "tracked")
        self.reject()
        self.git(self.tree, "update-index", "--no-assume-unchanged", "tracked")
        self.git(self.tree, "add", "tracked")
        self.reject()
        self.assertEqual(tracked.read_text(), "edit")

    def test_preserves_locked_attached_and_unreachable_commits(self):
        self.git(self.base, "worktree", "lock", self.tree)
        self.reject()
        self.git(self.base, "worktree", "unlock", self.tree)
        self.git(self.tree, "symbolic-ref", "HEAD", "refs/heads/feature")
        self.reject()
        self.git(self.tree, "checkout", "--detach", "-q")
        self.git(self.tree, "commit", "--allow-empty", "-qm", "detached work")
        self.reject()
        self.assertEqual(self.git(self.tree, "log", "-1", "--format=%s"), "detached work")

    def test_rechecks_ignored_file_created_during_confirmation(self):
        with subprocess.Popen([sys.executable, SCRIPT, *self.remove], env=self.env, text=True,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
            self.assertIn(str(self.tree), proc.stdout.readline())
            self.assertIn("Stop all writers", proc.stdout.readline())
            (self.tree / ".env").write_text("late write")
            _, err = proc.communicate(SPACE + "\n", timeout=10)
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("ignored files", err)
            self.assertEqual((self.tree / ".env").read_text(), "late write")


if __name__ == "__main__":
    unittest.main()
