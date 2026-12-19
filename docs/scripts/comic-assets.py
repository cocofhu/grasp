"""Pack and verify master artwork and the optional rendered comic editions."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import struct
import sys
import tempfile
import urllib.request
from urllib.parse import urlsplit
from zipfile import BadZipFile, ZipFile, ZipInfo


DOCS = Path(__file__).resolve().parents[1]
CACHE = DOCS / ".comic-assets"
ART = DOCS / "site/assets/comics"
EDITIONS = CACHE / "editions"


def episode_ids():
    ids = []
    for chapter in sorted((DOCS / "comics/chapters").glob("*.json")):
        ids.extend(episode["id"] for episode in json.loads(chapter.read_text(encoding="utf-8"))["episodes"])
    return ids


def image_names(ids):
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


def write_zip(output, entries):
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as staging:
        archive = Path(staging) / "art.zip"
        with ZipFile(archive, "w") as bundle:
            for name, data in entries:
                # PNG and WebP are already compressed. Keep ZIP metadata reproducible.
                info = ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
                info.create_system = 3
                info.external_attr = 0o100644 << 16
                bundle.writestr(info, data)
        with archive.open("rb") as stream:
            digest = sha256(stream)
        os.replace(archive, output)
    return digest


def pack(source, output):
    def entries():
        yield "NOTICE.txt", (ART / "NOTICE.txt").read_bytes()
        yield "editions.json", (source / "editions.json").read_bytes()
        for name in image_names(episode_ids()):
            data = (source / name).read_bytes()
            if data[:4] != b"RIFF" or data[8:12] != b"WEBP":
                raise ValueError(f"Expected WebP artwork in {name}")
            yield name, data

    digest = write_zip(output, entries())
    print(f"{digest}  {output}")


def verify_png(data, name):
    if (len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n" or data[12:16] != b"IHDR" or
            struct.unpack(">II", data[16:24]) != (1536, 1024)):
        raise ValueError(f"Expected a 1536×1024 PNG master for {name}")


def pack_source(source, output, url):
    images = {}

    def entries():
        yield "NOTICE.txt", (ART / "NOTICE.txt").read_bytes()
        for episode in episode_ids():
            data = (source / f"{episode}.png").read_bytes()
            verify_png(data, episode)
            images[episode] = hashlib.sha256(data).hexdigest()
            yield f"art/{episode}.png", data

    digest = write_zip(output, entries())
    print(json.dumps({"url": url, "sha256": digest, "images": images}, indent=2))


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
    ids = episode_ids()
    names = image_names(ids)
    with archive.open("rb") as stream:
        verify(stream, expected)
        with ZipFile(stream) as bundle:
            entries = sorted(bundle.namelist())
            metadata = ["NOTICE.txt", "editions.json"]
            if entries != sorted([*metadata, *names]):
                # A pinned release may include archived comics. Verify the full
                # source catalog, but install only the published chapters.
                source = DOCS / "comics/source.json"
                catalog = json.loads(source.read_text(encoding="utf-8"))["images"] if source.exists() else {}
                if not set(ids) <= catalog.keys() or entries != sorted([*metadata, *image_names(catalog)]):
                    raise ValueError("Comic archive entries do not match the bilingual chapter directory")
            for lang in ("zh", "en"):
                (output / lang).mkdir(parents=True, exist_ok=True)
            for name in names:
                with bundle.open(name) as src, (output / name).open("wb") as dest:
                    shutil.copyfileobj(src, dest)
            # Commit the index only when all of its images are ready.
            with tempfile.TemporaryDirectory(dir=output) as staging:
                index = Path(staging) / "editions.json"
                index.write_bytes(bundle.read(index.name))
                os.replace(index, output / index.name)
    print(f"Restored {len(names)} comic images")


def extract_source(archive, manifest, output, requested):
    images = manifest["images"]
    if not set(requested) <= set(episode_ids()) <= images.keys():
        raise ValueError("Source manifest or requested IDs do not match the catalog")
    with archive.open("rb") as stream:
        verify(stream, manifest["sha256"])
        with ZipFile(stream) as bundle:
            names = ["NOTICE.txt", *(f"art/{episode}.png" for episode in images)]
            if sorted(bundle.namelist()) != sorted(names):
                raise ValueError("Source archive entries do not match the catalog")
            art = output / "art"
            art.mkdir(parents=True, exist_ok=True)
            for episode in requested:
                data = bundle.read(f"art/{episode}.png")
                verify_png(data, episode)
                if hashlib.sha256(data).hexdigest() != images[episode]:
                    raise ValueError(f"Master image checksum mismatch for {episode}")
                (art / f"{episode}.png").write_bytes(data)
    print(f"Restored {len(requested)} comic masters")


def asset_manifest(name):
    data = json.loads((DOCS / f"comics/{name}.json").read_text(encoding="utf-8"))
    return data, CACHE / Path(urlsplit(data["url"]).path).name


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    actions = parser.add_subparsers(dest="action", required=True)
    make = actions.add_parser("pack", help="pack the rendered WebPs and crop coordinates")
    make.add_argument("output", type=Path)
    make.add_argument("--source", type=Path, default=EDITIONS)
    masters = actions.add_parser("pack-source", help="pack PNG masters and print their release manifest")
    masters.add_argument("output", type=Path)
    masters.add_argument("--source", type=Path, required=True)
    masters.add_argument("--url", required=True)
    for name in ("fetch", "fetch-source"):
        install = actions.add_parser(name, help="install the pinned release from GitHub or an existing ZIP")
        install.add_argument("archive", type=Path, nargs="?")
    unpack = actions.add_parser("extract", help="restore the verified rendered archive")
    unpack.add_argument("output", type=Path)
    unpack_source = actions.add_parser("extract-source", help="restore selected verified masters for rendering")
    unpack_source.add_argument("output", type=Path)
    unpack_source.add_argument("ids", nargs="+")
    args = parser.parse_args()
    if args.action == "pack":
        pack(args.source, args.output)
        return
    if args.action == "pack-source":
        pack_source(args.source, args.output, args.url)
        return
    if args.action in ("fetch-source", "extract-source"):
        source, cache = asset_manifest("source")
        if args.action == "fetch-source":
            fetch(source, cache, args.archive)
        else:
            extract_source(cache, source, args.output, args.ids)
        return
    assets, cache = asset_manifest("assets")
    if args.action == "fetch":
        fetch(assets, cache, args.archive)
        if not (EDITIONS / "editions.json").is_file():
            extract(cache, assets["sha256"], EDITIONS)
    else:
        extract(cache, assets["sha256"], args.output)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, BadZipFile) as error:
        sys.exit(f"Comic assets: {error}")
