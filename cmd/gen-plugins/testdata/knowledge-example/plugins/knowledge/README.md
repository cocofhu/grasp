# Knowledge

This example adds a database table and shares one query function across the authenticated HTTP endpoint, the settings page and the MCP tool. The query number is local to each installation. It resets at startup. The document count uses the installation database. An empty catalog returns zero.

Enable this directory as `plugins/knowledge` in a disposable product and add `knowledge` to the profile. Regenerate with `go run ./cmd/gen-plugins`. Grant `search_knowledge` explicitly to use the tool. It is excluded from presets. The optional plugin configuration key `prefix` defaults to `query`.

## Build the SQLite example

The repository includes an isolated verification script that installs the sample, tests it and removes it. Run it from the repository root with `bash cmd/gen-plugins/testdata/knowledge-example/verify.sh`.

When building by hand, use a disposable checkout, copy the plugin to `plugins/knowledge` and select it in `profiles/full.yaml`. Run these commands from the checkout root with the Web dependencies installed.

```bash
out=$(mktemp -d)
go run ./cmd/gen-plugins -product "$out"
go test ./plugins/storage/database -run '^TestSchemaSnapshot/sqlite$' -count=1 -args -update
go build -o "$out/grasp" ./cmd/grasp
npm --prefix web run gen:openapi -- --spec "$out/openapi.json"
npm --prefix web run build
```

The server embeds the schema contract at build time. Regenerate the SQLite snapshot before compiling or the server will refuse to start with an undeclared table. Use a fresh database for the selected product. For a deployment with a different database driver, generate and verify that driver's snapshot too. Keep page strings under `pages.knowledge` in both locale files.
