package config

// OptionDescriptor is the public, machine-readable configuration contract used
// by runtime validation and generated documentation.
type OptionDescriptor struct {
	Env       string
	YAML      string
	Type      OptionType
	Default   string
	Sensitive bool
	ZH        string
	EN        string
}

// OptionDescriptors returns all environment variables accepted by the runtime.
// Keep this list in the same change as applyEnvOverrides.
func OptionDescriptors() []OptionDescriptor {
	return []OptionDescriptor{
		{Env: "GRASP_PORT", YAML: "server.port", Type: optionInteger, Default: "8080", ZH: "HTTP 监听端口", EN: "HTTP listen port"},
		{Env: "GRASP_TRUSTED_PROXIES", YAML: "server.trusted_proxies", Type: optionIPCIDRList, Default: "127.0.0.1, ::1", ZH: "允许转发客户端 IP 的代理地址，环境变量用逗号分隔。YAML 空列表关闭转发头信任", EN: "Proxy IPs or CIDRs trusted to forward client IPs. Separate environment values with commas. An empty YAML list disables forwarded client IP headers"},
		{Env: "GRASP_DEPLOYMENT_MODE", YAML: "server.deployment_mode", Type: optionString, Default: "development", ZH: "部署信任边界；local-demo 仅限 loopback", EN: "Deployment trust boundary; local-demo is loopback-only"},
		{Env: "GRASP_MCP_ADVERTISE", YAML: "server.mcp_advertise", Type: optionURL, Default: "derived", ZH: "沙箱回连 grasp-tool MCP 的 API 基址", EN: "API base URL used by sandboxes for grasp-tool MCP"},
		{Env: "GRASP_PUBLIC_ADVERTISE", YAML: "server.public_advertise", Type: optionURL, Default: "derived", ZH: "浏览器预览代理的公开基址（不用于门禁分享铸造）", EN: "Public base URL for the browser preview proxy (not used to mint gate share URLs)"},
		{Env: "GRASP_FRAME_ANCESTORS", YAML: "server.frame_ancestors", Type: optionOriginList, Default: "", ZH: "允许用 iframe 嵌入工作区页面的来源（空格或逗号分隔，如 https://portal.example.com）；留空禁止嵌入", EN: "Origins allowed to embed workspace pages in an iframe (space or comma separated, e.g. https://portal.example.com); empty forbids embedding"},
		{Env: "GRASP_PREVIEW_EXPOSE_STRATEGY", YAML: "preview.expose.strategy", Type: optionEnum, Default: "auto", ZH: "全局默认预览暴露策略：auto、subdomain 或 none（direct 仅限直连网关在 YAML 连接级配置）", EN: "Global default preview exposure strategy: auto, subdomain, or none (direct is connection-level only in YAML)"},
		{Env: "GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL", YAML: "preview.expose.subdomain.base_url", Type: optionURL, Default: "", ZH: "通配子域名预览基址（HTTP(S) DNS origin，拒绝 IP；production 要求 https 且与平台不同根域）", EN: "Wildcard subdomain preview base origin (HTTP(S) DNS hostname, no IP literals; production requires https and a separate registrable site)"},
		{Env: "GRASP_DB", YAML: "database.path", Type: optionPath, Default: "grasp.db", ZH: "SQLite 数据库文件", EN: "SQLite database file"},
		{Env: "GRASP_DB_DRIVER", YAML: "database.driver", Type: optionEnum, Default: "sqlite", ZH: "数据库驱动：sqlite、mysql 或 postgres", EN: "Database driver: sqlite, mysql, or postgres"},
		{Env: "GRASP_DB_DSN", YAML: "database.dsn", Type: optionString, Sensitive: true, ZH: "MySQL 或 PostgreSQL 连接串", EN: "MySQL or PostgreSQL connection string"},
		{Env: "GRASP_PROFILES_ROOT", YAML: "engine.profiles_root", Type: optionPath, Default: "data/profiles", ZH: "Agent profile 根目录", EN: "Agent profile root"},
		{Env: "GRASP_NODE_AUTO_RETRY", YAML: "engine.node_auto_retry_max", Type: optionInteger, Default: "3", ZH: "节点自动重试上限", EN: "Node automatic retry limit"},
		{Env: "GRASP_SANDBOX_IMAGE", YAML: "sandbox.image", Type: optionImage, Default: "", ZH: "已废弃并忽略（含 sandbox.images.* 与 GRASP_SANDBOX_IMAGE_*）：沙箱镜像由 sandbox-gateway 配置（docker/kubernetes 的 image 或 profiles，E2B 的 defaultTemplate 或 templates），Grasp 通过 GET /api/v1/capabilities 读取", EN: "Deprecated and ignored (including sandbox.images.* and GRASP_SANDBOX_IMAGE_*): sandbox-gateway owns the image (docker/kubernetes image or profiles, E2B defaultTemplate or templates); Grasp reads it from GET /api/v1/capabilities"},
		{Env: "GRASP_SANDBOX_GATEWAY_URL", YAML: "sandbox.gateway_url", Type: optionURL, Default: "http://127.0.0.1:8899", ZH: "sandbox-gateway 控制面地址", EN: "sandbox-gateway control-plane URL"},
		{Env: "GRASP_SANDBOX_GATEWAY_API_KEY", YAML: "sandbox.gateway_api_key", Type: optionString, Sensitive: true, ZH: "gateway Bearer token", EN: "Gateway bearer token"},
		{Env: "GRASP_SANDBOX_GATEWAY_TRANSPORT", YAML: "sandbox.gateway_transport", Type: optionEnum, Default: "direct", ZH: "沙箱连接方式：direct 直连或 gateway 认证通道；gateway 要求 API key，预览按 preview.expose / 连接级 preview_expose 策略暴露", EN: "Sandbox transport: direct or authenticated gateway; gateway requires an API key and exposes previews according to preview.expose / per-connection preview_expose"},
		{Env: "GRASP_SANDBOX_DEFAULT_GATEWAY", YAML: "sandbox.default_gateway", Type: optionString, Default: "", ZH: "新沙箱使用的命名网关；已有沙箱保持原绑定", EN: "Named gateway for new sandboxes; existing sandboxes retain their binding"},
		{Env: "GRASP_SANDBOX_PRIVATE_ENDPOINTS", YAML: "sandbox.private_endpoints", Type: optionBoolean, Default: "false", ZH: "显式标记沙箱端点仅服务端可达；仅影响 preview.expose auto 展开与传统私有启动等待，不再因 gateway 通道自动覆盖", EN: "Explicitly marks sandbox endpoints as server-only; affects auto preview exposure expansion and legacy private startup waits without being overwritten by gateway transport"},
		{Env: "GRASP_OPENCODE_CATALOG_URL", YAML: "sandbox.opencode_catalog_url", Type: optionURL, Default: "https://models.dev/api.json", ZH: "OpenCode 模型目录地址；出网受限时改指镜像", EN: "OpenCode model catalog URL; point at a mirror when egress is restricted"},
		{Env: "GRASP_SANDBOX_ENV", YAML: "sandbox.env", Type: optionKeyValueList, Sensitive: true, ZH: "注入所有沙箱的通用环境变量", EN: "Generic environment injected into every sandbox"},
		{Env: "GRASP_CHAT_IDLE_SEC", YAML: "sandbox.chat_idle_timeout_seconds", Type: optionInteger, Default: "1200", ZH: "Agent 无动作时限秒数：既无输出也无 CPU/IO 活动这么久，先续跑一次，仍无活动则中断本轮；设置后设置页只读", EN: "Agent no-activity limit in seconds: after this long with no output, CPU or IO the turn is resumed once, then stopped; locks the settings page value"},
		{Env: "GRASP_AGENT_NODE_HARD_CAP_HOURS", YAML: "sandbox.agent_node_hard_cap_hours", Type: optionInteger, Default: "24", ZH: "未在画布配置总时限的 Agent 节点的兜底上限（小时）", EN: "Total limit in hours for an Agent node whose canvas time limit is empty"},
		{Env: "GRASP_SANDBOX_MAX_ATTEMPTS", YAML: "sandbox.sandbox_max_attempts", Type: optionInteger, Default: "3", ZH: "可重试沙箱故障的最大尝试次数", EN: "Maximum attempts for retryable sandbox faults"},
		{Env: "GRASP_SANDBOX_RETRY_BACKOFF_SEC", YAML: "sandbox.sandbox_retry_backoff_seconds", Type: optionInteger, Default: "2", ZH: "沙箱重试基础退避秒数", EN: "Base sandbox retry backoff in seconds"},
		{Env: "GRASP_SANDBOX_CREATE_TIMEOUT_SEC", YAML: "sandbox.sandbox_create_timeout_seconds", Type: optionInteger, Default: "1200", ZH: "等待沙箱就绪的超时秒数", EN: "Timeout waiting for sandbox readiness in seconds"},
		{Env: "GRASP_SANDBOX_MEMORY_TRIM_IDLE_MIN", YAML: "sandbox.memory_trim_idle_minutes", Type: optionInteger, Default: "10", ZH: "E2B 沙箱模型回合结束多少分钟后首次清理页面缓存并整理内存，把内存还给主机；负数关闭", EN: "Minutes after the last model turn before an E2B guest's page cache is first dropped and its memory compacted, returning it to the host; negative disables"},
		{Env: "GRASP_SANDBOX_MEMORY_TRIM_INTERVAL_MIN", YAML: "sandbox.memory_trim_interval_minutes", Type: optionInteger, Default: "30", ZH: "E2B 沙箱持续空闲时再次清理的间隔分钟数", EN: "Minutes between later trims while an E2B guest stays idle"},
		{Env: "GRASP_SANDBOX_MEMORY_TRIM_MIN_CACHE_MB", YAML: "sandbox.memory_trim_min_cache_mb", Type: optionInteger, Default: "1024", ZH: "沙箱页面缓存低于该值（MiB）时跳过清理", EN: "Skip a trim while the guest page cache is below this many MiB"},
		{Env: "GRASP_SANDBOX_MEMORY_MB", YAML: "sandbox.sandbox_memory_mb", Type: optionInteger, Default: "0", ZH: "沙箱内存覆盖（MiB）；0 跟随网关/模板，非零至少 1024，E2B 必须匹配模板；环境变量覆盖并锁定设置页", EN: "Sandbox memory override in MiB; 0 follows the gateway/template, otherwise at least 1024 and E2B must match its template; env overrides and locks the settings page"},
		{Env: "GRASP_SANDBOX_WORK_DIR", YAML: "sandbox.work_dir", Type: optionPath, ZH: "ConfigHome 宿主工作目录", EN: "Host work directory for ConfigHome"},
		{Env: "GRASP_SANDBOX_RUNTIME_BUNDLE", YAML: "sandbox.runtime_bundle", Type: optionPath, Default: "/app/sandbox-runtime/sandbox-runtime.tgz", ZH: "下发给沙箱的运行时包（scripts/build-sandbox-runtime.sh 构建）", EN: "Runtime bundle served to sandboxes (built by scripts/build-sandbox-runtime.sh)"},
		{Env: "GRASP_AUTH_SESSION_TTL", YAML: "auth.session_ttl", Type: optionDuration, Default: "168h", ZH: "会话有效期", EN: "Session lifetime"},
		{Env: "GRASP_SECRETS_KEY", YAML: "security.secrets_key", Type: optionString, Sensitive: true, ZH: "凭据加密主密钥（base64 32 字节）；视作固定盐、请勿轮换。未设置时非 production 模式在 SQLite 库旁自动生成 secrets.key", EN: "Master AES key for encrypting credentials at rest (base64 32 bytes); treat as a fixed salt, do not rotate. When unset, non-production modes generate secrets.key next to the SQLite database"},
		{Env: "GRASP_STORAGE_DRIVER", YAML: "storage.driver", Type: optionEnum, Default: "local", ZH: "附件和文件负载存储驱动：local 或 s3", EN: "Attachment and file payload storage driver: local or s3"},
		{Env: "GRASP_MAX_FILE_BYTES", YAML: "storage.max_file_bytes", Type: optionInt, Default: "134217728", ZH: "Agent 单文件导入大小上限（字节）", EN: "Maximum bytes per Agent file import"},
		{Env: "GRASP_BLOBS_ROOT", YAML: "storage.blobs_root", Type: optionPath, Default: "data/blobs", ZH: "本地附件 blob 根目录", EN: "Local attachment blob root directory"},
		{Env: "GRASP_STORAGE_S3_ENDPOINT", YAML: "storage.s3.endpoint", Type: optionURL, Default: "", ZH: "S3 兼容服务地址；留空使用所在区域的 AWS 地址", EN: "S3-compatible endpoint origin; empty selects AWS in the configured region"},
		{Env: "GRASP_STORAGE_S3_REGION", YAML: "storage.s3.region", Type: optionString, Default: "us-east-1", ZH: "S3 区域", EN: "S3 region"},
		{Env: "GRASP_STORAGE_S3_BUCKET", YAML: "storage.s3.bucket", Type: optionString, Default: "", ZH: "附件和文件负载使用的私有 S3 桶", EN: "Private S3 bucket for attachments and file payloads"},
		{Env: "GRASP_STORAGE_S3_PREFIX", YAML: "storage.s3.prefix", Type: optionString, Default: "", ZH: "该部署独占的对象键前缀", EN: "Object prefix reserved for this installation"},
		{Env: "GRASP_STORAGE_S3_ACCESS_KEY_ID", YAML: "storage.s3.access_key_id", Type: optionString, Sensitive: true, ZH: "S3 访问密钥 ID", EN: "S3 access key ID"},
		{Env: "GRASP_STORAGE_S3_SECRET_ACCESS_KEY", YAML: "storage.s3.secret_access_key", Type: optionString, Sensitive: true, ZH: "S3 访问密钥", EN: "S3 secret access key"},
		{Env: "GRASP_STORAGE_S3_PATH_STYLE", YAML: "storage.s3.path_style", Type: optionBoolean, Default: "false", ZH: "使用路径式桶地址（MinIO 等自托管服务通常需要）", EN: "Use path-style addressing, usually required by MinIO"},
		{Env: "GRASP_STORAGE_S3_PUBLIC_ENDPOINT", YAML: "storage.s3.public_endpoint", Type: optionURL, Default: "", ZH: "浏览器和沙箱访问的 S3 地址；留空沿用 endpoint", EN: "S3 origin for browsers and sandboxes; empty uses endpoint"},
		{Env: "GRASP_STORAGE_S3_SIGNED_DOWNLOADS", YAML: "storage.s3.signed_downloads", Type: optionBoolean, Default: "false", ZH: "允许 Web 和 API 下载使用签名跳转", EN: "Allow Web and API downloads to redirect to signed URLs"},
		{Env: "GRASP_STORAGE_S3_SANDBOX_DIRECT", YAML: "storage.s3.sandbox_direct", Type: optionBoolean, Default: "false", ZH: "允许可访问对象存储的沙箱使用签名直连", EN: "Allow sandboxes with access to the bucket to use signed direct downloads"},
		{Env: "GRASP_STORAGE_S3_SIGNED_URL_TTL", YAML: "storage.s3.signed_url_ttl", Type: optionDuration, Default: "5m", ZH: "签名下载有效期（1 秒至 1 小时）", EN: "Lifetime for signed downloads (1 second to 1 hour)"},
		{Env: "GRASP_SOLO_BACKUP_DIR", YAML: "solo_backup.local_dir", Type: optionPath, Default: "data/solo-backups", ZH: "未配置 S3 时，沙箱回收时的工作区备份目录", EN: "Directory for reclaimed sandbox workspace archives when S3 is not configured"},
		{Env: "GRASP_SOLO_BACKUP_MAX_BYTES", YAML: "solo_backup.max_bytes", Type: optionInt, Default: "4294967296", ZH: "单个沙箱工作区压缩备份上限（字节）；超出则不能停止", EN: "Maximum bytes of one compressed sandbox workspace archive; larger workspaces cannot stop"},
		{Env: "GRASP_SOLO_BACKUP_KEEP", YAML: "solo_backup.keep", Type: optionInt, Default: "1", ZH: "每个沙箱保留的成功恢复点数量，文件备份和 E2B 快照共用；新保存成功后清理旧版本", EN: "Successful restore points kept per sandbox, shared by file archives and E2B snapshots; older points are removed only after a new save succeeds"},
		{Env: "GRASP_SOLO_BACKUP_S3_ENDPOINT", YAML: "solo_backup.s3.endpoint", Type: optionURL, Default: "", ZH: "S3 兼容服务地址；留空使用 region 对应的 AWS 地址", EN: "S3-compatible endpoint origin; empty uses the AWS endpoint for the region"},
		{Env: "GRASP_SOLO_BACKUP_S3_REGION", YAML: "solo_backup.s3.region", Type: optionString, Default: "us-east-1", ZH: "S3 区域", EN: "S3 region"},
		{Env: "GRASP_SOLO_BACKUP_S3_BUCKET", YAML: "solo_backup.s3.bucket", Type: optionString, Default: "", ZH: "设置后沙箱工作区备份写入该 S3 桶，否则写本地目录", EN: "When set, sandbox workspace archives go to this S3 bucket instead of the local directory"},
		{Env: "GRASP_SOLO_BACKUP_S3_PREFIX", YAML: "solo_backup.s3.prefix", Type: optionString, Default: "", ZH: "S3 对象键前缀", EN: "S3 object key prefix"},
		{Env: "GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID", YAML: "solo_backup.s3.access_key_id", Type: optionString, Sensitive: true, ZH: "S3 访问密钥 ID", EN: "S3 access key ID"},
		{Env: "GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY", YAML: "solo_backup.s3.secret_access_key", Type: optionString, Sensitive: true, ZH: "S3 访问密钥", EN: "S3 secret access key"},
		{Env: "GRASP_SOLO_BACKUP_S3_PATH_STYLE", YAML: "solo_backup.s3.path_style", Type: optionBoolean, Default: "false", ZH: "使用路径式桶地址（MinIO 等自托管服务通常需要）", EN: "Use path-style bucket addressing (usually required by MinIO and other self-hosted servers)"},
		{Env: "GRASP_GITHUB_OAUTH_CLIENT_ID", YAML: "github.oauth_client_id", Type: optionString, Default: "", ZH: "GitHub OAuth App 的 Client ID（需勾选 Enable Device Flow）；设置后工作区可用「用 GitHub 登录」添加 github.com 凭据，不需要 client secret", EN: "Client ID of a GitHub OAuth App with Enable Device Flow checked; enables \"Sign in with GitHub\" for github.com workspace credentials (no client secret needed)"},
		{Env: "GRASP_CODEX_LOGIN_REFRESH_LEAD", YAML: "codex_login.refresh_lead", Type: optionDuration, Default: "96h", ZH: "Codex ChatGPT 登录在 access token 到期前多久由平台续期", EN: "How long before the access token expires the platform renews a Codex ChatGPT login"},
		{Env: "GRASP_CODEX_LOGIN_CHECK_INTERVAL", YAML: "codex_login.check_interval", Type: optionDuration, Default: "10m", ZH: "平台检查 Codex 登录是否需要续期的间隔", EN: "How often the platform checks whether Codex logins need renewal"},
		{Env: "GRASP_SSH_GATEWAY_ENABLED", YAML: "ssh_gateway.enabled", Type: optionBoolean, Default: "false", ZH: "开启内置 SSH 网关，让本地 VS Code / Cursor 等 IDE 通过 Remote-SSH 连接沙箱（用户名 sbx-<沙箱 ID>，在设置页登记公钥）", EN: "Enable the built-in SSH gateway so local IDEs (VS Code, Cursor) open sandboxes over Remote-SSH (user sbx-<sandbox id>, keys registered in Settings)"},
		{Env: "GRASP_SSH_GATEWAY_LISTEN", YAML: "ssh_gateway.listen", Type: optionHostPort, Default: ":2222", ZH: "SSH 网关监听地址；需要在部署中对外开放这个 TCP 端口", EN: "SSH gateway listen address; expose this TCP port in the deployment"},
		{Env: "GRASP_SSH_GATEWAY_PUBLIC_HOST", YAML: "ssh_gateway.public_host", Type: optionString, Default: "", ZH: "用户 ~/.ssh/config 里填写的网关主机名；留空使用浏览器访问 Grasp 的主机名", EN: "Gateway host name users put in ~/.ssh/config; empty uses the host name the browser opened Grasp with"},
		{Env: "GRASP_SSH_GATEWAY_PUBLIC_PORT", YAML: "ssh_gateway.public_port", Type: optionInteger, Default: "listen port", ZH: "用户连接的网关端口（端口映射或负载均衡改了端口时设置）", EN: "Gateway port users connect to (set when a port mapping or load balancer changes it)"},
		{Env: "GRASP_SSH_GATEWAY_HOST_KEY_PATH", YAML: "ssh_gateway.host_key_path", Type: optionPath, Default: "data/ssh-gateway/host_ed25519_key", Sensitive: true, ZH: "网关主机私钥路径，首次启动自动生成；必须放在持久卷上并由所有副本共享，否则客户端会提示主机密钥变更", EN: "Gateway host private key, generated on first start; keep it on a persistent volume shared by all replicas or clients will warn that the host key changed"},
		{Env: "GRASP_SSH_GATEWAY_MAX_CONNS", YAML: "ssh_gateway.max_conns", Type: optionInteger, Default: "200", ZH: "网关同时连接数上限", EN: "Maximum concurrent gateway connections"},
		{Env: "GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX", YAML: "ssh_gateway.max_conns_per_sandbox", Type: optionInteger, Default: "10", ZH: "单个沙箱同时连接数上限", EN: "Maximum concurrent connections per sandbox"},
		{Env: "GRASP_SSH_GATEWAY_ADMINS_ONLY", YAML: "ssh_gateway.admins_only", Type: optionBoolean, Default: "false", ZH: "仅允许管理员账号通过 SSH 网关连接；关闭时 Solo 会话的所有者可以进入自己的沙箱，工作流等其他沙箱只对管理员开放", EN: "Allow only admin accounts through the SSH gateway; when off, Solo session owners may enter their own sandboxes and other sandboxes (workflows) stay admin-only"},
		{Env: "GRASP_CODEX_LOGIN_AUTH_BASE_URL", YAML: "codex_login.auth_base_url", Type: optionURL, Default: "https://auth.openai.com", ZH: "OpenAI 登录服务地址，用于 Codex 登录续期和设备码登录；请求遵循 HTTPS_PROXY", EN: "OpenAI auth server for Codex login renewal and device-code sign-in; requests honor HTTPS_PROXY"},
	}
}
