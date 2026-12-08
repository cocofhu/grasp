# 2026-12-08 English module documentation and Go comments

- Date 2026-12-08
- Scope module and seam documentation, `server/internal/docguard`,
  `server/internal/i18nguard`, and the CI and PR policy checks
- Translated the existing Chinese module descriptions into English and
  documented every module in `server/modules.json`. The documentation check
  validates the template, generated table and dependency blocks, and local
  Markdown links. Go comment exceptions record the existing comments by file,
  content fingerprint, and count.
- The checks keep module descriptions aligned with the manifest and keep
  architecture documentation and code comments accessible in English.
- Verified the documentation and comment checks, their negative cases, the
  offline PR policy suite, and the affected repository gates.
