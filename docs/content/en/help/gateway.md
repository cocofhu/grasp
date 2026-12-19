---
title: Connect a sandbox gateway
navTitle: Gateway and previews
description: Configure gateway transport, backend drivers, and preview exposure policies, and diagnose sandbox startup issues.
section: deploy
order: 30
keywords: [gateway, preview, direct, subdomain, private_endpoints, E2B, healthz, sandbox]
---

## Connect Grasp and the gateway {#connect}

![Animation: in direct mode Grasp dials sandbox endpoints; in gateway mode all data goes through the gateway's authenticated v2 channel.](/assets/help/video/transport-en.mp4)

1. Deploy and configure the gateway following the [Docker](/en/help/deploy-docker/), [Kubernetes](/en/help/deploy-kubernetes/), or [E2B](/en/help/deploy-e2b/) guide. The gateway owns image, template, and resource configuration.
2. Add each gateway to `sandbox.gateways` with a unique `id` and `url`. Set `api_key_env` to the name of an environment variable containing the matching key. Check the gateway’s `/healthz` endpoint for readiness.
3. Choose a `transport` for each connection. Listed connections default to `gateway`, which tunnels data through the authenticated gateway and requires an API key. Choose `direct` if Grasp can reach sandbox endpoints directly. Omitting the entire list selects the `local` connection at `http://127.0.0.1:8899` with `direct` transport.
4. Grasp selects a sole connection automatically. With multiple connections, set `sandbox.default_gateway` to the connection ID for new sandboxes. Existing sandboxes keep their original connection.

See the [deployment reference](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md) and [gateway contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md) for all connection, resource, and backend keys.

## Connect a public-cloud sandbox {#cloud}

Grasp attaches execution backends as named gateways: each gateway instance runs one driver, and a single Grasp server can register multiple gateways. E2B Cloud and E2B-compatible services—including [Tencent Cloud Agent Sandbox](/en/help/deploy-ags/)—use the [E2B driver](/en/help/deploy-e2b/). Other cloud sandbox APIs can be integrated via a lightweight adapter gateway implementing the minimum contract; see [Public cloud sandboxes](/en/help/deploy-cloud/).

## Configure app previews {#preview}

These settings control how sandbox previews reach browsers. For how an agent registers a preview, annotates elements, and shares guest links, see [App preview and annotation](/en/help/preview/).

| Policy | Effect |
| --- | --- |
| `auto` (default) | Uses direct exposure for publicly reachable direct sandboxes, or subdomains for private endpoints and gateway-transport deployments when a base URL is configured; otherwise hides the preview entry. |
| `subdomain` | Assigns each preview an isolated subdomain using `preview.expose.subdomain.base_url` and wildcard DNS. |
| `none` | Disables this preview exposure mode. |
| `direct` | Configured per named gateway connection using `direct` transport. |

In `production` mode, subdomain previews require HTTPS on a separate registrable domain from Grasp so preview pages cannot read platform cookies; treat preview URLs as bearer credentials. CDP and noVNC are always proxied by Grasp, keeping raw ports private on the internal network. For desktop IDE connections, see [Local IDE](/en/help/local-ide/).

## Check network reachability {#network}

Verify connectivity in both directions—from Grasp to sandboxes and from sandboxes back to Grasp. On Docker, inspect container DNS, host forwarding, and firewall rules. On Kubernetes, inspect pod DNS, NetworkPolicies, and egress ACLs. On E2B, private-network access is governed by provider egress rules; see [E2B deployment](/en/help/deploy-e2b/#internal-network) to allowlist internal targets.

## Diagnose creation and restore {#diagnose}

Check sandbox status in Conversation or chat details alongside the gateway logs. Missing templates, mismatched resource specifications, repository credential failures, and capacity waits are the most common causes of stalled startups. Verify configuration edits with a new Conversation. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for reclaim and restore mechanics, and [Troubleshooting](/en/help/troubleshooting/) for symptom-by-symptom fixes.
