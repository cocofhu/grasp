# 2026-12-26 预览抽屉的票据与会话随 Page Harness 装配

- 日期　2026-12-26
- 范围　#1837，`plugins/page-harness`、`plugins/identity`、`plugins/http`、`internal/buildmanifest`、`internal/plugintest`、`cmd/gen-plugins`、`cmd/grasp` 和 `scripts/build-profile.py`。
- 做了什么　Web 与 Page Harness 同时选中时，才装配 `embed`、注册两张专用表和挂载抽屉接口。Page Harness 签发一次性票据，在同一事务中消费票据和写入会话，并核对请求和 WebSocket 连接的会话归属。HTTP 提供当前沙箱查询和聊天传输。删除 Identity 的存储、装配和路由实现。单独选中 Page Harness 时，页面可显示选中元素的路径，不请求票据。
- 为什么　原来的路由选择已能隐藏抽屉，但 Identity 是所有产品的必选插件，仍会在新库注册两张表，并把票据服务带入不提供抽屉的产品。
- 如何验证　用独立的 SQLite、MySQL 8.4 和 PostgreSQL 16 测试建库与重开。复用路由、代理、HTTP 契约和存储测试，核对成功兑换、过期、重复兑换、写入回滚和沙箱换绑。按 `profiles/minimal.yaml` 和 `cmd/gen-plugins/testdata/without-page-harness.yaml` 生成产品，裁剪源码后复核依赖、二进制内的脚本和建表语句。有头 Chromium 从会话预览打开新标签，取点后核对抽屉中的元素路径。
- 浏览器复验　原有直连预览场景使用模拟接口。额外在临时测试夹具中将登录、票据、来源、兑换和会话请求接到本地 Go 路由和独立 SQLite。首次兑换和授权读取返回 200，过期票据、重复兑换与未授权读取返回 401。去掉 Page Harness 后，新标签直接打开应用，未申请票据，脚本返回 404。
