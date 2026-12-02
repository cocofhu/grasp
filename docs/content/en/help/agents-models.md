---
title: Configure credentials, model groups, and agents
navTitle: Model groups and agents
description: Understand how accounts, coding tools, model groups, and agents fit together, and verify which model a turn used.
section: use
order: 30
keywords: [model group, inheritance, credential, API Base URL, API key, Codex, primary, auxiliary, agent]
---

![Animation: an account is added in Credentials, then a tool, account, main model, auxiliary models and reasoning are saved as a model group. An agent either inherits the defaults or picks several groups with one marked as default. At run time this chain decides the actual model, and the run information beside the reply records the tool, model and usage.](/assets/help/video/modelchain-en.mp4)

## Add an account {#credentials}

Open Settings → Credentials to add a tool authorization or an API account. Some tools rely on vendor sign-in, while tools supporting compatible protocols can also connect to custom model endpoints. Selecting a coding tool updates the form with its supported options.

| Field | What to enter | Effect |
| --- | --- | --- |
| API account name | A name identifying the service or environment | Identifies the account in pickers. |
| API key or token | A credential issued by the provider | Authenticates upstream requests. |
| API Base URL | The provider's API base URL | Sets the endpoint for model requests. |
| Protocol and authentication | The provider's supported protocol and header scheme | Controls tool compatibility and request format. Add custom headers only when required by the provider. |
| Model ID | The provider's full model identifier | Selects the target model. Retry catalog loading or enter the ID manually if lookup fails. |

Store secrets in the credentials form; agent profiles hold only references to credentials or model groups. When a tool authorization expires, update the existing account in place so all bound model groups and agents pick up the refreshed credential automatically. These accounts serve coding tools and models only; for sites, third-party APIs or servers an Agent works with, add [Agent credentials](/en/help/agent-credentials/) instead.

## Save a model group {#model-groups}

Open Settings → Credentials → Model groups. A model group bundles a **coding tool, account, models, and reasoning settings** into a reusable profile.

| Field | Effect |
| --- | --- |
| Model group name | Identifies the group in pickers and run metadata, distinguishing models that share a name across providers or tools. |
| Coding tool | Determines which agent CLI runs in the sandbox. Create a separate group to use a different tool. |
| Model source | Selects either a tool authorization or a compatible API account and sets the outbound route. |
| Main model | Default model for the group. Supported tools can leave this unset to use their built-in default. |
| Auxiliary models | Configures tool-specific secondary roles or adds extra models to the selectable list. Available roles depend on the coding tool. |
| Reasoning options | Configures supported reasoning parameters for the tool and model; settings apply alongside the group. |

## Bind the group to an agent {#binding}

Open Settings → Agent studio and configure the agent's model settings (shared defaults sit at the top of the list):

- **Inherit defaults**: uses the model groups and default group bound on the defaults entry.
- **Choose groups**: binds a specific subset of groups or all active groups. When multiple groups are bound, designate a default group; automated workflow runs use the default group's main model.

Disabling or deleting a model group invalidates bindings that reference it. Update affected agents to an active group before starting a new run.

Saving a model group refreshes pickers in other tabs of the same browser; switching groups mid-session takes effect on the next turn. To audit what ran, inspect the run metadata beside each reply for the coding tool, model, reasoning effort, and token usage.

## Which model a turn actually uses {#resolution}

1. When an agent inherits defaults, Grasp resolves the model groups and default group from the defaults entry first.
2. Automated workflow runs use the default group's main model and reasoning settings.
3. In Solo and interactive chats, you can switch model groups, models, and reasoning effort within the agent's allowed scope starting on the next turn.

Changing the model or reasoning effort within the same group updates chat settings only. Switching to another model group—especially one with a different coding tool—updates the tool configuration and environment inside the same sandbox and restarts the agent process. The workspace, uncommitted changes, and Git credentials remain intact without re-cloning; if switching fails, the previous configuration is restored automatically.
