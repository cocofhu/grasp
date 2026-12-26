# sandbox-gateway (vendored)

Grasp Server calls each pool’s private Gateway over HTTP(S). Each project Runtime connects
directly to Grasp Server. See [Runner setup](RUNNER.md) for the deployment and
[the control protocol](gateway/docs/API.md) for lifecycle operations.

## Deployment guides

- [Docker](deploy/docker/README.md): production Compose, callbacks, authentication and backup.
- [Kubernetes](deploy/k8s/README.md): full single-replica manifests, RBAC, storage and ingress.
- [E2B](deploy/e2b/README.md): provider setup, private-network access and runtime delivery.

The sandbox image requires a runtime bundle supplied by Grasp. Starting the
gateway alone does not make a bare sandbox create request runnable.

## Build

```bash
# Runner
docker build -t sandbox-gateway:local -f Dockerfile .

# Default sandbox image used by local compose (six CLIs, including Codex which uses a login file rather than an API key; runtime AGENT_PROVIDER)
docker build -t universal-sandbox:local \
  -f sandbox/Dockerfile sandbox
```

See [Runner setup](RUNNER.md) to start the service.
