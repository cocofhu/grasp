# 2026-12-06（Solo 实时重放不再缺段，历史按页加载）

- 日期：2026-12-06
- 范围：`server/internal/acpchunk/`、`server/internal/chatsession/stream.go`、`server/internal/services/solo.go`、`solo_events.go`、`solo_queue.go`、`server/internal/handlers/solo.go`、`server/internal/models/solo.go`，`web/src/lib/api/clients/soloClient.ts`、`web/src/lib/solo/useSoloChat.ts`、`acpTurn.ts`、`web/src/components/solo/SoloSessionPane.vue`
- 做了什么：
  - 新增 `acpchunk` 包，负责识别和拼接 bridge 发送的纯文本片段帧。保存回复时间线的 `soloEventLog` 和实时流都用它。
  - `chatsession.Stream` 增加可选的 `TextFolder`，Solo 改用 `NewFoldingStream`。重放缓冲把连续的文本片段按段保存（记录每段的序号），不再超过 4096 帧就裁掉中间部分。订阅时只把序号大于 `afterSeq` 的那几段拼成一帧发送，序号取其中最后一段的序号。实时推送仍然逐帧发送。
  - `GET /api/solo/sessions/:id/messages` 支持 `cursor`/`limit` 分页（沿用 `parseCursorPagination`，最多 100 条），返回 `{messages, hasMore}`。不带参数时仍返回完整数组。页首不会是一条回复，所以一轮不会拆到两页。
  - 读取历史时，把以前逐片段保存的回复也合并一次。正好 6000 帧的旧回复带上 `eventsTruncated`，前端据此用 `content` 补全最终回复。
  - 前端 `useSoloChat` 只读最近 40 条，刷新和重连时合并最新一页，保留已经打开的更早几页；最新一页和已加载的部分接不上时，整体替换。会话页顶部和对话定位栏可以加载更早的消息，加载后保持当前阅读位置。客户端收到旧版服务端返回的数组时，当作“没有更早消息”的单页处理。
- 为什么：#1477，长回合进行中打开或重连页面时，重放缓冲已经裁掉了中间部分，前端又不会把它判定为缺口，过程会静默缺一段。#1480，消息列表每次都返回整个会话的全部事件，每轮结束、重连和断线轮询时都要传一遍，会话越长越慢。重放不能直接合并：订阅方的 `afterSeq` 可能正好落在一段文本中间，合并后的帧不管带哪个序号，都会导致重复或漏字，所以要记录每一段的序号。
- 如何验证：`stream_fold_test.go` 覆盖 5000 段的完整重放、从一段文本中间的不同位置重连（不重复、不漏字）、回合结束后不再重放，以及实时帧不合并。原有不带合并器的裁剪用例保持不变。`acpchunk` 单测覆盖往返转换和各种不合并的结构。`solo_message_page_test.go` 覆盖按轮翻页、页首回复移到上一页、limit 下限、未知游标和越权读取，以及读取时合并、标记旧回复。前端用例覆盖首屏只读最近一页、加载更早一页、刷新时保留已打开的更早几页、断档时替换、请求失败和切换会话，以及客户端兼容旧格式和按钮行为。server golangci-lint、vet、全量测试、核心覆盖率 90.8%，`chatsession`、`acpchunk`、Solo 服务和接口的 `-race`；web lint、vue-tsc、全量单测（行覆盖率 91.54%）、构建，涉及 Solo 页面的桌面端 e2e（45 个）和移动端契约 e2e（24 个）均通过。
