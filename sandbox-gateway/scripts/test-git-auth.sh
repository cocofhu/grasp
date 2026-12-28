#!/usr/bin/env bash
# Unit smoke for startup.sh Git HTTPS credential + gh/glab auth helpers.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STARTUP="$ROOT/sandbox/scripts/startup.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# Extract helpers from repo_scheme through configure_git_credentials (inclusive).
START=$(grep -n '^repo_scheme()' "$STARTUP" | head -1 | cut -d: -f1)
END=$(awk -v s="$START" 'NR>s && /^repo_name_from_url\(\)/ {print NR-1; exit}' "$STARTUP")
sed -n "${START},${END}p" "$STARTUP" >"$TMP/git-auth.sh"

# HOME-scoped mocks so we never touch the real ~/.config/gh or git creds.
export HOME="$TMP/home"
mkdir -p "$HOME/bin" "$HOME"
export GIT_CONFIG_GLOBAL="$TMP/gitconfig"
export GIT_CONFIG_NOSYSTEM=1
unset GIT_CONFIG GIT_CONFIG_SYSTEM GIT_CONFIG_COUNT
touch "$GIT_CONFIG_GLOBAL"
# Prefer mocks over any host-installed gh/glab.
export PATH="$HOME/bin:$PATH"

# Fake gh/glab: record argv + stdin token; succeed unless FAIL_*=1.
# gh 2.96 refuses to store credentials while a token env var is non-empty, so the
# mock does too. Success therefore requires gh_auth_login to clear them in the child.
cat >"$HOME/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
: "${HOME:?}"
mkdir -p "$HOME"
printf 'argv:%s\n' "$*" >"$HOME/gh.last"
cat >"$HOME/gh.token"
: >"$HOME/gh.env"
blocked=""
for v in GITHUB_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GH_ENTERPRISE_TOKEN; do
  if [ -n "${!v:-}" ]; then
    printf '%s=set\n' "$v" >>"$HOME/gh.env"
    blocked=1
  else
    printf '%s=cleared\n' "$v" >>"$HOME/gh.env"
  fi
done
if [ -n "$blocked" ]; then
  echo "The value of the GITHUB_TOKEN environment variable is being used for authentication." >&2
  echo "To have GitHub CLI store credentials instead, first clear the value from the environment." >&2
  exit 1
fi
if [ "${FAIL_GH:-0}" = "1" ]; then
  echo "mock gh: forced failure" >&2
  exit 1
fi
exit 0
EOF
chmod +x "$HOME/bin/gh"

cat >"$HOME/bin/glab" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
: "${HOME:?}"
mkdir -p "$HOME"
printf 'argv:%s\n' "$*" >"$HOME/glab.last"
if [ "${FAIL_GLAB:-0}" = "1" ]; then
  echo "mock glab: forced failure" >&2
  exit 1
fi
exit 0
EOF
chmod +x "$HOME/bin/glab"

# Helpers hardcode /root/.git-credentials — rewrite to TMP for the test sandbox.
sed -i 's|/root|'"$TMP/root"'|g' "$TMP/git-auth.sh"
mkdir -p "$TMP/root"

# shellcheck disable=SC1091
source "$TMP/git-auth.sh"

# gh 成功路径必须带明文持久化，且子进程不得继承 token 环境变量
#（gh 2.96 在 GITHUB_TOKEN/GH_TOKEN 仍导出时拒绝写入 hosts.yml）。
# glab 必须写配置文件且不得走密钥环。
assert_gh_plaintext_login() {
  local host="$1"
  grep -q "argv:auth login --hostname ${host} --with-token --insecure-storage" "$HOME/gh.last" \
    || { echo "FAIL: gh auth login for ${host} must use --with-token --insecure-storage" >&2; exit 1; }
  local v
  for v in GITHUB_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GH_ENTERPRISE_TOKEN; do
    grep -qx "${v}=cleared" "$HOME/gh.env" \
      || { echo "FAIL: gh child still inherits ${v}; gh 2.96 will not write hosts.yml" >&2; exit 1; }
  done
}

assert_glab_file_store() {
  local host="$1"
  local token="$2"
  grep -q "argv:auth login --hostname ${host} --token ${token} --api-protocol https --git-protocol https" "$HOME/glab.last" \
    || { echo "FAIL: glab auth login for ${host} must keep file-store flags" >&2; exit 1; }
  if grep -q -- '--use-keyring' "$HOME/glab.last"; then
    echo "FAIL: glab auth login must not pass --use-keyring" >&2
    exit 1
  fi
}

