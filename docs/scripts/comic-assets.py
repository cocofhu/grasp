"""Pack, verify and restore the optional full-size images for the docs site."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import sys
import tempfile
import urllib.request
from urllib.parse import urlsplit
from zipfile import BadZipFile, ZipFile, ZipInfo


DOCS = Path(__file__).resolve().parents[1]
CACHE = DOCS / ".comic-assets"
ART = DOCS / "site/assets/comics"


def image_names():
    ids = []
    for chapter in sorted((DOCS / "comics/chapters").glob("*.json")):
        ids.extend(episode["id"] for episode in json.loads(chapter.read_text(encoding="utf-8"))["episodes"])
    return [f"{lang}/{episode}.webp" for lang in ("zh", "en") for episode in ids]


def sha256(stream):
    digest = hashlib.sha256()
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(block)
    return digest.hexdigest()


def verify(stream, expected):
    actual = sha256(stream)
    if actual != expected:
        raise ValueError(f"SHA-256 mismatch: expected {expected}, got {actual}")
    stream.seek(0)


def pack(source, output):
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as staging:
        archive = Path(staging) / "art.zip"
        with ZipFile(archive, "w") as bundle:
            for name in ["NOTICE.txt", *image_names()]:
                data = (source / name).read_bytes()
                if name.endswith(".webp") and (data[:4] != b"RIFF" or data[8:12] != b"WEBP"):
                    raise ValueError(f"Expected WebP artwork in {name}")
                # WebP is already compressed. Fixed ZIP metadata makes the release reproducible.
                info = ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
                info.create_system = 3
                info.external_attr = 0o100644 << 16
                bundle.writestr(info, data)
        with archive.open("rb") as stream:
            digest = sha256(stream)
        os.replace(archive, output)
    print(f"{digest}  {output}")


def fetch(manifest, cache, local):
    if local is None and cache.is_file():
        with cache.open("rb") as stream:
            if sha256(stream) == manifest["sha256"]:
                print(f"Using verified archive {cache}")
                return
    cache.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=cache.parent) as staging:
        archive = Path(staging) / "download"
        source = local.open("rb") if local else urllib.request.urlopen(manifest["url"], timeout=120)
        with source, archive.open("w+b") as dest:
            shutil.copyfileobj(source, dest, 1024 * 1024)
            dest.seek(0)
            verify(dest, manifest["sha256"])
        os.replace(archive, cache)
    print(f"Installed verified archive {cache}")


def extract(archive, expected, output):
    names = image_names()
    with archive.open("rb") as stream:
        verify(stream, expected)
        with ZipFile(stream) as bundle:
            if sorted(bundle.namelist()) != sorted(["NOTICE.txt", *names]):
                raise ValueError("Comic archive entries do not match the bilingual chapter directory")
            for lang in ("zh", "en"):
                (output / lang).mkdir(parents=True, exist_ok=True)
            # Extract only catalogued images. The site already ships the artwork notice.
            for name in names:
                with bundle.open(name) as src, (output / name).open("wb") as dest:
                    shutil.copyfileobj(src, dest)
    print(f"Restored {len(names)} comic images")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    actions = parser.add_subparsers(dest="action", required=True)
    make = actions.add_parser("pack", help="create a reproducible release ZIP from the two editions and NOTICE.txt")
    make.add_argument("output", type=Path)
    make.add_argument("--source", type=Path, default=ART)
    install = actions.add_parser("fetch", help="install the pinned release from GitHub or an existing ZIP")
    install.add_argument("archive", type=Path, nargs="?")
    unpack = actions.add_parser("extract", help="restore the verified archive into a build output directory")
    unpack.add_argument("output", type=Path)
    args = parser.parse_args()
    if args.action == "pack":
        pack(args.source, args.output)
        return
    manifest = json.loads((DOCS / "comics/assets.json").read_text(encoding="utf-8"))
    cache = CACHE / Path(urlsplit(manifest["url"]).path).name
    if args.action == "fetch":
        fetch(manifest, cache, args.archive)
    else:
        extract(cache, manifest["sha256"], args.output)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, BadZipFile) as error:
        sys.exit(f"Comic assets: {error}")
