#!/bin/bash
set -e

# Keep the allocation key out of setup subprocesses, child services and saved env.
: "${GRASP_RUNNER_GENERATION:?}" "${GRASP_RUNNER_INSTANCE:?}" "${GRASP_RUNNER_KEY:?}" "${GRASP_RUNNER_GATEWAY:?}" "${GRASP_RUNNER_POOL:?}"
export -n GRASP_RUNNER_KEY
mkdir -p /run/grasp-runtime

# 沙箱启动时配置运行环境和 Git 仓库，然后启动 SSH、code-server 和 ACP 桥接服务。
#
# Git 凭据（须在 clone 前完成）:
#   已配置的 GITHUB_TOKEN / GITLAB_TOKEN 都会注入 ~/.git-credentials 并登录 gh / glab，
#   不依赖当前 clone 仓库属于哪个平台。
#   HTTPS clone 仍按仓库 URL 的 host 匹配（github.com→GITHUB_TOKEN; gitlab.com→GITLAB_TOKEN;
#           自建实例通过 GITHUB_URL / GITLAB_URL 与 repo host 精确匹配）。
#   SSH   — 单独运行镜像时用 env GIT_SSH_*；id_rsa 600；known_hosts 按行追加。
#   平台启动时只下发 Git catalog（每个仓库自己的凭据），上面这些 env 不会出现。
# 主要环境变量：WORKSPACE_DIR, ROOT_PASSWORD, SSH_KEY, SKIP_INNER_DOCKER,
#   GIT_REPOS(多仓 name|url|branch), GIT_REPO_AUTHORS(逐仓提交作者 JSON),
#   GITHUB_TOKEN, GITHUB_URL, GITLAB_TOKEN, GITLAB_URL, GIT_SSH_PRIVATE_KEY, GIT_SSH_KNOWN_HOSTS（仅单独运行镜像）,
#   Git catalog and ConfigHome (staged by the image before startup),
#   AGENT_PROVIDER, ACP_BRIDGE_PASSWORD, ACP_BRIDGE_MODEL

# PVC subPath 挂上来的 /tmp 目录默认不是 1777；补 sticky bit，避免 mktemp/多用户写入失败。
chmod 1777 /tmp 2>/dev/null || true

