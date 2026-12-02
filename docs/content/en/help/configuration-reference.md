---
title: Configuration index
description: Find Grasp environment variables, YAML keys, defaults, and what each setting controls.
section: deploy
order: 20
reference: server
keywords: [environment variable, YAML, GRASP, SBGW, defaults, setting, precedence, port]
---

[Deployment configuration](/en/help/configuration/) explains where each setting belongs, how values take effect, and how to verify them. [General settings](/en/help/settings/) documents fields editable in the UI, including capacity and idle reclaim, which are configured through YAML and General settings rather than environment variables.

## Gateway, templates, and sandbox runtime {#gateway}

Browse [Gateway options](/en/help/gateway-reference/) by backend, or inspect the [full deployment reference](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md) for Docker, Kubernetes, E2B, gateway, and sandbox runtime parameters. See [Gateway and previews](/en/help/gateway/) to choose transport and preview policies.

## Grasp server options {#platform}

This table is imported from the server-generated configuration reference. Compose overrides, saved UI settings, and gateway defaults can affect live runtime values; see [Configuration precedence](/en/help/configuration/#precedence) to determine which value wins.
