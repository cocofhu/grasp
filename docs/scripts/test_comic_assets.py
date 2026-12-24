"""Check the release-archive commands using a tiny offline catalog."""

import hashlib
import json
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
from zipfile import ZipFile
import zlib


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
        for lang, name in (("zh", "feature-085"), ("en", "feature-161")):
            (self.source / lang).mkdir(parents=True)
            shutil.copyfile(DOCS / f"site/assets/comics/{name}.webp", self.source / lang / "001.webp")
        (self.source / "NOTICE.txt").write_text("Source notice\n", encoding="utf-8")
        (self.source / "editions.json").write_text('{"zh":{},"en":{}}', encoding="utf-8")
        self.archive = self.root / "release.zip"
        self.command("pack", self.archive, "--source", self.source)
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
        self.command("pack", second, "--source", self.source)
        self.assertEqual(second.read_bytes(), self.archive.read_bytes())
        self.command("fetch")
        self.archive.unlink()
        self.command("fetch")  # warm cache, offline
        out = self.root / "build"
        self.command("extract", out)
        for name in ("zh/001.webp", "en/001.webp"):
            self.assertEqual((out / name).read_bytes(), (self.source / name).read_bytes())
        self.assertEqual((out / "editions.json").read_bytes(), (self.source / "editions.json").read_bytes())

    def test_install_only_published_episodes_from_pinned_catalog(self):
        catalog = {"images": {"001": "a", "002": "b"}}
        (self.root / "comics/source.json").write_text(json.dumps(catalog), encoding="utf-8")
        with ZipFile(self.archive, "a") as bundle:
            for lang in ("zh", "en"):
                bundle.write(self.source / lang / "001.webp", f"{lang}/002.webp")
        self.pin_archive()
        self.command("fetch")
        out = self.root / "build"
        self.command("extract", out)
        for lang in ("zh", "en"):
            self.assertTrue((out / lang / "001.webp").exists())
            self.assertFalse((out / lang / "002.webp").exists())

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
        self.assertIn("entries do not match", self.command("fetch", ok=False).stderr)
        out = self.root / "build"
        self.assertIn("entries do not match", self.command("extract", out, ok=False).stderr)
        self.assertFalse(out.exists())

    def test_source_pack_and_selected_master_restore(self):
        (self.root / "comics/chapters/01.json").write_text('{"episodes":[{"id":"001"},{"id":"002"}]}')
        masters = self.root / "masters"
        masters.mkdir()

        def chunk(kind, data):
            return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

        png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">2I5B", 1536, 1024, 8, 0, 0, 0, 0))
        png += chunk(b"IDAT", zlib.compress(bytes(1537 * 1024))) + chunk(b"IEND", b"")
        for episode in ("001", "002"):
            (masters / f"{episode}.png").write_bytes(png)
        archive = self.root / "source.zip"
        source = self.root / "comics/source.json"
        result = self.command("pack-source", archive, "--source", masters, "--url", archive.as_uri())
        source.write_text(result.stdout)
        self.command("fetch-source", archive)
        out = self.root / "staging"
        self.command("extract-source", out, "002")
        self.assertEqual([p.name for p in (out / "art").iterdir()], ["002.png"])
        self.assertEqual((out / "art/002.png").read_bytes(), png)

        manifest = json.loads(result.stdout)
        manifest["images"]["001"] = "0" * 64
        source.write_text(json.dumps(manifest))
        error = self.command("extract-source", out, "001", ok=False)
        self.assertIn("Master image checksum mismatch for 001", error.stderr)
        self.assertFalse((out / "art/001.png").exists())


if __name__ == "__main__":
    unittest.main()