# DinD：在容器内启动 Docker 守护进程（宿主机需 --privileged；SKIP_INNER_DOCKER=1 可跳过）
if command -v dockerd >/dev/null 2>&1 && [ "${SKIP_INNER_DOCKER:-0}" != "1" ]; then
  if ! docker info >/dev/null 2>&1; then
    mkdir -p /var/run /var/lib/docker /etc/docker
    INNER_SD="${INNER_DOCKER_STORAGE_DRIVER:-vfs}"
    if [ -n "$DOCKER_INSECURE_REGISTRIES" ]; then
      regs_json=$(echo "$DOCKER_INSECURE_REGISTRIES" | tr ',' '\n' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//' | grep -v '^$' | jq -R . | jq -s .)
    else
      regs_json='[]'
    fi
    jq -n \
      --arg sd "$INNER_SD" \
      --argjson regs "$regs_json" \
      '{ "storage-driver": $sd } + (if ($regs | length) > 0 then { "insecure-registries": $regs } else {} end)' \
      >/etc/docker/daemon.json
    dockerd --host=unix:///var/run/docker.sock >/var/log/dockerd.log 2>&1 &
    echo "等待 Docker 守护进程就绪..."
    for _ in $(seq 1 90); do
      docker info >/dev/null 2>&1 && break
      sleep 1
    done
    if ! docker info >/dev/null 2>&1; then
      echo "Docker 启动失败。请使用 --privileged 运行容器，或设置 SKIP_INNER_DOCKER=1 跳过内置 Docker。"
      tail -80 /var/log/dockerd.log 2>/dev/null || true
      exit 1
    fi
    echo "Docker 已就绪（docker / docker compose 可用）。"
  fi
fi

# 加载 Claude Code 环境
[ -f /etc/profile.d/claude.sh ] && . /etc/profile.d/claude.sh

# 默认密码是 toor，可以通过环境变量覆盖
PASSWORD=${ROOT_PASSWORD:-toor}
echo "root:${PASSWORD}" | chpasswd

# 默认工作目录 / code-server 端口
WORKSPACE_DIR=${WORKSPACE_DIR:-/root/workspace}
# Keep both sides of Git worktree links on dedicated mounts. File-backed
# sandboxes seal both mounts together before releasing their volume.
SOURCE_DIR="$(dirname -- "$WORKSPACE_DIR")/source"
if [[ "$WORKSPACE_DIR" == / || "$WORKSPACE_DIR" -ef "$SOURCE_DIR" || "$WORKSPACE_DIR" == "$SOURCE_DIR" ]]; then
    echo "Invalid workspace directory" >&2
    exit 1
fi
for dir in "$WORKSPACE_DIR" "$SOURCE_DIR"; do
    mkdir -p -- "$dir"
    if ! mountpoint -q -- "$dir"; then
        mount --bind -- "$dir" "$dir" 2>/dev/null || echo "Dedicated mount unavailable: $dir" >&2
    fi
done

# 提前解析 agent provider 与配置根：契约注入（默认落到 CONFIG_ROOT）与 backend 都要用。
# 未设置时回落 cursor。运行时 AGENT_PROVIDER 单活。
AGENT_PROVIDER=${AGENT_PROVIDER:-cursor}
case "$AGENT_PROVIDER" in
  cursor)                                         CONFIG_ROOT=${CONFIG_ROOT:-/root/.cursor} ;;
  claude_code)                                    CONFIG_ROOT=${CONFIG_ROOT:-/root/.claude} ;;
  codebuddy)                                      CONFIG_ROOT=${CONFIG_ROOT:-/root/.codebuddy} ;;
  opencode)                                       CONFIG_ROOT=${CONFIG_ROOT:-/root/.config/opencode} ;;
  deepseek_harness)                               CONFIG_ROOT=${CONFIG_ROOT:-/root/.dsh} ;;
  kimi_code)                                      CONFIG_ROOT=${CONFIG_ROOT:-/root/.kimi-code} ;;
  *)                                              CONFIG_ROOT=${CONFIG_ROOT:-/root/.$AGENT_PROVIDER} ;;
esac
export AGENT_PROVIDER CONFIG_ROOT

# --- Git credential helpers -------------------------------------------------

repo_scheme() {
    local url="$1"
    case "$url" in
        http://*|https://*) echo "https" ;;
        ssh://*)            echo "ssh" ;;
        *@*:*)              echo "ssh" ;;
        *)                  echo "unknown" ;;
    esac
}

repo_host() {
    local url="$1"
    local host=""
    case "$url" in
        http://*|https://*)
            host="${url#*://}"; host="${host%%/*}"; host="${host%%:*}" ;;
        ssh://*)
            host="${url#ssh://}"; host="${host#*@}"; host="${host%%/*}"; host="${host%%:*}" ;;
        *@*:*)
            host="${url#*@}"; host="${host%%:*}" ;;
    esac
    echo "$host"
}

url_host() {
    local u="$1"
    u="${u#http://}"; u="${u#https://}"; u="${u#ssh://}"; u="${u%%/*}"; u="${u%%:*}"
    echo "$u"
}

prepare_git_credentials_file() {
    mkdir -p /root
    if [ -d "/root/.git-credentials" ]; then
        rm -rf /root/.git-credentials
    fi
    git config --global credential.helper store
    if [ "${_GIT_CRED_RESET:-0}" != "1" ]; then
        rm -f /root/.git-credentials
        _GIT_CRED_RESET=1
    fi
    if ! { [ -f /root/.git-credentials ] && grep -qxF "$1" /root/.git-credentials; }; then
        echo "$1" >> /root/.git-credentials
    fi
    chmod 600 /root/.git-credentials
}