# Export the way the sandbox does. gh 2.96 will not write hosts.yml while any of
# these is non-empty in the gh process; gh_auth_login must clear them and keep
# the token on stdin only.
export GITHUB_TOKEN GH_TOKEN GITHUB_ENTERPRISE_TOKEN GH_ENTERPRISE_TOKEN
GITHUB_TOKEN="ghp_test_token"
GH_TOKEN="gh_env_should_not_leak"
GITHUB_ENTERPRISE_TOKEN="ghe_env_should_not_leak"
GH_ENTERPRISE_TOKEN="ghee_env_should_not_leak"
GITLAB_TOKEN=""
GITHUB_URL=""
GITLAB_URL=""
rm -f "$TMP/root/.git-credentials" "$HOME/gh.last" "$HOME/gh.token" "$HOME/gh.env"

setup_https_credentials "https://github.com/cocofhu/grasp.git"
grep -q 'x-access-token:ghp_test_token@github.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login github.com
grep -qx 'ghp_test_token' "$HOME/gh.token"
echo "OK: github.com HTTPS + gh auth login (token env cleared in gh child)"

rm -f "$HOME/gh.last" "$HOME/gh.token" "$TMP/root/.git-credentials"
GITHUB_TOKEN="ghe_token"
GITHUB_URL="https://ghe.example.com"
setup_https_credentials "https://ghe.example.com/org/repo.git"
grep -q 'x-access-token:ghe_token@ghe.example.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login ghe.example.com
echo "OK: GITHUB_URL self-hosted + gh auth login"

rm -f "$HOME/gh.last" "$HOME/gh.token" "$TMP/root/.git-credentials"
GITHUB_TOKEN="bare_token"
GITHUB_URL=""
setup_bare_github_credentials
grep -q 'x-access-token:bare_token@github.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login github.com
echo "OK: bare GITHUB_TOKEN defaults to github.com"

rm -f "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN=""
GITLAB_TOKEN="glpat_test"
GITLAB_URL="https://gitlab.com"
setup_https_credentials "https://gitlab.com/group/project.git"
grep -q 'oauth2:glpat_test@gitlab.com' "$TMP/root/.git-credentials"
assert_glab_file_store gitlab.com glpat_test
echo "OK: gitlab.com HTTPS + glab auth login"

# gh auth failure must not roll back HTTPS credential injection, and the log must say gh is not logged in.
export FAIL_GH=1
rm -f "$HOME/gh.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN="still_ok"
GITLAB_TOKEN=""
GITHUB_URL=""
gh_fail_out="$TMP/gh-fail.out"
gh_fail_err="$TMP/gh-fail.err"
setup_https_credentials "https://github.com/cocofhu/grasp.git" >"$gh_fail_out" 2>"$gh_fail_err"
grep -q 'x-access-token:still_ok@github.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login github.com
grep -q 'gh: 自动登录失败' "$gh_fail_err"
if grep -q 'still_ok' "$gh_fail_out" "$gh_fail_err"; then
  echo "FAIL: gh failure path must not print the token" >&2
  exit 1
fi
unset FAIL_GH
echo "OK: gh auth failure is non-fatal for HTTPS creds"

# glab auth failure must not roll back git credentials or abort startup.
export FAIL_GLAB=1
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN=""
GITLAB_TOKEN="glpat_fail"
GITHUB_URL=""
GITLAB_URL="https://gitlab.com"
GIT_REPOS="proj|https://gitlab.com/group/project.git|main"
_GIT_CRED_RESET=0
glab_fail_out="$TMP/glab-fail.out"
glab_fail_err="$TMP/glab-fail.err"
configure_git_credentials >"$glab_fail_out" 2>"$glab_fail_err"
grep -q 'oauth2:glpat_fail@gitlab.com' "$TMP/root/.git-credentials"
assert_glab_file_store gitlab.com glpat_fail
grep -q 'glab: 自动登录失败' "$glab_fail_err"
if grep -q 'glpat_fail' "$glab_fail_out" "$glab_fail_err"; then
  echo "FAIL: glab failure path must not print the token" >&2
  exit 1
fi
if [ -f "$HOME/gh.last" ]; then
  echo "FAIL: GitLab-only FAIL_GLAB should not invoke gh" >&2
  exit 1
fi
unset FAIL_GLAB
echo "OK: FAIL_GLAB=1 keeps git credentials and does not abort"

