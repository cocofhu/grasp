---
title: Deploy with Kubernetes
navTitle: Kubernetes deployment
description: Deploy Grasp and the Kubernetes sandbox gateway in a cluster with sandboxes isolated in a dedicated namespace, covering RBAC, secrets, ingress, networking, and verification.
section: deploy
order: 17
keywords: [Kubernetes, K8s, kubectl, RBAC, ServiceAccount, PVC, StorageClass, Ingress, NetworkPolicy, namespace, deployment]
---

![Configure the pool and its TLS Secret, apply RBAC and deploy the stack. The pool Ingress accepts Runner registration on port 443 and forwards it to Gateway port 8093.](/assets/help/video/deploy-k8s-en.mp4)

The `grasp-system` namespace runs Grasp, Gateway and one PostgreSQL 16 StatefulSet. Grasp and Gateway use separate databases and credentials. Sandboxes run in `grasp-sandboxes`. The example uses separate TLS hosts for browsers and Runners. The single database instance does not provide high availability.

| File | Purpose |
| --- | --- |
| `rbac.example.yaml` | Both namespaces, ServiceAccounts, and scoped RBAC |
| `stack.example.yaml` | PostgreSQL StatefulSet and internal Service, Server and Gateway configuration and Deployments and internal Services |
| `ingress.example.yaml` | Browser HTTPS and pool WSS hosts with separate TLS Secrets |

## Before you start {#before}

> Start with an empty PostgreSQL volume and a dedicated sandbox namespace.

```bash
kubectl get nodes -L kubernetes.io/arch
kubectl get storageclass
kubectl get ingressclass
```

- Published images target Linux amd64. Sandbox Pods carry no `nodeSelector`, so every node eligible to schedule sandboxes must be amd64.
- A StorageClass supporting `ReadWriteOnce` is required for the PostgreSQL volume and each sandbox PVC.
- Sandboxes run as `privileged` containers, so Pod Security labels and admission policies on `grasp-sandboxes` must permit them. This deployment does not isolate mutually untrusted tenants.
- With a private container registry, create an image pull Secret in both namespaces (Secrets cannot be referenced cross-namespace), and set the sandbox Secret name in the gateway's `kubernetes.imagePullSecret`.

## 1. Customize the manifests {#manifests}

```bash
grasp_k8s_dir="$HOME/.config/grasp-k8s"
install -d -m 700 "$grasp_k8s_dir"
cp sandbox-gateway/deploy/k8s/*.example.yaml "$grasp_k8s_dir/"
```

Replace the domain, Ingress class, image digests, storage class, and capacity settings. Key options in `stack.example.yaml`:

| Setting | Example and meaning |
| --- | --- |
| `server.public_advertise` | `https://grasp.example.com`, the external URL browsers use |
| `server.mcp_advertise` | `http://grasp-runner-tools.grasp-system.svc.cluster.local:8094`, in-cluster callback address for separately authorized platform tools |
| `server.trusted_proxies` | `192.0.2.0/24` is a placeholder; replace with the CIDR from which Ingress controller Pods connect to Grasp (Pod IPs change, so avoid a single `/32`); use `[]` when accessing directly |
| `sandbox.pools[0].id` | `cluster` |
| `sandbox.pools[0].control_url` | `http://sandbox-gateway:8090` |
| `sandbox.pools[0].api_key_env` | `GRASP_GATEWAY_SECRET` |
| `SBGW_RUNNER_URL` | `wss://pool.example.com/runner` |

Images and compute limits live solely in the gateway configuration: `kubernetes.image` and `kubernetes.resources.default/max` (default `2` CPU / `4096` MiB / `25` GiB; max `8` CPU / `16384` MiB / `500` GiB). Grasp configures no image, and `sandbox_memory_mb: 0` defers to the gateway.

## 2. Apply RBAC and create secrets {#rbac}

```bash
kubectl apply -f "$grasp_k8s_dir/rbac.example.yaml"
kubectl auth can-i create deployments.apps -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get pods --subresource=log -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get secrets -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i delete pods -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
```

Every check should return `yes`. Gateway manages Deployments, Secrets and PVCs in `grasp-sandboxes`. It reads individual Secrets to confirm deletion, reads Pod status and logs, and deletes residual Pods. Cluster-wide permissions cover only the named sandbox namespace and its labels. Keep unrelated credentials outside this namespace.

Generate secrets for a new deployment with the following commands. When restoring a backup of the same version, use its original encryption key.

```bash
(
  set -eC
  umask 077
  openssl rand -hex 32 | tr -d '\n' > "$grasp_k8s_dir/gateway-secret"
  openssl rand -base64 32 | tr -d '\n' > "$grasp_k8s_dir/secrets-key"
)
```

Verify the key files contain no trailing newline, then create the Secret:

Provision the S3 bucket before starting Grasp. Put `GRASP_STORAGE_S3_BUCKET`, `GRASP_STORAGE_S3_ACCESS_KEY_ID` and `GRASP_STORAGE_S3_SECRET_ACCESS_KEY` in a protected `$grasp_k8s_dir/s3.env` outside the repository. Include endpoint, region and path-style settings when needed. Allow the Grasp Pod to reach the bucket. Back up this installation prefix and both SSH keys with the database. On first start PostgreSQL uses `grasp-postgres-init` to initialize the empty volume with `grasp` and `grasp_gateway`. Keep `postgres.env` private. Updating the Secret alone does not change existing database passwords.

Provision Redis for Gateway coordination. Create a private `gateway.env` in the same directory with `SBGW_REDIS_URL` and a stable `SBGW_STATE_KEY` generated once with `openssl rand -base64 32`. Restrict the internal Gateway Service to Server.

