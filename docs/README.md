# Grasp project site

The bilingual Grasp homepage and help center build to static files in `public/` and are published by
`ci-docs` to [`cocofhu/approving-pages`](https://github.com/cocofhu/approving-pages)
(`https://www.approving-ai.com/`).

## Layout

| Path | Role |
|------|------|
| `site/` | Styles, browser scripts, images, and the Pages domain binding. Copied into `public/` |
| `scripts/home.mjs` | Shared homepage markup and localized copy |
| `scripts/layout.mjs` | Header, page layouts, navigation, outline, and search dialog |
| `content/` | Help / guide Markdown (`*.md` with YAML front matter). Rendered into `public/` |
| `scripts/build.mjs` | Build HTML and search indexes, then verify local routes, anchors, and assets |
| `motion/` | Remotion sources for the help-center motion figures. `npm ci && npm run render` writes MP4s and WebP posters to `site/assets/help/video/`; a Markdown image pointing at an `.mp4` renders as a looping video |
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
`grasp-hans-display.woff2` the homepage characters in SemiBold for headings.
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
`PAGES_DEPLOY_KEY` on `cocofhu/approving`.
