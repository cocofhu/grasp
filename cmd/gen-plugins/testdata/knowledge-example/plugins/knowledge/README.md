# Knowledge

This example adds a database table and shares one query function across the authenticated HTTP endpoint, the settings page and the MCP tool. The query number is local to each installation. It resets at startup. The document count uses the installation database. An empty catalog returns zero.

Enable this directory as `plugins/knowledge` in a disposable product and add `knowledge` to the profile. Regenerate with `go run ./cmd/gen-plugins`. Grant `search_knowledge` explicitly to use the tool. It is excluded from presets. The optional plugin configuration key `prefix` defaults to `query`.
