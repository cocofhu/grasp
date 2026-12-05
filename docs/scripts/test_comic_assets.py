"""Check the release-archive commands using a tiny offline catalog."""

import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from zipfile import ZipFile


DOCS = Path(__file__).resolve().parents[1]


class ComicAssetsTest(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name)
        self.script = self.root / "scripts/comic-assets.py"
        self.script.parent.mkdir()
        shutil.copy2(DOCS / "scripts/comic-assets.py", self.script)
        chapters = self.root / "comics/chapters"
        chapters.mkdir(parents=True)
        (chapters / "01.json").write_text('{"episodes":[{"id":"001"}]}', encoding="utf-8")
        self.source = self.root / "site/assets/comics"
        for lang, name in (("zh", "workflow-gate"), ("en", "pr-approval")):
            (self.source / lang).mkdir(parents=True)
            shutil.copyfile(DOCS / f"site/assets/comics/{name}.webp", self.source / lang / "001.webp")
        (self.source / "NOTICE.txt").write_text("Source notice\n", encoding="utf-8")
        self.archive = self.root / "release.zip"
        self.command("pack", self.archive)
        self.pin_archive()
        self.cache = self.root / ".comic-assets/release.zip"

    def command(self, *args, ok=True):
        result = subprocess.run([sys.executable, self.script, *args], capture_output=True, text=True)
        if ok:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
        return result

    def pin_archive(self):
        data = {"url": self.archive.as_uri(), "sha256": hashlib.sha256(self.archive.read_bytes()).hexdigest()}
        (self.root / "comics/assets.json").write_text(json.dumps(data), encoding="utf-8")

    def test_reproducible_pack_and_offline_restore(self):
        second = self.root / "second.zip"
        self.command("pack", second)
        self.assertEqual(second.read_bytes(), self.archive.read_bytes())
        self.command("fetch")
        self.archive.unlink()
        self.command("fetch")  # warm cache, offline
        out = self.root / "build"
        self.command("extract", out)
        for name in ("zh/001.webp", "en/001.webp"):
            self.assertEqual((out / name).read_bytes(), (self.source / name).read_bytes())

    def test_bad_replacement_preserves_verified_cache(self):
        self.command("fetch", self.archive)
        bad = self.root / "wrong.zip"
        bad.write_bytes(b"incomplete download")
        self.assertIn("SHA-256 mismatch", self.command("fetch", bad, ok=False).stderr)
        self.assertEqual(self.cache.read_bytes(), self.archive.read_bytes())
        self.cache.write_bytes(b"damaged cache")
        self.assertIn("SHA-256 mismatch", self.command("extract", self.root / "build", ok=False).stderr)
        self.command("fetch")
        self.assertEqual(self.cache.read_bytes(), self.archive.read_bytes())

    def test_incomplete_catalog_is_rejected_even_if_pinned(self):
        with ZipFile(self.archive, "w") as bundle:
            bundle.write(self.source / "zh/001.webp", "zh/001.webp")
        self.pin_archive()
        self.command("fetch")
        out = self.root / "build"
        self.assertIn("entries do not match", self.command("extract", out, ok=False).stderr)
        self.assertFalse(out.exists())


if __name__ == "__main__":
    unittest.main()
