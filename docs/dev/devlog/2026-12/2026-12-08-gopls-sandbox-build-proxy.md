# Sandbox build proxy for gopls

The change is in `sandbox-gateway/sandbox/Dockerfile`. When the build disables China mirrors, the pinned `gopls` installation uses the same Go proxy and direct fallback as the CI host. The default mirror branch, the Go checksum database, and the image's runtime proxy are unchanged.

Verified the exact installation command with both build settings and installed `gopls v0.23.0` through the official proxy using the pinned Go toolchain. The root, Docs, and Sandbox local checks and the local Agent build prerequisites passed. Docker builds and real runtime tests run in the GitHub workflows. The original download failure is tracked in #1615.
