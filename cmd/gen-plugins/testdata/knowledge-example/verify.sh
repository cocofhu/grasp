#!/usr/bin/env bash
# Verify an ordinary stateful plugin in a disposable copy of the current checkout.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
example=cmd/gen-plugins/testdata/knowledge-example
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/src"
git ls-files -z | tar --null -T - -cf - | tar -C "$work/src" -xf -
cd "$work/src"
test ! -e plugins/knowledge
test ! -e cmd/grasp/knowledge_test.go
if [[ -d "$root/web/node_modules" ]]; then
  ln -s "$root/web/node_modules" web/node_modules
else
  npm --prefix web ci --no-audit --no-fund
fi

go run ./cmd/gen-plugins -check -product "$work/before"
cp profiles/full.yaml "$work/original.yaml"
policy=plugins/http/router/testdata/access_policy.txt
cp "$policy" "$work/original-access-policy.txt"
cp -R "$example/plugins/knowledge" plugins/
cp "$example/cmd/grasp/knowledge_test.go" cmd/grasp/
printf '%s\n' 'slow-read GET /api/knowledge' >> "$policy"
python3 - <<'PY'
from pathlib import Path
p = Path("profiles/full.yaml")
s = p.read_text()
assert s.startswith("plugins: [")
p.write_text(s.replace("]", ", knowledge]", 1))
PY
go run ./cmd/gen-plugins -product "$work/selected"
go test ./plugins/storage/database -run '^TestSchemaSnapshot/sqlite$' -count=1 -args -update
go test ./cmd/grasp ./plugins/mcp/host ./plugins/http/router ./cmd/grasp/serverschema ./internal/archguard \
  -count=1 -run '^(TestKnowledgeBindings|TestProductionToolRegistry|TestRoutesContract|TestTableRegistration|TestArchitecture|TestTableDeclarationsBelongToTheirModules)$'
npm --prefix web run gen:openapi -- --spec "$work/selected/openapi.json"
npm --prefix web test -- ../plugins/knowledge/web/KnowledgeSearch.test.ts
npm --prefix web run build
find web/dist -name 'KnowledgeSearch-*.js' -print | grep -q .
go list -deps ./cmd/grasp > "$work/selected.packages"
grep -q '/plugins/knowledge$' "$work/selected.packages"

# Delete the adapter source before regenerating. Stale generated imports must
# not stop the generator from bootstrapping the next product.
mv plugins/knowledge "$work/removed"
mv cmd/grasp/knowledge_test.go "$work/removed_test.go"
cp "$work/original.yaml" profiles/full.yaml
cp "$work/original-access-policy.txt" "$policy"
go run ./cmd/gen-plugins -product "$work/after"
go test ./plugins/storage/database -run '^TestSchemaSnapshot/sqlite$' -count=1 -args -update
go build -o "$work/grasp" ./cmd/grasp
go list -deps ./cmd/grasp > "$work/after.packages"
cmp "$work/before/profile.json" "$work/after/profile.json"
cmp "$work/before/openapi.json" "$work/after/openapi.json"
cmp "$root/plugins/storage/database/testdata/schema/sqlite.golden" plugins/storage/database/testdata/schema/sqlite.golden
npm --prefix web run gen:openapi -- --spec "$work/after/openapi.json"
npm --prefix web run build
if grep -E '/plugins/knowledge|search_knowledge|SearchKnowledge' "$work/after.packages" \
    plugins/agent/api/grants/tools_gen.go plugins/mcp/host/tools_gen.go \
    plugins/http/router/mounts_gen.go web/src/plugins/{registry,tools}.generated.ts ||
    find web/dist -name 'KnowledgeSearch-*.js' -print | grep -q .; then
  echo "Knowledge is still linked" >&2
  exit 1
fi
echo "Knowledge installation, shared instance, authorization and removal passed"
