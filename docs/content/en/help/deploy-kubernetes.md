---
title: Deploy with Kubernetes
navTitle: Kubernetes deployment
description: Deploy Grasp and the Kubernetes gateway in a cluster with sandboxes in their own namespace, covering RBAC, secrets, ingress, networking and acceptance.
section: deploy
order: 17
keywords: [Kubernetes, K8s, kubectl, RBAC, ServiceAccount, PVC, StorageClass, Ingress, NetworkPolicy, namespace, deployment]
---

![Animation: stack.example.yaml is edited, RBAC is applied and checked with kubectl auth can-i, then the control plane is deployed and rolled out. The control plane runs in grasp-system and the gateway's ServiceAccount creates sandbox Pods and PVCs in grasp-sandboxes. Finally each item is checked.](/assets/help/video/deploy-k8s-en.mp4)

The example has three parts: Grasp and the gateway in the control-plane namespace `grasp-system`, the sandbox namespace `grasp-sandboxes`, and an optional Ingress. It is a single-replica SQLite baseline updated with `Recreate`, without high availability; raising replicas or putting SQLite on NFS does not make it multi-replica.

| File | Purpose |
| --- | --- |
| `rbac.example.yaml` | Both namespaces, ServiceAccounts and scoped RBAC |
| `stack.example.yaml` | ConfigMaps, PVCs, Deployments and ClusterIP Services for both services |
| `ingress.example.yaml` | Optional HTTPS ingress; needs an Ingress controller and certificate |

## Before you start {#before}

```bash
kubectl get nodes -L kubernetes.io/arch
kubectl get storageclass
kubectl get ingressclass
```

- Release images are Linux amd64. Sandbox Pods carry no nodeSelector, so nodes that can run sandboxes must be amd64 too.
- You need a StorageClass with `ReadWriteOnce`, used by both control-plane PVCs and every sandbox PVC.
- Sandboxes are privileged containers, so the Pod Security labels and admission policies of `grasp-sandboxes` must allow them. This is not isolation for mutually untrusted tenants.
- With a private registry, create a pull Secret in each namespace; they can't reference each other. Put the sandbox one in the gateway's `kubernetes.imagePullSecret`.

## 1. Edit the manifests {#manifests}

```bash
grasp_k8s_dir="$HOME/.config/grasp-k8s"
install -d -m 700 "$grasp_k8s_dir"
cp sandbox-gateway/deploy/k8s/*.example.yaml "$grasp_k8s_dir/"
```

Replace the domain, Ingress class, image digests, storage class and sizes. The key settings in `stack.example.yaml`:

| Setting | Example and meaning |
| --- | --- |
| `server.public_advertise` | `https://grasp.example.com`, the address browsers use |
| `server.mcp_advertise` | `http://grasp.grasp-system.svc.cluster.local:8080`, for sandbox Pods to call Grasp |
| `server.trusted_proxies` | `192.0.2.0/24` is a placeholder; use the range Ingress controller Pods connect to Grasp from. Pod IPs change, so don't use a single `/32`; use `[]` for direct access only |
| `sandbox.gateway_url` | `http://sandbox-gateway.grasp-system.svc.cluster.local:8080` |
| `sandbox.gateway_transport` | `gateway`, so the gateway carries sandbox connections and nothing dials Pod IPs |
| `kubernetes.enableLoadBalancer` | `false`; sandboxes need only ClusterIP, no external IP each |

Images and resources live only in the gateway config: `kubernetes.image` and `kubernetes.resources.default/max` (default 2 CPU / 4096 MiB / 25 GiB, maximum 8 CPU / 16384 MiB / 500 GiB). Grasp sets no image, and `sandbox_memory_mb: 0` follows the gateway.

## 2. Permissions first, then secrets {#rbac}

```bash
kubectl apply -f "$grasp_k8s_dir/rbac.example.yaml"
kubectl auth can-i create deployments.apps -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get pods --subresource=log -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
```

Both should print `yes`. The gateway manages only Deployments, Services, Secrets and PVCs and reads Pods inside the sandbox namespace; never give it `cluster-admin`.

Generate secrets on first install (when migrating, restore the original encryption key from backup instead):

```bash
(
  set -eC
  umask 077
  openssl rand -hex 32 > "$grasp_k8s_dir/gateway-api-key"
  openssl rand -base64 32 > "$grasp_k8s_dir/secrets-key"
)
```

Strip trailing newlines from the key files and create the Secret:

```bash
kubectl -n grasp-system create secret generic grasp-secrets \
  --from-file=gateway-api-key="$grasp_k8s_dir/gateway-api-key" \
  --from-file=secrets-key="$grasp_k8s_dir/secrets-key"
```

## 3. Deploy and expose {#deploy}

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl -n grasp-system rollout status deployment/sandbox-gateway --timeout=5m
kubectl -n grasp-system rollout status deployment/grasp --timeout=5m
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
curl --fail --silent https://grasp.example.com/api/health
```

Once Grasp is ready, issue an installation code and use it on the web page to create the first admin (valid for 30 minutes):

```bash
kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code
```

A fresh deployment uses empty PVCs, its own databases and a separate sandbox namespace. Both control-plane PVCs should be `Bound`; sandbox PVCs appear when the first sandbox is created. The Ingress must support WebSocket upgrades, long timeouts and attachment sizes, and keep the Host with port. Expose only Grasp; keep the gateway, CDP and noVNC inside the cluster.

## 4. Networking {#network}

| Direction | Must allow |
| --- | --- |
| Ingress → Grasp | TCP 8080, HTTP and WebSocket |
| Grasp → gateway | TCP 8080, control API and v2 WebSocket |
| Gateway → Kubernetes API | The cluster API address, usually 443 |
| Gateway → sandbox | SSH 22, session 8765, IDE 8744, CDP 9222, noVNC 6080 and registered app ports |
| Sandbox → Grasp | 8080 on `mcp_advertise` |
| Pods → DNS and dependencies | Cluster DNS on 53, plus Git, model and proxy services |

With default-deny clusters, add NetworkPolicies to match this table. Whether Pods reach internal services depends on Pod DNS, CNI routing, NetworkPolicy, node firewalls and target ACLs; a node reaching a service doesn't mean a Pod can.

## 5. Acceptance {#verify}

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc,services
kubectl -n grasp-system logs deployment/sandbox-gateway --tail=100
```

Configure model and Git credentials in Grasp and create a test session. Once the sandbox PVC is `Bound` and the Pod `Running`, test the terminal, files, Agent and MCP round trip, IDE WebSocket, app preview and noVNC.

| Symptom | Check first |
| --- | --- |
| `forbidden` creating resources or reading logs | Gateway ServiceAccount and RoleBinding |
| PVC `Pending` | StorageClass, CSI events, quota and node topology |
| Pod rejected by admission | Whether the sandbox namespace allows privileged |
| `ImagePullBackOff`, `exec format error` | Pull Secret, image and node architecture |
| Bootstrap timeout | DNS and network policy from the sandbox to the Grasp Service |
| Concurrent logins return 429 | `server.trusted_proxies` and the client IP header the Ingress sets |

## Data and upgrades {#data}

The gateway's **Stop** scales a sandbox to 0 and keeps its PVC; **Destroy** deletes its Deployment, Service, Secret and PVC. Grasp's stop and idle reclaim may call Destroy. Deleting a namespace deletes its PVCs too, so never use it to restart.

Before upgrading, stop new tasks, pause writes, and back up both control-plane PVCs, any sandbox volumes to keep, ConfigMaps, Secrets and image digests. After changing a ConfigMap or Secret, run `kubectl rollout restart`. When restoring, keep `orphanGC.enabled: false` until the database and cluster resources agree, so no sandbox is deleted by mistake.

The full guide is the repository's [Kubernetes deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/k8s/README.md).
