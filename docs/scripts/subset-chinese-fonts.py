#!/usr/bin/env python3
"""Rebuild the Chinese font subsets from the characters in public/.

Run `npm run build` first, then:
  python3 scripts/subset-chinese-fonts.py path/to/IBMPlexSansSC-Regular.woff2

The source font comes from the @ibm/plex-sans-sc npm package
(fonts/complete/woff2/hinted/IBMPlexSansSC-Regular.woff2); the homepage
headings use IBMPlexSansSC-SemiBold.woff2 from the same folder. The OFL reserves
the name "Plex", so the subsets are renamed. Requires fonttools and brotli.
"""
import sys
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont

DOCS = Path(__file__).resolve().parent.parent
PUBLIC = DOCS / "public"
FONTS = DOCS / "site" / "assets" / "fonts"
# Keep in sync with the unicode-range of both faces in site/css/tokens.css.
RANGES = [(0x3000, 0x303F), (0x3400, 0x9FFF), (0xFF00, 0xFFEF)]
HOME = [PUBLIC / "index.html", PUBLIC / "en" / "index.html"]


def chinese(files):
    found = set()
    for file in files:
        found.update(ord(c) for c in file.read_text(encoding="utf-8") if any(lo <= ord(c) <= hi for lo, hi in RANGES))
    return found


def write(source, codepoints, family, target):
    font = TTFont(source)
    options = subset.Options()
    options.hinting = False
    options.name_IDs = [0, 1, 2, 3, 4, 5, 6]
    options.flavor = "woff2"
    subsetter = subset.Subsetter(options)
    subsetter.populate(unicodes=codepoints)
    subsetter.subset(font)
    postscript = family.replace(" ", "") + "-Regular"
    names = font["name"]
    for name_id, value in ((1, family), (2, "Regular"), (3, postscript), (4, family + " Regular"), (6, postscript)):
        names.setName(value, name_id, 3, 1, 0x409)
    names.names = [record for record in names.names if record.platformID == 3]
    font.save(target)
    print(f"{target.name}: {len(codepoints)} characters, {target.stat().st_size} bytes")


def main():
    if len(sys.argv) != 2 or not PUBLIC.is_dir():
        sys.exit(__doc__)
    source = sys.argv[1]
    every = [p for p in PUBLIC.rglob("*") if p.suffix in (".html", ".json", ".js")]
    home = chinese(HOME + [p for p in every if p.suffix == ".js"])
    docs = chinese(every) - home
    missing = (home | docs) - set(TTFont(source).getBestCmap())
    if missing:
        sys.exit("Source font lacks: " + "".join(sorted(map(chr, missing))))
    write(source, home, "Grasp Chinese Text", FONTS / "grasp-hans-text.woff2")
    write(source, docs, "Grasp Chinese Docs", FONTS / "grasp-hans-docs.woff2")
    write(source.replace("-Regular.", "-SemiBold."), home, "Grasp Chinese Display", FONTS / "grasp-hans-display.woff2")


if __name__ == "__main__":
    main()