glab_auth_login() {
    local hostname="$1"
    local token="$2"
    command -v glab >/dev/null 2>&1 || return 0
    # 默认写入 ~/.config/glab-cli/config.yml。不要加 --use-keyring：沙箱没有可用密钥环。
    # 失败只记日志，不回滚已经写入的 git credential store，也不打印 token。
    if glab auth login --hostname "${hostname}" --token "${token}" --api-protocol https --git-protocol https; then
        echo "glab: 已使用 GITLAB_TOKEN 登录 ${hostname}"
    else
        echo "glab: 自动登录失败，请检查 GITLAB_TOKEN 或稍后手动登录 ${hostname}" >&2
    fi
}

gh_auth_login() {
    local hostname="$1"
    local token="$2"
    command -v gh >/dev/null 2>&1 || return 0
    # gh 2.96：GITHUB_TOKEN / GH_TOKEN 非空时拒绝把凭据写入配置（自建主机则是
    # GH_ENTERPRISE_TOKEN / GITHUB_ENTERPRISE_TOKEN），--insecure-storage 也不会执行到落盘。
    # 子进程清掉这些变量，token 只走标准输入，不进入 argv，也不写入本函数的日志。
    # --insecure-storage: 沙箱无系统凭据库，明文落到 ~/.config/gh/hosts.yml，
    # 后续不再携带上述变量的 shell 才能被 gh auth status 读成已登录。
    if printf '%s\n' "${token}" | {
        unset GITHUB_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GH_ENTERPRISE_TOKEN
        gh auth login --hostname "${hostname}" --with-token --insecure-storage
    }; then
        echo "gh: 已使用 GITHUB_TOKEN 登录 ${hostname}"
    else
        echo "gh: 自动登录失败，请检查 GITHUB_TOKEN 或稍后手动登录 ${hostname}" >&2
    fi
}

setup_https_credentials() {
    local clone_url="$1"
    local host
    host=$(repo_host "$clone_url")
    if [ -z "$host" ]; then
        echo "startup.sh: 无法解析仓库主机: ${clone_url}" >&2
        return 1
    fi

    local cred_line="" provider="" glab_host="" gh_cli_host=""

    if [ "$host" = "github.com" ] && [ -n "$GITHUB_TOKEN" ]; then
        cred_line="https://x-access-token:${GITHUB_TOKEN}@github.com"; provider="GitHub"; gh_cli_host="github.com"
    elif [ "$host" = "gitlab.com" ] && [ -n "$GITLAB_TOKEN" ]; then
        cred_line="https://oauth2:${GITLAB_TOKEN}@gitlab.com"; provider="GitLab"; glab_host="gitlab.com"
    elif [ -n "$GITHUB_URL" ] && [ -n "$GITHUB_TOKEN" ]; then
        local ghe_host; ghe_host=$(url_host "$GITHUB_URL")
        if [ "$host" = "$ghe_host" ]; then
            cred_line="https://x-access-token:${GITHUB_TOKEN}@${host}"; provider="GitHub (self-hosted)"; gh_cli_host="$ghe_host"
        fi
    elif [ -n "$GITLAB_TOKEN" ]; then
        local gl_url="${GITLAB_URL:-https://gitlab.com}"
        local gl_host; gl_host=$(url_host "$gl_url")
        if [ "$host" = "$gl_host" ]; then
            cred_line="https://oauth2:${GITLAB_TOKEN}@${host}"; provider="GitLab"; glab_host="$gl_host"
        fi
    fi

    if [ -n "$cred_line" ]; then
        prepare_git_credentials_file "$cred_line" || return 1
        echo "Git ${provider} HTTPS token configured for ${host}"
        [ -n "$gh_cli_host" ] && gh_auth_login "$gh_cli_host" "$GITHUB_TOKEN"
        [ -n "$glab_host" ] && glab_auth_login "$glab_host" "$GITLAB_TOKEN"
        return 0
    fi

    # Public HTTPS checkouts require no credential. Git reports an error if
    # the remote actually requires authentication.
    return 0
}

