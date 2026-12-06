# Grasp project site

The bilingual Grasp homepage and help center build to static files in `public/` and are published by
`ci-docs` to [`cocofhu/approving-pages`](https://github.com/cocofhu/approving-pages)
(`https://www.approving-ai.com/`).

## Layout

| Path | Role |
|------|------|
| `site/` | Styles, browser scripts, images, and the Pages domain binding. Copied into `public/` |
| `scripts/home.mjs` | Shared homepage markup and localized copy |
| `comics/`, `scripts/comics.mjs` | Bilingual titles, panel bounds, dialogue alternatives, and the pinned artwork release. The small homepage illustrations and source notice live in `site/assets/comics/`. |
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

### Comic artwork

A normal clone contains the homepage illustrations and catalog. With these alone,
`npm run build` builds the complete navigation and a local setup note on each reader.
For offline reading, install the artwork once with Python 3 available and rebuild.

```bash
cd docs
npm run comics:fetch
npm run build -- --require-comics
```

The fetch command verifies the SHA-256 pinned in `comics/assets.json` before saving
the ZIP in the ignored `.comic-assets/` cache. To install a previously downloaded
ZIP without a network connection, run `npm run comics:fetch -- /path/to/grasp-comics-v1.zip`.
Subsequent builds use the verified cache. On push to `main`, CI restores this
archive before building for Pages. The publisher rejects a lightweight preview.
Visitors load the WebP for the episode they open. [Download the artwork release](https://github.com/cocofhu/grasp/releases/tag/comics-assets-v1).

To issue an artwork update, prepare a directory containing `NOTICE.txt`, `zh/`,
and `en/`, with one WebP per catalogued episode in each language. Run
`npm run comics:pack -- .comic-assets/grasp-comics-v2.zip --source /path/to/artwork`
for the next version. Upload the ZIP to a new `comics-assets-*` Release with
“Set as the latest release” unchecked, then update the pinned URL and the SHA-256
printed by the pack command.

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
`CONFIGURATION.md` and `server/CONFIGURATION.md`. When adding an option or changing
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
