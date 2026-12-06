# 2026-12-04 DOMPurify 升级到 3.5.1

- 日期：2026-12-04
- 范围：`web/package.json`、`web/package-lock.json`。
- 做了什么：`dompurify` 的直接依赖和 `overrides` 从 `^3.4.17` 升到 `^3.5.1`（`overrides` 改为 `$dompurify` 引用直接依赖，避免两处版本漂移），`jspdf` 与 `mermaid` 间接引用的同一份也随之升级。
- 为什么：GHSA-hrxw-jjj6-2g2j（DOMPurify < 3.5.0 的 SAFE_FOR_TEMPLATES 绕过）让 `npm audit (web)` 在所有 PR 上失败。
- 如何验证：`npm run audit:check`（官方源）通过；vue-tsc 与全部 web 单测通过，含 Markdown 和 Mermaid 的净化用例。