setup_ssh_credentials() {
    local clone_url="$1"
    local host; host=$(repo_host "$clone_url")

    # Prefer files already applied from meta inject / prior env write.
    local has_key=0 has_hosts=0
    if [ -f /root/.ssh/id_rsa ] && [ -s /root/.ssh/id_rsa ]; then
        has_key=1
    fi
    if [ -f /root/.ssh/known_hosts ] && [ -s /root/.ssh/known_hosts ]; then
        has_hosts=1
    fi

    if [ "$has_key" != "1" ] && [ -z "$GIT_SSH_PRIVATE_KEY" ]; then
        echo "startup.sh: SSH repo_url 需要私钥 (平台凭据注入或 GIT_SSH_PRIVATE_KEY; host=${host:-unknown})" >&2
        return 1
    fi
    if [ "$has_hosts" != "1" ] && [ -z "$GIT_SSH_KNOWN_HOSTS" ]; then
        echo "startup.sh: SSH repo_url 需要 known_hosts (平台凭据注入或 GIT_SSH_KNOWN_HOSTS; host=${host:-unknown})" >&2
        echo "  获取指纹示例: ssh-keyscan -t ed25519,rsa ${host}" >&2
        return 1
    fi

    mkdir -p /root/.ssh
    chmod 700 /root/.ssh
    # id_rsa: whole-file write when env provides it (does not concatenate PEMs).
    if [ -n "$GIT_SSH_PRIVATE_KEY" ]; then
        cat > /root/.ssh/id_rsa <<EOF
${GIT_SSH_PRIVATE_KEY}
EOF
        chmod 600 /root/.ssh/id_rsa
    fi
    # known_hosts: append unique lines when env provides content.
    if [ -n "$GIT_SSH_KNOWN_HOSTS" ]; then
        touch /root/.ssh/known_hosts
        while IFS= read -r _kh_line || [ -n "$_kh_line" ]; do
            [ -n "$_kh_line" ] || continue
            grep -qxF "$_kh_line" /root/.ssh/known_hosts 2>/dev/null || printf '%s\n' "$_kh_line" >> /root/.ssh/known_hosts
        done <<EOF
${GIT_SSH_KNOWN_HOSTS}
EOF
        unset _kh_line
        chmod 644 /root/.ssh/known_hosts
    fi
    if [ -f /root/.ssh/id_rsa ]; then
        chmod 600 /root/.ssh/id_rsa
    fi
    echo "Git SSH credentials configured for ${host:-ssh remote}"
    return 0
}

# 按 GITLAB_URL 注入 GitLab 凭据并 glab auth login。
# 未提供 GITLAB_URL 时默认 gitlab.com（与 GitHub 默认 github.com 对称）。
# 若 GITLAB_URL 误指向 GitHub / GITHUB_URL host（例如服务端从 GitHub 仓推导），回退 gitlab.com。
setup_bare_gitlab_credentials() {
    local gitlab_url="${GITLAB_URL:-https://gitlab.com}"
    local gitlab_host; gitlab_host=$(url_host "$gitlab_url")
    local github_host="github.com"
    if [ -n "$GITHUB_URL" ]; then
        github_host=$(url_host "$GITHUB_URL")
    fi
    if [ "$gitlab_host" = "github.com" ] || [ "$gitlab_host" = "$github_host" ]; then
        gitlab_url="https://gitlab.com"
        gitlab_host="gitlab.com"
    fi
    prepare_git_credentials_file "https://oauth2:${GITLAB_TOKEN}@${gitlab_host}"
    echo "GitLab token configured successfully for ${gitlab_url}"
    glab_auth_login "$gitlab_host" "$GITLAB_TOKEN"
}

# 按 GITHUB_URL 注入 GitHub 凭据并 gh auth login。
# 未提供 GITHUB_URL 时默认 github.com（与公开 GitHub 场景对齐）。
setup_bare_github_credentials() {
    local github_host="github.com"
    if [ -n "$GITHUB_URL" ]; then
        github_host=$(url_host "$GITHUB_URL")
    fi
    prepare_git_credentials_file "https://x-access-token:${GITHUB_TOKEN}@${github_host}"
    echo "GitHub token configured successfully for ${github_host}"
    gh_auth_login "$github_host" "$GITHUB_TOKEN"
}

