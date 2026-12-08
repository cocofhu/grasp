#!/usr/bin/env bash
# pack.sh — 将内置角色包打成可经 Agent Studio ImportZIP 导入的 ZIP
#
# 角色包只有一份来源：server/internal/agentcatalog/internal/app/team_embed/<AgentName>/
# （中文 workspace/，英文 workspace.en/），服务端内嵌和本脚本都读这里。
#
# 用法:
#   ./pack.sh                          # 打包全部 Agent 的中文版（同 all）
#   ./pack.sh ClarifyAgent             # 仅打包指定 Agent
#   ./pack.sh --lang en                # 打包全部 Agent 的英文版
#   ./pack.sh --lang en ClarifyAgent   # 仅打包指定 Agent 的英文版
#
# 产出: agents/dist/<AgentName>.zip（中文）或 agents/dist/<AgentName>.en.zip（英文）
#   - ZIP 根级含 agent.json（schemaVersion:1）；英文版的 language 为 en
#   - 工作区文件以相对路径扁平写入 ZIP（无 workspace/ 前缀）
# 本脚本不读取、不嵌入任何密钥或凭据。
#
# 注意: 当前平台 ImportZIP 不持久化 ZIP 内 acpBackend 字段，导入后默认 cursor；
# 源码 agent.json 中的 acpBackend 供可读性与直拷磁盘布局，勿假定 ZIP 能携带非 cursor 后端。

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SOURCE="${ROOT}/../server/internal/agentcatalog/internal/app/team_embed"
DIST="${ROOT}/dist"
LANG_TAG="zh-CN"
TARGET="all"

ALL_AGENTS=(
  ClarifyAgent
  ImplementAgent
  TestReviewAgent
  DeliverAgent
)

die() { echo "error: $*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --lang)
      [[ $# -ge 2 ]] || die "--lang 需要参数 zh-CN 或 en"
      LANG_TAG="$2"
      shift 2
      ;;
    -*) die "未知参数: $1" ;;
    *) TARGET="$1"; shift ;;
  esac
done

case "$LANG_TAG" in
  zh-CN) WORKSPACE="workspace"; SUFFIX="" ;;
  en) WORKSPACE="workspace.en"; SUFFIX=".en" ;;
  *) die "不支持的语言: ${LANG_TAG}（可选 zh-CN 或 en）" ;;
esac

pack_one() {
  local name="$1"
  local dir="${SOURCE}/${name}"

  [[ -d "$dir" ]] || die "目录不存在: ${dir}"
  [[ -f "${dir}/agent.json" ]] || die "缺少 agent.json: ${dir}/agent.json"
  [[ -d "${dir}/${WORKSPACE}" ]] || die "缺少 ${WORKSPACE}/: ${dir}/${WORKSPACE}"

  mkdir -p "$DIST"
  python3 - "$dir" "$WORKSPACE" "$LANG_TAG" "$DIST/${name}${SUFFIX}.zip" "$name" <<'PY'
import json, sys, zipfile
from pathlib import Path

agent_dir = Path(sys.argv[1])
workspace = agent_dir / sys.argv[2]
lang = sys.argv[3]
out = Path(sys.argv[4])
expect_name = sys.argv[5]
agent_json = agent_dir / "agent.json"

data = json.loads(agent_json.read_text(encoding="utf-8"))
assert data.get("name") == expect_name, f"name={data.get('name')!r} want {expect_name!r}"
assert data.get("schemaVersion") == 1, f"schemaVersion={data.get('schemaVersion')!r}"
assert "prompts" not in data or data.get("prompts") in (None, {}), "prompts 不得覆盖"
mcp = data.get("mcp") or []
assert len(mcp) == 1 and mcp[0].get("name") == "grasp-tool", "MCP 须仅为 grasp-tool"
assert mcp[0].get("url") == "${GRASP_ARTIFACT_URL}", "缺少 GRASP_ARTIFACT_URL 模板"
auth = (mcp[0].get("headers") or {}).get("Authorization", "")
assert auth == "Bearer ${GRASP_ARTIFACT_TOKEN}", "缺少 GRASP_ARTIFACT_TOKEN 模板"
raw = agent_json.read_text(encoding="utf-8").lower()
for bad in ("sk-", "glpat-", "ghp_", "-----begin"):
    assert bad not in raw, f"疑似密钥片段: {bad}"

# 中文版保持 agent.json 原样；英文版写入 language，导入后即为英文 Agent。
meta = agent_json.read_bytes()
if lang != "zh-CN":
    data["language"] = lang
    meta = (json.dumps(data, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
if out.exists():
    out.unlink()
with zipfile.ZipFile(out, "w") as zf:
    # Store agent.json uncompressed（对齐平台 ExportZIP，便于浏览器 peek）
    zf.writestr(zipfile.ZipInfo("agent.json"), meta, compress_type=zipfile.ZIP_STORED)
    for path in sorted(workspace.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(workspace).as_posix()
        if not rel or ".." in rel.split("/"):
            raise SystemExit(f"非法路径: {rel}")
        zf.write(path, arcname=rel, compress_type=zipfile.ZIP_DEFLATED)

print(f"packed {expect_name} ({lang}) -> {out}")
PY
}

if [[ "$TARGET" == "all" ]]; then
  names=("${ALL_AGENTS[@]}")
else
  names=("$TARGET")
fi

for n in "${names[@]}"; do
  pack_one "$n"
done
