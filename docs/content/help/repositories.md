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
2. 打开「设置 → 仓库」（`/settings/repositories`）新增记录，填写仓库 URL 并选择协议与主机匹配的凭据（公开仓库可不选凭据）。
3. 填写默认分支与提交身份，然后在[项目或子工作区](/guide/workspaces/)中选择仓库。

| 仓库字段 | 作用 |
| --- | --- |
| 名称 | 在项目与子工作区的仓库列表中标识仓库。 |
| URL | 指定克隆地址，并用于校验所选凭据的主机与协议是否匹配。 |
| 默认分支 | 新建项目时预填，可以按仓库修改。清空后按远端默认分支（`HEAD`）签出。 |
| 凭据 | 控制沙箱访问该仓库时使用的账号；凭据撤销或删除后，新启动的运行可能克隆失败。 |
| 提交用户名和邮箱 | 设置该仓库内的 Git 提交署名。 |

## 运行时如何使用 {#at-runtime}

创建项目时保存仓库列表、地址与分支。已有目录里的代码和修改会保留。需要独立分支时，可创建子工作区，为每个仓库选择起点。

在沙箱终端执行以下命令，可核对当前目录的分支与提交署名：

```bash
git status --short --branch
git config --get user.name
git config --get user.email
```

### 授权如何进入沙箱 {#injection}

沙箱首次启动或恢复时会重新读取已绑定仓库的凭据与提交身份。一个项目内的会话共用 Git 环境，在同一目录执行 `git config` 或切换分支会影响其他会话。

- Token、SSH 私钥与 `known_hosts` 写入 `~/.grasp/git-credentials/`，目录权限 `700`，文件权限 `600`。沙箱内不注入全局 Token 环境变量。
- Git 的 `credential.helper` 与 `core.sshCommand` 指向同一套凭据助手（credential helper），`gh` 和 `glab` 也按相同规则配置。每次请求按仓库地址严格匹配单一身份：**仓库 URL 完全匹配**优先，其次为**主机**匹配，最后是不限主机的 SSH 密钥。认证失败不会自动回退至其他账号重试。
- SSH 必须配置 `known_hosts`，不会自动接受未知主机指纹。Gitea、Bitbucket 等平台的 HTTPS 暂不支持 Token 注入，请改用 SSH。
- 仓库克隆到 `<工作区>/<仓库名>/`，提交用户名与邮箱写入各仓库本地的 Git 配置，同一沙箱内的多个仓库可使用不同署名。

若克隆失败，请先核对仓库地址、凭据 Host 与协议，再确认账号具备访问权限。更新凭据后，按界面提示重开会话或重试初始化即可。

## 用 GitHub 登录 {#github-login}

管理员为自建 GitHub OAuth App 开启 **Device Flow** 后，可通过 `github.oauth_client_id` 或 `GRASP_GITHUB_OAUTH_CLIENT_ID` 配置 Client ID 并重启 Grasp，详见[部署配置](/help/configuration/#other-options)。

添加 `github.com` 凭据时，选择「用 GitHub 登录」并按提示前往 GitHub 输入验证码。授权完成后生成常规 GitHub 凭据，可在仓库记录中选用。对已有凭据条目点击「重新登录」可刷新 Token 并保留原有绑定引用。自建 GitHub 实例请使用手动 Token；若组织启用了 OAuth App 访问限制，需由组织管理员批准。申请权限包括 `repo`、`read:org` 和 `workflow`；如需仅授权单个仓库，建议使用细粒度 Token（Fine-grained PAT）。