setup_repo_credentials() {
    local url="$1"
    case "$(repo_scheme "$url")" in
        https) setup_https_credentials "$url" || return 1 ;;
        # SSH: 缺私钥/known_hosts 必须 fail-fast（验收 f4），不可 || true 软吞。
        ssh)
            if ! setup_ssh_credentials "$url"; then
                echo "startup.sh: SSH 凭据校验失败，fail-fast (url=${url})" >&2
                return 1
            fi
            ;;
        *)     echo "startup.sh: 无法识别 clone url scheme: ${url}" >&2 ;;
    esac
}

# 先按仓库 URL 配置 clone 所需凭据，再为所有已配置 token 补齐对端平台。
# A public HTTPS checkout may be anonymous. Credential setup errors abort startup.
# 末尾必须 return 0：set -e 下函数最后一行若是 `[ -n "$empty" ] && ...` 会以 1 退出，
# 导致 startup.sh 在 glab 配置后直接崩掉（remote-dev 只注入 GITLAB_TOKEN 时必现）。
configure_git_credentials() {
    # The explicit catalog owns both Git transport and per-host CLI defaults.
    # A managed guest uses only the selected accounts, even for an empty catalog.
    [ "${_GIT_CATALOG_CONFIGURED:-0}" = "1" ] && return 0
    if [ -n "$GIT_REPOS" ]; then
        IFS=',' read -ra _entries <<< "$GIT_REPOS"
        for _entry in "${_entries[@]}"; do
            [ -n "$_entry" ] || continue
            IFS='|' read -r _name _url _branch <<< "$_entry"
            if [ -n "$_url" ]; then
                setup_repo_credentials "$_url" || return 1
            fi
        done
        unset _entries _entry _name _url _branch
    fi
    if [ -n "$GITLAB_TOKEN" ]; then
        setup_bare_gitlab_credentials
    fi
    if [ -n "$GITHUB_TOKEN" ]; then
        setup_bare_github_credentials
    fi
    return 0
}

# New selections are file-only, including an empty manifest used to explicitly
# remove all Git permissions. A helper resolves every HTTPS/SSH request once.
configure_git_catalog() {
    local src="$1"
    [ -f "$src/manifest.json" ] || return 0
    local credential_home="${GIT_CREDENTIAL_HOME:-/root}"
    local helper="${GRASP_GIT_CREDENTIAL_HELPER:-$(dirname "${BASH_SOURCE[0]}")/git-credentials.py}"
    unset GITHUB_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GH_ENTERPRISE_TOKEN GITLAB_TOKEN GLAB_TOKEN GITLAB_ACCESS_TOKEN
    unset GITHUB_URL GITLAB_URL GIT_SSH_PRIVATE_KEY GIT_SSH_KNOWN_HOSTS GIT_SSH_COMMAND GIT_SSH SSH_AUTH_SOCK
    rm -rf "$credential_home/.git-credentials" "$credential_home/.grasp/repo-credentials" \
      "$credential_home/.ssh/id_rsa" "$credential_home/.ssh/known_hosts" "$credential_home/.ssh/grasp_repos_config" \
      "$credential_home/.config/gh/hosts.yml" "$credential_home/.config/glab-cli/config.yml"
    rm -f "$credential_home"/.ssh/grasp-repo-*
    git config --global --remove-section credential 2>/dev/null || true
    git config --global --get-regexp '^credential\..*\.helper$' 2>/dev/null | awk '{print $1}' | sort -u |
      while IFS= read -r key; do git config --global --unset-all "$key" 2>/dev/null || true; done
    git config --global --get-regexp '^url\..*grasp-repo-.*\.insteadof$' 2>/dev/null | awk '{print $1}' | sort -u |
      while IFS= read -r key; do git config --global --unset-all "$key" 2>/dev/null || true; done
    python3 "$helper" install "$src" "$credential_home" || return 1
    _GIT_CATALOG_CONFIGURED=1
    return 0
}

