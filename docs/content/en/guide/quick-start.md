---
title: Start Grasp
navTitle: Quick start
description: Install Grasp with Docker Compose and create the first administrator.
section: start
order: 10
keywords: [install, self-host, start.sh, Docker, sign in, doctor]
---

![Animation: prepare a Linux host, clone the repository, run ./start.sh -d to start the gateway and Grasp, then create the first admin on port 8080 with the code from ./start.sh setup-code.](/assets/help/video/quickstart-en.mp4)

## Prepare a host {#prerequisites}

Use a Linux host with Git, Docker, and Docker Compose. The startup script pulls published images and runs Grasp and its Docker gateway on the host. For a shared or production host, Kubernetes, or E2B, start with [Deployment and configuration](/en/help/configuration/).

## Start the published stack {#start}

The published stack uses host networking. By default, Grasp and the Docker gateway listen on every host interface, on ports 8080 and 8899 respectively. For a local installation, use firewall or security group rules to restrict both ports to local access.

```bash
git clone https://github.com/cocofhu/grasp.git
cd grasp
./start.sh -d
```

Open [http://localhost:8080](http://localhost:8080) on the host. Run `./start.sh setup-code` and use the one-time code to create the first administrator. Use `./start.sh dev setup-code` for the source stack. Start with empty databases and data volumes and give each installation its own sandbox resources.

Check both services from the host.

```bash
curl -fsS http://localhost:8080/api/health
curl -fsS http://localhost:8899/healthz
```

The gateway pulls the sandbox image when you first create a sandbox. To warm the image beforehand, run `./start.sh pull`. Then follow [Your first run](/en/guide/first-run/) to set up a model and an agent.

## Everyday commands {#commands}

| Command | Effect |
| --- | --- |
| `./start.sh logs` | Follow service logs. |
| `./start.sh restart` | Recreate release-stack services and keep `.localdata`. |
| `./start.sh down` | Stop release-stack services and keep `.localdata`. |
| `./start.sh pull` | Refresh the release images and warm the default sandbox image. |
| `./start.sh dev -d` | Run the source development stack with frontend hot reload. |

## Back up app data and attachments {#backup}

Keep the database, app data, gateway state, and original deployment key in one recovery set. This preserves attachment references, sandbox records, and saved credentials together.

| Location | Content |
| --- | --- |
| `.localdata/db` | The SQLite database and its related files. |
| `.localdata/app-data` | Agent configuration and default attachment storage. Include the custom path if you set `GRASP_BLOBS_ROOT`. |
| `.localdata/gateway` | Gateway records. |
| Deployment configuration and original `GRASP_SECRETS_KEY` | Restore deployment settings and decrypt existing credentials. |

Sandbox working files follow their own [save and restore policy](/en/help/sandbox-lifecycle/). Pause writes or take a consistent snapshot when backing up application data. If restored attachments show `blob:` errors or return 404, check that the database and attachment directory came from the same backup. To switch to MySQL or PostgreSQL, or keep workspace archives in S3, see [Storage and backups](/en/help/storage/).
