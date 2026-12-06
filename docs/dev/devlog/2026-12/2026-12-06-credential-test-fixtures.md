# 2026-12-06（凭据测试使用普通样例值）

- 日期：2026-12-06
- 范围：`server/internal/textutil/secret_literals_test.go`、`server/internal/services/agent_credentials_test.go`、`.gitleaksignore`。
- 做了什么：用多行示例文本验证整段与单行遮蔽，单独断言 SSH 端口和主机错误对应的字段。API 凭据测试用普通占位值并断言完整的遮蔽结果。
- 为什么：Gitleaks 在 PR 的首个提交中命中两段无法解析的私钥样例，以及同一个字母序占位值的两次出现。只对这四处历史发现登记指纹。后续修改继续按默认规则扫描。
- 如何验证：用 CI 同版 Gitleaks 8.24.3 和相同 Git 历史范围复核，运行服务层的凭据校验测试和文本遮蔽测试。
