---
title: Deploy with Kubernetes
navTitle: Kubernetes deployment
description: Deploy Grasp and the Kubernetes sandbox gateway in a cluster with sandboxes isolated in a dedicated namespace, covering RBAC, secrets, ingress, networking, and verification.
section: deploy
order: 17
keywords: [Kubernetes, K8s, kubectl, RBAC, ServiceAccount, PVC, StorageClass, Ingress, NetworkPolicy, namespace, deployment]
---

![Install the two Gateway replicas, configure internal TLS and register the Runner.](/assets/help/video/deploy-k8s-en.mp4)

The `grasp-system` namespace runs Grasp, Gateway and one PostgreSQL 16 StatefulSet. Grasp and Gateway use separate databases and credentials. Sandboxes run in `grasp-sandboxes`. Two Gateway Pods can run on one node. Runner registration stays inside the cluster. PostgreSQL, Redis and Server each have one instance. This example does not survive loss of the node.

| File | Purpose |
| --- | --- |
| `rbac.example.yaml` | Both namespaces, ServiceAccounts, and scoped RBAC |
| `stack.example.yaml` | PostgreSQL and Gateway StatefulSets, Redis 7, Server, private Services and TLS proxy |
| `ingress.example.yaml` | Browser HTTPS only |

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
| `SBGW_RUNNER_URL` | `wss://sandbox-gateway.grasp-system.svc:8444/runner` |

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

Build Server (including the Runtime bundle), Gateway and sandbox bootstrap from one revision. Replace all three `replace-with-revision` tags. Use one shared PostgreSQL inventory, Redis and state key for both ordinals. Restrict port 8090 to Server, Redis and the peer port to the pool. Keep the state key across restarts.

Provision the pool CA (`ca.crt`), certificate chain (`tls.crt`) and private key (`tls.key`) in the protected directory. The certificate DNS SANs must include `sandbox-gateway.grasp-system.svc`, `sandbox-gateway-0.gateway-peers.grasp-system.svc`, `sandbox-gateway-1.gateway-peers.grasp-system.svc`. Update the names if you change namespaces. Both replicas receive the same list of peer origins and their own Pod name. The proxy terminates TLS and preserves HTTP/1.1 upgrades without retries. Only the public CA reaches the sandbox.

```bash
(
  set -eC
  umask 077
  {
    printf 'REDIS_PASSWORD=%s\n' "$(openssl rand -hex 32)"
    printf 'SBGW_STATE_KEY=%s\n' "$(openssl rand -base64 32)"
  } > "$grasp_k8s_dir/gateway.env"
)
kubectl -n grasp-system create configmap gateway-ca --from-file=ca.crt="$grasp_k8s_dir/ca.crt"
kubectl -n grasp-system create secret tls gateway-tls --cert="$grasp_k8s_dir/tls.crt" --key="$grasp_k8s_dir/tls.key"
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

Point `grasp.example.com` at Ingress and provision `grasp-tls` in `grasp-system`. Keep the registration and peer Services private.

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
kubectl -n grasp-system rollout status statefulset/grasp-postgres --timeout=5m
kubectl -n grasp-system rollout status deployment/gateway-redis --timeout=5m
kubectl -n grasp-system rollout status statefulset/sandbox-gateway --timeout=5m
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
| Runner → Gateway | `wss://sandbox-gateway.grasp-system.svc:8444/runner`, proxied to local port 8093 |
| Gateway → peer | HTTPS 8443 on the individual Pod name via `gateway-peers` |
| Gateway → Redis | Internal endpoint and port from `SBGW_REDIS_URL` for lifecycle coordination |
| Gateway → Kubernetes API | Cluster API server address (typically `443`) |
| Sandbox → Grasp | Dedicated `grasp-runner-tools` Service on `8094` for separately authorized MCP, artifact and reference requests |
| Pods → DNS and upstream services | Cluster DNS `53`, plus Git, model endpoints, and proxies |

In default-deny clusters, create NetworkPolicies covering every row above. Whether a Pod can reach internal services depends on Pod DNS, CNI routing, NetworkPolicies, node firewalls, and destination ACLs—reachability from a cluster node does not guarantee reachability from a Pod.

## 5. Verify the deployment {#verify}

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc
kubectl -n grasp-system logs -l app=sandbox-gateway -c gateway --prefix --tail=100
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