```bash
bash deploy/postgres/credentials.sh "$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create secret generic gateway-state --from-env-file="$grasp_k8s_dir/gateway.env"
kubectl -n grasp-system create secret generic grasp-postgres --from-env-file="$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create configmap grasp-postgres-init --from-file=10-grasp.sql=deploy/postgres/init.sql
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/sandbox"
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/gateway"
kubectl -n grasp-system create secret generic grasp-object-store \
  --from-env-file="$grasp_k8s_dir/s3.env"
kubectl -n grasp-system create secret generic grasp-secrets \
  --from-file=gateway-secret="$grasp_k8s_dir/gateway-secret" \
  --from-file=secrets-key="$grasp_k8s_dir/secrets-key" \
  --from-file=sandbox="$grasp_k8s_dir/sandbox" \
  --from-file=gateway="$grasp_k8s_dir/gateway"
```

## 3. Deploy and expose {#deploy}

Point `grasp.example.com` and `pool.example.com` at the Ingress controller. Provision TLS Secrets `grasp-tls` and `pool-tls` in `grasp-system` for their respective hosts. Match `server.public_advertise` and `SBGW_RUNNER_URL` to these names. On the pool host, route only the exact path `/runner` to `sandbox-gateway:8093`. Preserve WebSocket upgrades, authorization and identity headers.

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
kubectl -n grasp-system rollout status statefulset/grasp-postgres --timeout=5m
kubectl -n grasp-system rollout status deployment/sandbox-gateway --timeout=5m
kubectl -n grasp-system rollout status deployment/grasp --timeout=5m
curl --fail --silent https://grasp.example.com/api/health
```

Once Grasp is ready, issue a one-time installation code and create the first administrator on the web login page (valid for 30 minutes):

```bash
kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code
```

A fresh deployment expects empty PVCs, separate databases, and a dedicated sandbox namespace. The PostgreSQL PVC `data-grasp-postgres-0` must reach `Bound`. Sandbox PVCs are created on demand when the first sandbox starts. Ensure the Ingress supports WebSocket upgrades, long connection timeouts, large file uploads, and preserves the `Host` header with port. Keep Gateway control and download listeners, CDP and noVNC internal to the cluster.

## 4. Networking {#network}

| Direction | Required access |
| --- | --- |
| Ingress → Grasp | TCP `8080` (HTTP and WebSocket) |
| Grasp and Gateway → PostgreSQL | TCP `5432` on `grasp-postgres` |
| Grasp → Gateway | HTTP `sandbox-gateway:8090` |
| kubelet → Gateway Pod | HTTP 8090, `/healthz` for startup and liveness, `/readyz` for readiness |
| Sandbox Pod → Gateway | HTTP `sandbox-gateway.grasp-system.svc:8091` for short-lived bootstrap downloads |
| Gateway → Server | HTTP `grasp:8092` for the private batch reader |
| Runner → pool Ingress | `wss://pool.example.com:443/runner` using `pool-tls` |
| Ingress → Gateway | WebSocket upgrade on `sandbox-gateway:8093/runner` |
| Gateway → Redis | Internal endpoint and port from `SBGW_REDIS_URL` for lifecycle coordination |
| Gateway → Kubernetes API | Cluster API server address (typically `443`) |
| Sandbox → Grasp | Dedicated `grasp-runner-tools` Service on `8094` for separately authorized MCP, artifact and reference requests |
| Pods → DNS and upstream services | Cluster DNS `53`, plus Git, model endpoints, and proxies |

In default-deny clusters, create NetworkPolicies covering every row above. Whether a Pod can reach internal services depends on Pod DNS, CNI routing, NetworkPolicies, node firewalls, and destination ACLs—reachability from a cluster node does not guarantee reachability from a Pod.

## 5. Verify the deployment {#verify}

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc
kubectl -n grasp-system logs deployment/sandbox-gateway --tail=100
```

Configure model and Git credentials in Grasp and launch a test session. Once the sandbox PVC is `Bound` and the Pod is `Running`, verify the terminal, file persistence, agent and MCP round trip, IDE WebSocket, app preview, and noVNC desktop.

| Symptom | Check first |
| --- | --- |
| `forbidden` creating resources or reading logs | Gateway ServiceAccount and RoleBinding |
| PVC stuck `Pending` | StorageClass, CSI events, namespace quotas, and node topology |
| Pod rejected by admission | Whether `grasp-sandboxes` allows `privileged` containers |
| `ImagePullBackOff` or `exec format error` | Pull Secret, image reference, and node architecture |
| Bootstrap timeout | Check DNS and policy for Pod → Gateway 8091 and Gateway → Server 8092 |
| Concurrent logins return `429` | `server.trusted_proxies` and the Ingress client IP header |

## Data and upgrades {#data}

When stopping a project sandbox, Grasp archives the workspace, verifies the backup, seals the workspace mount and rechecks its contents. Gateway then deletes the Deployment, Secret and PVC. On wake, Gateway recreates the workload and Grasp restores the workspace from the backup. Keep backups on independent persistent storage. The StorageClass reclaim policy determines what happens to the old PV. Never delete a namespace to restart a service.

Before upgrading, pause new tasks and writes, and back up both PostgreSQL databases, the S3 installation prefix, any sandbox volumes you need to keep, ConfigMaps, Secrets, and current image digests. After modifying a ConfigMap or Secret, run `kubectl rollout restart`. During disaster recovery, keep `orphanGC.enabled: false` until the database and cluster state match so active sandboxes are not pruned prematurely.

See the repository's full [Kubernetes deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/k8s/README.md).
