# Grasp project site

The bilingual Grasp homepage and help center build to static files in `public/` and are published by
`ci-docs` to [`cocofhu/approving-pages`](https://github.com/cocofhu/approving-pages)
(`https://www.approving-ai.com/`).

## Layout

| Path | Role |
|------|------|
| `site/` | Styles, browser scripts, images, and the Pages domain binding. Copied into `public/` |
| `scripts/home.mjs` | Shared homepage markup and localized copy |
| `comics/`, `scripts/comics.mjs` | Bilingual dialogue and titles, lettering rules, and pinned releases for the silent masters and rendered editions. The homepage illustrations and artwork notice live in `site/assets/comics/`. |
| `scripts/layout.mjs` | Header, page layouts, navigation, outline, and search dialog |
| `content/` | Help / guide Markdown (`*.md` with YAML front matter). Rendered into `public/` |
| `scripts/build.mjs` | Build HTML and search indexes, then verify local routes, anchors, and assets |
| `motion/` | Remotion sources for the help-center motion figures. `npm ci && npm run render` writes MP4s and WebP posters to `site/assets/help/video/`; a Markdown image pointing at an `.mp4` renders as a looping video |
| `reference/` | Localized descriptions for configuration tables. Keys and defaults come from the checked-in configuration references |
| `public/` | Build output (gitignored) |
| `agent/` | In-repo agent handbook ([`agent/README.md`](agent/README.md)). Not published to `public/` |
| `dev/` | In-repo notes and the development log ([`dev/devlog/`](dev/devlog/README.md), one file per entry). Not published to `public/` |

## Local commands

```bash
cd docs
npm ci --no-audit --no-fund
npm run build                 # BASE_PATH=/ (custom domain root)
BASE_PATH=/ npm run server    # local preview at http://localhost:4000
```

### Read comics locally

A normal clone contains the homepage illustrations and catalog. The navigation
builds with a setup note on readers that need artwork. To install the rendered
editions for local reading, use Node 24 and Python 3. This follows the same
steps that CI runs when it detects missing or changed translations.

```bash
cd docs
npm ci --no-audit --no-fund
npm run comics:fetch
if [ "$(node scripts/comic-editions.mjs pending)" != 0 ]; then
  npm run comics:fetch-source
  npm ci --prefix comics/lettering --no-audit --no-fund
  npm exec --prefix comics/lettering -- playwright install --only-shell chromium
  npm run comics:render
fi
npm run build -- --require-comics
```

The fetch command verifies the SHA-256 in `comics/assets.json`. Pass
`-- /path/to/grasp-comics-v2.zip` to install the same archive offline. CI uses
this [rendered release](https://github.com/cocofhu/grasp/releases/tag/comics-assets-v2)
when its cache is empty. The site publishes only episodes listed in
`comics/chapters/`. Keep existing episode IDs when retiring a chapter so
that links to the other comics remain valid. Update `comics/directory.json`
and remove the corresponding speaker entries. The source manifest describes
the complete pinned archive, including any unused masters.

### Edit and render comics

Edit titles, takeaways and dialogue in `comics/chapters/`. The reader and the
lettering tool use the same text. When changing who speaks or adding a line, keep
the corresponding panel in `comics/lettering/speakers.json` aligned with the
dialogue order. Points are measured from 0 to 1000 across the panel. A null point
uses the bundled off-panel portrait for Kimi or Qwen.

```bash
cd docs
npm run comics:fetch
npm run comics:fetch-source
npm ci --prefix comics/lettering --no-audit --no-fund
npm exec --prefix comics/lettering -- playwright install --only-shell chromium
npm run comics:render -- 085
npm run build
```

Use Node 24. On Linux, use `playwright install --with-deps chromium` if the
browser libraries are missing. Omit the episode number to render all stale
editions. A dialogue edit invalidates only that edition. A replacement master
or changed speaker anchors invalidate both languages of the episode. The
renderer writes each WebP and its own four panel rectangles together. Keep the
bundled lettering fonts up to date if you introduce new glyphs.

PRs that change comic inputs run this renderer as needed. On `main`, Pages
builds from the most recent cached editions or fills in missing ones before
publishing. A regular website update reuses matching WebPs without downloading
the PNG archive. The complete build checks each edition key, WebP checksum and
crop bounds.

The [source release](https://github.com/cocofhu/grasp/releases/tag/comics-source-v1)
contains the unlettered `1536 × 1024` PNG masters. When replacing artwork, put
the complete set of numbered PNGs in one directory and pack the next version.

```bash
npm run --silent comics:pack-source -- .comic-assets/grasp-comic-source-v2.zip \
  --source /path/to/masters \
  --url https://github.com/cocofhu/grasp/releases/download/comics-source-v2/grasp-comic-source-v2.zip
```

Upload the ZIP to the new Release and use the printed JSON for
`comics/source.json`. Keep the per-image checksums so a new archive can reuse
editions of unchanged masters. To refresh the rendered release used to seed
the cache, verify that `npm run build -- --require-comics` passes, run
`npm run comics:pack -- .comic-assets/grasp-comics-v3.zip`, and update
`comics/assets.json` after publishing. Leave “Set as the latest release” off
for both types of comic archive.

## Edit the help center

Each path under `content/` builds to a directory URL. For example,
`content/help/settings.md` becomes `/help/settings/` and its English counterpart
is `content/en/help/settings.md`. Add or update both languages together.

Pages use `title`, `description`, `section` and `order` in YAML front matter.
Use `navTitle` to shorten a navigation label and `keywords` for search aliases.
For links shared across languages, put an explicit ID after the heading
such as `## Sandbox memory {#sandbox-memory}`. Use root-relative site URLs
for cross-page links. The build also resolves relative links to Markdown
source files.

The configuration indexes import keys and defaults from the repository's
`CONFIGURATION.md` and `docs/reference/CONFIGURATION.md`. When adding an option or changing
its effect, update the corresponding translated description in `reference/`.
The build checks that each imported option has a translation.

## Chinese font subsets

Chinese text uses three IBM Plex Sans SC subsets in `site/assets/fonts/`:
`grasp-hans-text.woff2` holds the homepage characters,
`grasp-hans-docs.woff2` the rest of the help center, and
`grasp-hans-display.woff2` the homepage and heading characters in SemiBold.
A missing character falls back to a system font with a different shape and
weight, so `npm run build` fails and lists it. To refresh all three files:

```bash
npm pack @ibm/plex-sans-sc && tar xzf ibm-plex-sans-sc-*.tgz
pip install fonttools brotli
npm run build   # writes public/ even when the font check fails
python3 scripts/subset-chinese-fonts.py package/fonts/complete/woff2/hinted/IBMPlexSansSC-Regular.woff2
npm run build
```

## Deploy prerequisites

See [Contributing → Project site](../CONTRIBUTING.md#project-site-docs): create
`cocofhu/approving-pages`, enable GitHub Pages on `main`/root, add a write
Deploy key on `approving-pages`, and store the private key as Secret
`PAGES_DEPLOY_KEY` on `cocofhu/grasp`.
