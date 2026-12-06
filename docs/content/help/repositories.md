---
title: 仓库与 Git 授权
description: 登记仓库，为私有克隆和推送配置授权，并核对运行采用的分支与提交身份。
section: use
order: 40
keywords: [Git, GitHub, GitLab, SSH, Token, PAT, clone, 仓库, OAuth, device flow]
---

![动画：在设置里保存 GitHub Token 和 SSH 密钥并登记两个仓库；沙箱启动时 Token 和 SSH 密钥写入仅 root 可读的凭据目录，Git 和 gh 按仓库地址选用身份；两个仓库克隆到工作区并各自设置提交身份；Agent 最后 git push 并用 gh pr create 开出 PR。](/assets/help/video/gitauth-zh.mp4)

## 登记仓库 {#register}

1. 在「设置 → 凭据」保存 GitHub Token、GitLab Token 或 SSH 密钥。GitHub 与 GitLab 的 Host 可填写官方站点或自建域名；使用 SSH 时需一并配置可信主机（`known_hosts`）。
2. 打开「设置 → 仓库」新增记录，填写仓库 URL 并选择协议与主机匹配的凭据（公开仓库可不选凭据）。
3. 填写默认分支与提交身份，随后在工作流设置中绑定仓库，或在新建 Solo 时选择。

| 仓库字段 | 作用 |
| --- | --- |
| 名称 | 用于在工作流与 Solo 的仓库选择器中标识该仓库。 |
| URL | 指定克隆地址，并用于校验所选凭据的主机与协议是否匹配。 |
| 默认分支 | 启动运行时的默认分支选项；启动前仍可手动指定其他分支。 |
| 凭据 | 控制沙箱访问该仓库时使用的账号；凭据撤销或删除后，新启动的运行可能克隆失败。 |
| 提交用户名和邮箱 | 设置该仓库内的 Git 提交署名。 |

## 运行时如何使用 {#at-runtime}

启动工作流时即固定所选仓库列表、顺序、地址与分支。沙箱每次启动或恢复时，均读取已登记仓库当前的授权凭据与提交身份。Agent 的模型配置决定编码工具与模型，Git 授权则随仓库绑定生效。

在沙箱终端执行以下命令，可核对当前目录的分支与提交署名：

```bash
git status --short --branch
git config --get user.name
git config --get user.email
```

### 授权如何进入沙箱 {#injection}

沙箱每次启动或恢复时，会先清理上一节点遗留的凭据、`gh` / `glab` 登录态及 Git 用户配置，再按本次运行的仓库清单重新写入：

- Token、SSH 私钥与 `known_hosts` 写入 `~/.grasp/git-credentials/`，目录权限 `700`，文件权限 `600`。沙箱内不注入全局 Token 环境变量。
- Git 的 `credential.helper` 与 `core.sshCommand` 指向同一套凭据助手（credential helper），`gh` 和 `glab` 也按相同规则配置。每次请求按仓库地址严格匹配单一身份：**仓库 URL 完全匹配**优先，其次为**主机**匹配，最后是不限主机的 SSH 密钥。认证失败不会自动回退至其他账号重试。
- SSH 必须配置 `known_hosts`，不会自动接受未知主机指纹。Gitea、Bitbucket 等平台的 HTTPS 暂不支持 Token 注入，请改用 SSH。
- 仓库克隆到 `<工作区>/<仓库名>/`，提交用户名与邮箱写入各仓库本地的 Git 配置，同一沙箱内的多个仓库可使用不同署名。

这里的 SSH 密钥只用于克隆和推送仓库。Agent 需要登录服务器时，请另存一个 SSH 私钥类型的 [Agent 凭据](/help/agent-credentials/)，它在取用时写入 `~/.ssh/config`，不影响 Git 的身份选择。

若克隆失败，请先核对仓库地址、凭据 Host 与协议，再确认账号具备访问权限。更新凭据后，按界面提示重开会话或重试初始化即可。

## 用 GitHub 登录 {#github-login}

管理员为自建 GitHub OAuth App 开启 **Device Flow** 后，可通过 `github.oauth_client_id` 或 `GRASP_GITHUB_OAUTH_CLIENT_ID` 配置 Client ID 并重启 Grasp，详见[部署配置](/help/configuration/#other-options)。

添加 `github.com` 凭据时，选择「用 GitHub 登录」并按提示前往 GitHub 输入验证码。授权完成后生成常规 GitHub 凭据，可在仓库记录中选用。对已有凭据条目点击「重新登录」可刷新 Token 并保留原有绑定引用。自建 GitHub 实例请使用手动 Token；若组织启用了 OAuth App 访问限制，需由组织管理员批准。申请权限包括 `repo`、`read:org` 和 `workflow`；如需仅授权单个仓库，建议使用细粒度 Token（Fine-grained PAT）。