# Dual tokens: cloning GitLab still configures GitHub.
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN="gh_dual"
GITLAB_TOKEN="gl_dual"
GITHUB_URL=""
GITLAB_URL="https://gitlab.com"
GIT_REPOS="proj|https://gitlab.com/group/project.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
grep -q 'oauth2:gl_dual@gitlab.com' "$TMP/root/.git-credentials"
grep -q 'x-access-token:gh_dual@github.com' "$TMP/root/.git-credentials"
assert_glab_file_store gitlab.com gl_dual
assert_gh_plaintext_login github.com
echo "OK: dual tokens + GitLab clone configures both platforms"

# Dual tokens: cloning GitHub still configures GitLab.
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN="gh_dual"
GITLAB_TOKEN="gl_dual"
GITHUB_URL=""
GITLAB_URL=""
GIT_REPOS="app|https://github.com/acme/app.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
grep -q 'x-access-token:gh_dual@github.com' "$TMP/root/.git-credentials"
grep -q 'oauth2:gl_dual@gitlab.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login github.com
assert_glab_file_store gitlab.com gl_dual
echo "OK: dual tokens + GitHub clone configures both platforms"

# Mis-derived GITLAB_URL=https://github.com must not write GitLab token onto github.com.
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN="gh_dual"
GITLAB_TOKEN="gl_dual"
GITHUB_URL=""
GITLAB_URL="https://github.com"
GIT_REPOS="app|https://github.com/acme/app.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
grep -q 'x-access-token:gh_dual@github.com' "$TMP/root/.git-credentials"
grep -q 'oauth2:gl_dual@gitlab.com' "$TMP/root/.git-credentials"
if grep -q 'oauth2:.*@github.com' "$TMP/root/.git-credentials"; then
  echo "FAIL: GitLab token must not be written onto github.com" >&2
  exit 1
fi
echo "OK: mis-derived GITLAB_URL=https://github.com falls back to gitlab.com"

# Single-sided tokens must not abort under set -e (function last-line && pitfall).
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN=""
GITLAB_TOKEN="gl_only"
GITHUB_URL=""
GITLAB_URL="https://git.example.com"
GIT_REPOS="api|https://git.example.com/team/api.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
grep -q 'oauth2:gl_only@git.example.com' "$TMP/root/.git-credentials"
assert_glab_file_store git.example.com gl_only
if [ -f "$HOME/gh.last" ]; then
  echo "FAIL: GitLab-only should not invoke gh" >&2
  exit 1
fi
echo "OK: GitLab-only token + GitLab clone does not abort"

rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN="gh_only"
GITLAB_TOKEN=""
GITHUB_URL=""
GITLAB_URL=""
GIT_REPOS="app|https://github.com/acme/app.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
grep -q 'x-access-token:gh_only@github.com' "$TMP/root/.git-credentials"
assert_gh_plaintext_login github.com
if [ -f "$HOME/glab.last" ]; then
  echo "FAIL: GitHub-only should not invoke glab" >&2
  exit 1
fi
echo "OK: GitHub-only token + GitHub clone does not abort"

rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN=""
GITLAB_TOKEN=""
GITHUB_URL=""
GITLAB_URL=""
GIT_REPOS="pub|https://example.com/pub.git|"
_GIT_CRED_RESET=0
configure_git_credentials
echo "OK: empty tokens + GIT_REPOS does not abort"

# Anonymous public HTTPS is distinct from a configuration error.
if ( GIT_REPOS='bad|https:///missing-host|'; configure_git_credentials ) 2>/dev/null; then
  echo "FAIL: ignored invalid HTTPS remote" >&2
  exit 1
fi
if ( prepare_git_credentials_file() { return 1; }
     GITHUB_TOKEN="fixture"; GIT_REPOS="app|https://github.com/acme/app.git|main"; configure_git_credentials ); then
  echo "FAIL: ignored credential setup failure" >&2
  exit 1
fi
( GITLAB_TOKEN="fixture"; GITLAB_URL=""; setup_https_credentials "https://example.com/pub.git" )
if [ -s "$TMP/root/.git-credentials" ]; then
  echo "FAIL: implicit host picked for standalone HTTPS checkout" >&2
  exit 1
fi
echo "OK: only explicitly configured hosts use standalone Git credentials"

rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
GITHUB_TOKEN=""
GITLAB_TOKEN=""
GIT_REPOS=""
_GIT_CRED_RESET=0
configure_git_credentials
echo "OK: empty tokens without repos does not abort"

