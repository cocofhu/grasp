# Knowledge

This example adds a database table and shares one query function across the authenticated HTTP endpoint, the settings page and the MCP tool. The query number is local to each installation. It resets at startup. The document count uses the installation database. An empty catalog returns zero.

Enable this directory as `plugins/knowledge` in a disposable product and add `knowledge` to the profile. Regenerate with `go run ./cmd/gen-plugins`. Grant `search_knowledge` explicitly to use the tool. It is excluded from presets. The optional plugin configuration key `prefix` defaults to `query`.

## Build the SQLite example

The repository includes an isolated verification script that installs the sample, tests it and removes it. Run it from the repository root with `bash cmd/gen-plugins/testdata/knowledge-example/verify.sh`.

When building by hand, use a disposable checkout, copy the plugin to `plugins/knowledge` and select it in `profiles/full.yaml`. Register `slow-read GET /api/knowledge` in `plugins/http/router/testdata/access_policy.txt` for the lifetime of the example. Run these commands from the checkout root with the Web dependencies installed.

```bash
out=$(mktemp -d)
go run ./cmd/gen-plugins -product "$out"
go build -o "$out/grasp" ./cmd/grasp
npm --prefix web run gen:openapi -- --spec "$out/openapi.json"
npm --prefix web run build
```

Use a fresh database for the example. Storage creates the selected plugin’s `knowledge_documents` table at startup. The SQLite snapshot is a test fixture. For production plugins, update and review the MySQL and PostgreSQL test snapshots too. Keep page strings under `pages.knowledge` in both locale files.
