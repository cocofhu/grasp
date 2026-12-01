---
title: Connect a sandbox gateway
navTitle: Gateway and previews
description: Set gateway transport, choose a backend, configure preview exposure, and diagnose sandbox startup.
section: deploy
order: 30
keywords: [gateway, preview, direct, subdomain, private_endpoints, E2B, healthz, sandbox]
---

## Connect Grasp and the gateway {#connect}

![Animation: in direct mode Grasp dials sandbox endpoints; in gateway mode all data goes through the gateway's authenticated v2 channel.](/assets/help/video/transport-en.mp4)

1. Configure the gateway with the [Docker](/en/help/deploy-docker/), [Kubernetes](/en/help/deploy-kubernetes/), or [E2B](/en/help/deploy-e2b/) deployment tutorial. The gateway owns image, template, and resource selection.
2. Set `sandbox.gateway_url` in Grasp and provide the matching gateway API key. Verify that gateway `/healthz` is ready.
3. Select `sandbox.gateway_transport`. The default `direct` requires callers to reach the relevant endpoints. `gateway` sends traffic through the authenticated gateway and suits server-only endpoints. With multiple named connections, new sandboxes use the connection selected by `sandbox.default_gateway`. Existing sandboxes keep the connection they were created with.

See the [deployment reference](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md) and [gateway contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md) for connection and backend fields.

## Connect a public-cloud sandbox {#cloud}

Grasp registers execution environments as named gateways. Each gateway deployment runs one driver, and one Grasp can register several. E2B Cloud and compatible services, including [Tencent Cloud Agent Sandbox](/en/help/deploy-e2b/#ags), use the [E2B driver](/en/help/deploy-e2b/); other cloud sandbox APIs need an adapter gateway that implements the minimum contract, see [Public cloud sandboxes](/en/help/deploy-cloud/).

## Configure app previews {#preview}

This decides how previews reach the browser. For how an Agent registers a preview and how to annotate and share it, see [App preview and annotation](/en/help/preview/).

| Policy | Effect |
| --- | --- |
| `auto`, default | Public direct endpoints use direct access. Private endpoints or authenticated gateway transport use subdomains when a base URL is set. Without it, the corresponding exposure option is hidden. |
| `subdomain` | Use `preview.expose.subdomain.base_url` and wildcard DNS to give each preview its own subdomain. |
| `none` | Disable this form of preview exposure. |
| `direct` | Available on named connections that use direct transport. |

For production subdomains, use HTTPS and a root domain separate from the application. Treat a preview URL as an access credential. CDP and noVNC are proxied by the platform, with the raw ports kept on the service side. For desktop IDE access, see [Connect a local IDE](/en/help/local-ide/).

## Check network reachability {#network}

Verify reachability from Grasp and from the sandbox. For Docker, check container DNS, host forwarding, and firewall rules. For Kubernetes, check pod DNS, network policies, and target ACLs. E2B applies its own private network access policy. Use [E2B deployment](/en/help/deploy-e2b/#internal-network) to configure the required destinations.

## Diagnose creation and restore {#diagnose}

Start with the sandbox status in Solo or in the run detail, then check gateway logs. Missing templates, resource mismatches, failed repository access, and capacity waits can prevent readiness. Verify current settings with a new test sandbox. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for reclaim and restore and [Troubleshooting](/en/help/troubleshooting/) for common failures.
