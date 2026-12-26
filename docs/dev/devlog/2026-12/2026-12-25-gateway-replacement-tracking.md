# 2026-12-25 Kubernetes 连续重装与冷恢复

- 日期为 2026-12-25。
- 范围包括 `sandbox-gateway/gateway/internal/{api,driver,service,store}` 和 `sandbox-gateway/RUNNER.md`。
- 连续重装时，前一次请求可能在第二次盘点后才提交。Gateway 在 PostgreSQL 中保留未确认写入的操作 ID 和资源类型，保存新操作后再核对清单。删除前先记录已确认的请求，避免后续清理失败时丢失进度，也避免在仍有请求未确认时提前释放记录。
- 冷恢复重试在后台复查首次查空的 Deployment。匹配且就绪时接管，未就绪时按 UID 和资源版本条件替换，保留 PVC 并采用新输入。此前的创建请求即使被明确拒绝，启动也需刷新已保存的下载地址。
- 早前重装请求仍未确认时，冷恢复还会保留已创建或沿用的 Secret 和 PVC 身份。这样即使创建 Deployment 被明确拒绝或后来进行了修复，删除也能识别这些对象。
- Secret 元数据查询的时限取五秒与本轮剩余时间五分之一的较小值。查询超时仍返回错误，并继续核对已发现的 Deployment 和 PVC，给归属检查和清理留出时间。
- 用独立 PostgreSQL、Redis、client-go 模拟客户端和本地 HTTP 服务复现写入迟到、删卷冲突、部分清理失败、冷恢复重试和清单超时。验证跨副本操作、不同提交顺序、同名对象保护和原取消时间，另运行 Gateway 竞态检测、Server 沙箱相关包和跨模块测试、Docker 恢复测试。