repo_name_from_url() {
    local u="${1%/}"
    u="${u##*[:/]}"
    printf '%s' "${u%.git}"
}

# Base checkouts and linked worktrees share this check. Only initialize a
# missing or empty directory. Never reset the branch of an existing checkout.
prepare_repo_checkout() {
    local dest="$1" url="$2" branch="$3" current origin
    if [ -L "$dest" ] || [ -L "$dest/.git" ]; then
        echo "Refusing a repository symlink: $dest" >&2
        return 1
    fi
    if [ -f "$dest/.git" ] || [ -d "$dest/.git" ]; then
        current=$(git -C "$dest" rev-parse --show-toplevel) || return 1
        origin=$(git -C "$dest" config --get remote.origin.url) || return 1
        if [ "$current" != "$(cd "$dest" && pwd -P)" ] || [ "$origin" != "$url" ]; then
            echo "Existing checkout does not match repository: $dest" >&2
            return 1
        fi
        return 0
    fi
    # Select the initial branch during clone. A failed checkout after a
    # default clone would leave a valid-looking repository for the next retry.
    # Git also refuses nonempty directories and preserves pre-existing files.
    if [ -n "$branch" ]; then
        # --branch also accepts tags. A tag left behind after branch deletion
        # must not silently turn a shared workspace into a detached checkout.
        if ! git check-ref-format "refs/heads/$branch" ||
            ! git ls-remote --exit-code --heads -- "$url" "refs/heads/$branch" >/dev/null; then
            echo "Cannot resolve repository branch: $branch" >&2
            return 1
        fi
        git clone --branch "$branch" -- "$url" "$dest"
    else
        git clone -- "$url" "$dest"
    fi
}

# GIT_REPO_AUTHORS 是 JSON 数组 [{"name","userName","userEmail"}]，name 为克隆目录名。
# 命中的仓库写入自己的 user.name / user.email，未配置的字段沿用全局默认。
apply_repo_author() {
    [ -n "${GIT_REPO_AUTHORS:-}" ] || return 0
    python3 - "$1" "$2" "$GIT_REPO_AUTHORS" <<'PY' || echo "无法设置仓库 $1 的提交作者" >&2
import json, subprocess, sys
name, dest, authors = sys.argv[1], sys.argv[2], sys.argv[3]
for author in json.loads(authors or "[]"):
    if not isinstance(author, dict) or author.get("name") != name:
        continue
    for key, field in (("user.name", "userName"), ("user.email", "userEmail")):
        value = author.get(field)
        if isinstance(value, str) and value.strip():
            subprocess.run(["git", "-C", dest, "config", key, value.strip()], check=True)
PY
    return 0
}

