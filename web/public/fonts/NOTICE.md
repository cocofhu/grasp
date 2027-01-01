# Self-hosted font subsets

The WOFF2 subsets in this directory come from the following font families.

| Family | Upstream | License |
|--------|----------|---------|
| Inter | https://github.com/rsms/inter | SIL Open Font License 1.1 |
| Fredoka | https://github.com/hafontia/Fredoka-One (via `@fontsource/fredoka` 5.3.0, Copyright 2016 The Fredoka Project Authors) | SIL Open Font License 1.1 |
| JetBrains Mono | https://github.com/JetBrains/JetBrainsMono | SIL Open Font License 1.1 |
| Grasp Studio Medium | IBM Plex Sans SC Medium (`@ibm/plex-sans-sc` 1.1.0, Copyright © 2017 IBM Corp., reserved font name "Plex") | SIL Open Font License 1.1 |

See `OFL.txt` for the Latin fonts and `ibmplexsanssc-OFL.txt` for the Chinese subset.

The Latin subsets support Grasp brand and login rendering.
Fredoka 600 is used only for the Grasp wordmark (`.brand-logo__name`).
Do not redistribute these binaries without retaining this notice and the OFL.

Agent Studio loads the renamed Chinese subset on demand. To regenerate it,
install fonttools and brotli, extract the package above, and run the following
from the repository root with the path to its hinted Medium font.

```sh
python3 - /path/to/package/fonts/complete/woff2/hinted/IBMPlexSansSC-Medium.woff2 <<'PY'
import runpy, sys
from pathlib import Path

subset = runpy.run_path('docs/scripts/subset-chinese-fonts.py')
files = [Path('plugins/agent/locales/zh-CN.json'), *Path('web/src/locales/zh-CN').glob('*.json')]
subset['write'](sys.argv[1], subset['chinese'](files), 'Grasp Studio Medium',
                Path('web/public/fonts/grasp-studio-sc-medium.woff2'))
PY
```
