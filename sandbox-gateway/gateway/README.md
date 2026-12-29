# Sandbox Gateway

Set `SBGW_CONTROL_ADDR` to a private HTTP listener. Grasp Server calls the
pool's `control_url` using its bearer credential. For HTTPS, terminate TLS at
the private Gateway service. The listener address is independent of the pool ID.
It handles sandbox lifecycle, recovery, logs and capacity. Project traffic flows
through this same private origin using named HTTP upgrades. Only the pool Gateway accepts the sandbox Runner’s outbound WSS registration on its separate `SBGW_RUNNER_ADDR` listener.

## Drivers

Use one driver per pool. Docker and Kubernetes start the selected environment
image. E2B starts the selected provider template and bootstraps through envd.
All three use the same Runtime protocol. Docker publishes no project ports.
Kubernetes provisions pods and volumes without per-sandbox Services.

See [installation and health checks](../GATEWAY.md), [Docker configuration](config.docker.example.yaml),
[Kubernetes configuration](config.kubernetes.example.yaml) and [E2B configuration](../deploy/e2b/gateway.example.yaml).

## Saved workspaces

Creation resolves `workspaceDir`, then `env.WORKSPACE_DIR`, then
`/root/workspace`. The gateway saves the normalized absolute path with the
workload specification. It reserves the sibling `source` directory for Git
clones. Kubernetes mounts `workspace` and `source` as separate subpaths of
the sandbox PVC. E2B snapshots include both directories. Recovery uses this saved layout even when defaults
change. If the record is missing or corrupt, the gateway rejects recovery
before releasing or replacing the workload.

## Workspace disk metrics

The container launcher owns `GRASP_RUNNER_TMPFS_WORKSPACE`. Docker supplies
the exact eligible workspace path when the launch has no external volume or
host configuration mount. Otherwise it supplies an empty value. Kubernetes
always clears it because the workspace is a PVC subdirectory. Both drivers
override project inputs. This setting does not create or replace a mount.

The Runner also checks the mount root, mount propagation, aliases and
filesystem type. An older Gateway without the hint leaves container disk
metrics unavailable. Update the Gateway and recreate the sandbox to apply
the launch settings. E2B continues to use the guest filesystem.

## API

[Runner control protocol](docs/API.md)