# Run hooks only after the entire batch is installed.
if [ -d /root/.sandbox/init.d ]; then
    for _hook in $(ls -1 /root/.sandbox/init.d/*.sh 2>/dev/null | sort); do
        [ -r "$_hook" ] || continue
        echo "契约注入：执行启动钩子 ${_hook}"
        # shellcheck disable=SC1090
        . "$_hook" || echo "inject: 钩子非零退出（忽略）${_hook}" >&2
    done
    unset _hook
fi


# --- 凭据配置（clone 前；此时 Git catalog 与 Token env 均已就绪）----------------
# 仓库只提供 GIT_REPOS 克隆清单。访问凭据只来自平台下发的 catalog（每个仓库自己的凭据），旧的逐仓库授权文件在 catalog 安装时清掉。
if [ -n "${GRASP_GIT_STAGE:-}" ]; then
    configure_git_catalog "$GRASP_GIT_STAGE/git" || exit 1
    rm -rf "$GRASP_GIT_STAGE"
    unset GRASP_GIT_STAGE
fi
configure_git_credentials

# 配置 Git 用户信息（通用中性默认，可由环境变量覆盖）
GIT_USER_EMAIL=${GIT_USER_EMAIL:-sandbox@localhost}
GIT_USER_NAME=${GIT_USER_NAME:-sandbox}
git config --global user.email "${GIT_USER_EMAIL}"
git config --global user.name "${GIT_USER_NAME}"
echo "Git user configured: ${GIT_USER_NAME} <${GIT_USER_EMAIL}>"

# --- 克隆代码仓库 -----------------------------------------------------------
configure_repositories() {
    local manifest_dir="$1" _entries _entry _manifest _name _url _branch _dest _entry_json
    if [ -n "$GIT_REPOS" ]; then
        # 多仓平级布局：每个仓库（即使只有一个）clone 到 $SOURCE_DIR/<name>/，
        # 并写 "$manifest_dir/repos.json" 记录已克隆仓库清单（name+path，供业务方/工具发现）。
        mkdir -p "$SOURCE_DIR" "$manifest_dir"
        _manifest=""
        IFS=',' read -ra _entries <<< "$GIT_REPOS"
        for _entry in "${_entries[@]}"; do
            [ -n "$_entry" ] || continue
            IFS='|' read -r _name _url _branch <<< "$_entry"
            [ -n "$_url" ] || continue
            [ -n "$_name" ] || _name=$(repo_name_from_url "$_url")
            [ -n "$_name" ] || continue
            # 防御：仓名用作平级子目录名,拒绝路径分隔符与 . / .. 以防逃逸 SOURCE_DIR
            case "$_name" in
                */*|*\\*|.|..) echo "startup.sh: 跳过不安全的仓名: ${_name}" >&2; continue ;;
            esac
            _dest="$SOURCE_DIR/$_name"
            if ! prepare_repo_checkout "$_dest" "$_url" "$_branch"; then
                echo "startup.sh: clone ${_name} 失败，fail-fast" >&2
                exit 1
            fi
            if git -C "$_dest" rev-parse --git-dir >/dev/null 2>&1; then
                apply_repo_author "$_name" "$_dest"
                _entry_json="{\"name\":\"$_name\",\"path\":\"$_dest\"}"
                if [ -n "$_manifest" ]; then _manifest="$_manifest,$_entry_json"; else _manifest="$_entry_json"; fi
            fi
        done
        printf '[%s]' "$_manifest" > "$manifest_dir/repos.json"
        echo "Recorded repo manifest: $(cat "$manifest_dir/repos.json")"
    else
        mkdir -p "$WORKSPACE_DIR"
        echo "Using workspace directory: ${WORKSPACE_DIR}"
    fi
}
configure_repositories /root/.sandbox

# 配置 code-server：密码登录（默认 ROOT_PASSWORD）
mkdir -p /root/.config/code-server
cat > /root/.config/code-server/config.yaml <<EOF
auth: password
password: ${PASSWORD}
cert: false
EOF

# 降低 code-server 文件监视对 inotify 的消耗
mkdir -p /root/.local/share/code-server/User
cat > /root/.local/share/code-server/User/settings.json <<'EOF'
{
  "files.watcherExclude": {
    "**/.git/objects/**": true,
    "**/.git/subtree-cache/**": true,
    "**/node_modules/**": true,
    "**/dist/**": true,
    "**/build/**": true,
    "**/out/**": true,
    "**/target/**": true,
    "**/.gradle/**": true,
    "**/vendor/**": true,
    "**/.venv/**": true,
    "**/venv/**": true,
    "**/__pycache__/**": true,
    "**/.cache/**": true,
    "/ms-playwright/**": true,
    "/root/go/pkg/**": true
  }
}
EOF

# 加载 Agent CLI 与开发工具 PATH（/root/.local/bin、Go / Java 等），确保 code-server 及其子进程也可见
[ -f /etc/profile.d/agent-path.sh ] && . /etc/profile.d/agent-path.sh
[ -f /etc/profile.d/devtools-path.sh ] && . /etc/profile.d/devtools-path.sh