# Old explicit per-repository grants are wiped. The Agent catalog is the only
# Git identity, and a plain GIT_REPOS list does not revive those files.
rm -f "$HOME/gh.last" "$HOME/gh.token" "$HOME/glab.last" "$TMP/root/.git-credentials"
: >"$GIT_CONFIG_GLOBAL"
mkdir -p "$TMP/root/.grasp/repo-credentials" "$TMP/root/.ssh"
printf '0\tgithub_https\thttps://github.com/acme/private.git\n' >"$TMP/root/.grasp/repo-credentials/manifest"
printf 'explicit-token\n' >"$TMP/root/.grasp/repo-credentials/0.token"
printf 'OLDKEY\n' >"$TMP/root/.ssh/grasp-repo-0"
printf 'Host grasp-repo-0\n' >"$TMP/root/.ssh/grasp_repos_config"
CATSRC="$TMP/catalog/git"
mkdir -p "$CATSRC"
printf '[{"index":0,"id":"gh","name":"gh","kind":"github_https","scope":"","preferred":true}]\n' >"$CATSRC/manifest.json"
printf 'catalog-token\n' >"$CATSRC/0.secret"
export GRASP_GIT_CREDENTIAL_HELPER="$ROOT/sandbox/scripts/git-credentials.py"
# startup.sh itself is set -e without pipefail. git config --get-regexp exits 1
# when a section is absent; keep that non-fatal here.
set +o pipefail
configure_git_catalog "$CATSRC"
set -o pipefail
if [ -e "$TMP/root/.grasp/repo-credentials" ] || [ -e "$TMP/root/.ssh/grasp-repo-0" ] || [ -e "$TMP/root/.ssh/grasp_repos_config" ]; then
  echo "FAIL: old explicit repository grant survived catalog install" >&2
  exit 1
fi
if [ ! -f "$TMP/root/.grasp/git-credentials/manifest.json" ]; then
  echo "FAIL: Agent catalog was not installed" >&2
  exit 1
fi
password="$(printf 'protocol=https\nhost=github.com\npath=acme/app.git\n\n' | GIT_TERMINAL_PROMPT=0 git credential fill | sed -n 's/^password=//p')"
if [ "$password" != "catalog-token" ]; then
  echo "FAIL: catalog password [$password]" >&2
  exit 1
fi
GITHUB_TOKEN=""
GITLAB_TOKEN=""
GIT_REPOS="app|https://github.com/acme/app.git|main"
_GIT_CRED_RESET=0
configure_git_credentials
if [ -e "$TMP/root/.grasp/repo-credentials" ] || [ -e "$TMP/root/.ssh/grasp-repo-0" ]; then
  echo "FAIL: GIT_REPOS recreated an explicit repository grant" >&2
  exit 1
fi
echo "OK: Agent catalog replaces explicit repository grants and GIT_REPOS stays a clone list"

# Any failed clone (HTTPS included) must stop startup: a sandbox that reports
# ready with a missing repository is worse than a failed node.
CLONE_START=$(grep -n '^repo_name_from_url()' "$STARTUP" | head -1 | cut -d: -f1)
CLONE_HELPERS_END=$(grep -n '^# Run hooks only' "$STARTUP" | head -1 | cut -d: -f1)
LOOP_START=$(grep -n '^# --- 克隆代码仓库' "$STARTUP" | head -1 | cut -d: -f1)
LOOP_END=$(awk -v s="$LOOP_START" 'NR>s && /^fi$/ {print NR; exit}' "$STARTUP")
{
  echo 'set -e'
  sed -n "${CLONE_START},$((CLONE_HELPERS_END - 1))p" "$STARTUP"
  sed -n "${LOOP_START},${LOOP_END}p" "$STARTUP"
} | sed 's|/root|'"$TMP/root"'|g' >"$TMP/clone.sh"
git init -q --bare "$TMP/origin.git"
git -C "$TMP/origin.git" symbolic-ref HEAD refs/heads/main
run_clone() {
  rm -rf "$TMP/source" "$TMP/root/.sandbox"
  WORKSPACE_DIR="$TMP/ws" SOURCE_DIR="$TMP/source" GIT_REPOS="$1" GIT_TERMINAL_PROMPT=0 bash "$TMP/clone.sh" >"$TMP/clone.out" 2>&1
}
if run_clone "good|$TMP/origin.git|,bad|https://127.0.0.1:9/missing.git|"; then
  echo "FAIL: HTTPS clone failure must abort startup" >&2
  cat "$TMP/clone.out" >&2
  exit 1
