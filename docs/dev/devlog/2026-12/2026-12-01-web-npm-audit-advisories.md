# web 依赖修复 3 条 npm audit 公告并移除过期白名单

- **日期**：2026-12-01
- **范围**：`web/package-lock.json`、`web/audit-allowlist.json`。
- **做了什么**：`npm audit fix` 在现有 semver 范围内升级锁文件：`cross-spawn` 7.0.6 → 7.1.2（GHSA-ghv9-86vm-4v8m）、`minimatch` 11.0.4 → 11.0.10（GHSA-cf2h-pxjq-68xw）、`ws` 8.21.0 → 8.23.1（GHSA-37g9-w4hg-h9qr），连带 `glob` 13.0.7 等小版本。`package.json` 未改。白名单里 picomatch 的 GHSA-fc5q-39xc-vjpf 已不再报告且将于 2026-12-02 到期，已移除，白名单为空。
- **为什么**：三条公告发布后 `security.yml` 的 `npm audit (web)` 在所有 PR 上失败（#1395、#1396 均受影响），与改动内容无关。
- **如何验证**：`web/` 下 `npm run audit:check`（官方源）0 条未放行的 high/critical；`npm run lint`、`npx vue-tsc --noEmit`、`npm run build` 通过；`npx vitest run` 6250 个全部通过。剩余 3 条 moderate（`js-beautify` → `glob`，开发依赖）低于 high 门槛。