# SSH 会话（Web 终端 `bash -i`、ExecScript）既不继承容器 ENV，也不是登录 shell，
# PATH 只来自 pam_env 读取的 /etc/environment。启动 sshd 前把完整 PATH 写进去，
# 否则 /root/.local/bin 下的 agent / claude / trae-cli 等命令在终端里找不到。
persist_session_path() {
    local file="${1:-/etc/environment}"
    local staged
    staged="$(mktemp "${file}.grasp.XXXXXX")" || return 1
    if ! { grep -v '^PATH=' "$file" 2>/dev/null; printf 'PATH="%s"\n' "$PATH"; } >"$staged" ||
       ! chmod 644 "$staged" ||
       ! mv -f -- "$staged" "$file"; then
        rm -f -- "$staged"
        return 1
    fi
}
persist_session_path || echo "WARN: 写入 /etc/environment PATH 失败，SSH 终端可能找不到 Agent CLI"

# Grasp always sets a nonempty root password above. Imported environment
# templates may enable empty passwords, which makes SSH's initial "none" probe
# hit PAM's failed-password delay before a valid public key is even offered.
configure_sshd_password_policy() {
    local config="${1:-/etc/ssh/sshd_config}"
    local directive='PermitEmptyPasswords no # Grasp-managed: root has a password'
    local staged
    [ "$(head -n 1 "$config")" = "$directive" ] && return 0
    staged="$(mktemp "${config}.grasp.XXXXXX")" || return 1
    # OpenSSH uses the first value, including values from Include files. Put
    # this policy before any template Includes; keep all other auth settings.
    if ! { printf '%s\n' "$directive"; cat "$config"; } >"$staged" ||
       ! chmod --reference="$config" "$staged" ||
       ! chown --reference="$config" "$staged" ||
       ! mv -f -- "$staged" "$config"; then
        rm -f -- "$staged"
        return 1
    fi
}

# 配置 SSH 免密登录（如果提供了 SSH_KEY），并启动 SSH 服务
if [ -n "$SSH_KEY" ]; then
    echo "Configuring SSH key for passwordless login..."
    mkdir -p /root/.ssh
    chmod 700 /root/.ssh
    echo "$SSH_KEY" >> /root/.ssh/authorized_keys
    chmod 600 /root/.ssh/authorized_keys
    chown -R root:root /root/.ssh
    echo "SSH key configured successfully"
fi
configure_sshd_password_policy
if service ssh status >/dev/null 2>&1; then service ssh stop; fi
# A systemd-managed ssh.service removes its RuntimeDirectory on stop.
# The Runner starts sshd in inetd mode and needs the directory again.
install -d -m 0755 /run/sshd
ssh-keygen -A
/usr/sbin/sshd -t

# The backend reads and writes the clipboard on the preview's X11 display.
export DISPLAY="${DISPLAY:-:99}"

# 预览栈（headed Chromium + CDP:9222 + vnc-ws:6080 画面与声音；桌面镜像另起桌面壳）始终启动。
# 浏览器 MCP 等全部 MCP 由平台写入的 $CONFIG_ROOT/mcp.json 决定，这里不改写。
if [ -x /usr/local/bin/vnc-preview.sh ]; then
  echo "启动沙箱内预览栈…"
  /usr/local/bin/vnc-preview.sh &
else
  echo "未找到 vnc-preview.sh，跳过画面预览（backend 照常启动）" >&2
fi

# The guest only accepts named service streams over its registered link.
export WORKSPACE_DIR
chmod 700 /run/grasp-runtime
"$(dirname "${BASH_SOURCE[0]}")/services.sh" start memory-cap || echo "memory-cap failed" >&2
cd "$WORKSPACE_DIR"
export GRASP_RUNNER_KEY
exec "${GRASP_RUNTIME_BIN_DIR:-/usr/local/bin}/backend" -gin-mode release -web "${GRASP_RUNTIME_SHARE_DIR:-/usr/local/share/backend}/web"