fi
grep -q 'clone bad 失败，fail-fast' "$TMP/clone.out"
if [ -e "$TMP/root/.sandbox/repos.json" ] || [ -e "$TMP/source/bad" ]; then
  echo "FAIL: failed clone still recorded a repository manifest or left its directory" >&2
  exit 1
fi
run_clone "one|$TMP/origin.git|,two|$TMP/origin.git|" || { cat "$TMP/clone.out" >&2; exit 1; }
grep -q '"name":"two"' "$TMP/root/.sandbox/repos.json"
echo "OK: HTTPS clone failure fails fast; successful clones still record the manifest"

# A linked worktree uses a .git file. Provisioning must leave its branch
# and local edits alone, reject a different origin, and protect other data.
git -C "$TMP/source/one" -c user.name=test -c user.email=test@example.invalid commit --allow-empty -qm base
git -C "$TMP/source/one" worktree add -q -b feature "$TMP/source/linked" HEAD
printf 'pending work' >"$TMP/source/linked/draft"
existing_checkout() {
  WORKSPACE_DIR="$TMP/ws" SOURCE_DIR="$TMP/source" GIT_REPOS="$1" GIT_TERMINAL_PROMPT=0 bash "$TMP/clone.sh" >"$TMP/clone.out" 2>&1
}
existing_checkout "linked|$TMP/origin.git|main"
[ "$(git -C "$TMP/source/linked" branch --show-current)" = feature ]
[ "$(cat "$TMP/source/linked/draft")" = "pending work" ]
if existing_checkout "linked|$TMP/other.git|"; then echo "FAIL: accepted wrong origin"; exit 1; fi
mkdir -p "$TMP/source/unknown"
printf 'local' >"$TMP/source/unknown/data"
if existing_checkout "unknown|$TMP/origin.git|"; then echo "FAIL: accepted existing data"; exit 1; fi
ln -s "$TMP/source/one" "$TMP/source/link"
if existing_checkout "link|$TMP/origin.git|"; then echo "FAIL: accepted repository symlink"; exit 1; fi
[ "$(cat "$TMP/source/unknown/data")" = local ]
echo "OK: linked worktrees and existing data preserved"

# A missing initial branch must not leave a usable-looking default checkout
# or manifest. Retry in the same workspace after publishing that branch.
git -C "$TMP/source/one" push -q origin HEAD:refs/heads/main HEAD:refs/tags/release/v1
rm -f "$TMP/root/.sandbox/repos.json"
if existing_checkout "app|$TMP/origin.git|release/v1"; then
  echo "FAIL: accepted a tag in place of the missing initial branch" >&2
  exit 1
fi
if [ -e "$TMP/source/app/.git" ] || [ -e "$TMP/root/.sandbox/repos.json" ]; then
  echo "FAIL: missing branch left a checkout or manifest" >&2
  exit 1
fi
git -C "$TMP/source/one" -c user.name=test -c user.email=test@example.invalid commit --allow-empty -qm release
git -C "$TMP/source/one" push -q origin HEAD:refs/heads/release/v1
existing_checkout "app|$TMP/origin.git|release/v1,default|$TMP/origin.git|"
[ "$(git -C "$TMP/source/app" branch --show-current)" = release/v1 ]
[ "$(git -C "$TMP/source/app" rev-parse HEAD)" = "$(git -C "$TMP/source/one" rev-parse HEAD)" ]
[ "$(git -C "$TMP/source/default" branch --show-current)" = main ]
git -C "$TMP/source/app" checkout -qb in-progress
printf 'unsaved' >"$TMP/source/app/draft"
existing_checkout "app|$TMP/origin.git|release/v1"
[ "$(git -C "$TMP/source/app" branch --show-current)" = in-progress ]
[ "$(cat "$TMP/source/app/draft")" = unsaved ]
echo "OK: initial checkout requires the requested branch and retries preserve local work"

echo "OK: git auth unit smoke passed"

# Remove CLI mocks for offline Git catalog checks.
PATH="${PATH#"$HOME/bin:"}" python3 "$ROOT/scripts/test_git_credentials.py"
python3 "$ROOT/scripts/test_read_github_discussion.py"
PATH="${PATH#"$HOME/bin:"}" python3 "$ROOT/scripts/test_retained_worktrees.py"
