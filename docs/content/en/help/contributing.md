---
title: Contributing
description: Contribute to Grasp, build the documentation site locally, and run the required module checks.
section: support
order: 20
---

Contributions to Grasp are welcome. Please review these repository documents before opening a pull request:

- [CODE_OF_CONDUCT.md](https://github.com/cocofhu/grasp/blob/main/CODE_OF_CONDUCT.md)
- [SECURITY.md](https://github.com/cocofhu/grasp/blob/main/SECURITY.md)
- [CONTRIBUTING.md](https://github.com/cocofhu/grasp/blob/main/CONTRIBUTING.md)

Contribution rules for developers and coding agents (path-to-command mapping, quality gates, and boundaries):

- [AGENTS.md](https://github.com/cocofhu/grasp/blob/main/AGENTS.md)

## Build this site locally (`docs/`) {#local-docs}

```bash
cd docs
npm ci --no-audit --no-fund
npm run build
```

Preview locally:

```bash
BASE_PATH=/ npm run server
```

Static output is written to `docs/public/`. When changes under `docs/**` land on `main`, the `ci-docs` workflow builds and publishes the site to the separate Pages repository `cocofhu/approving-pages` (requires the `PAGES_DEPLOY_KEY` secret).

## Module verification gates {#module-gates}

When changing `plugins/`, `web/`, or `sandbox-gateway/`, run the matching local lint, test, and coverage suites documented in `AGENTS.md` rather than relying solely on the always-on `ci` gate.
