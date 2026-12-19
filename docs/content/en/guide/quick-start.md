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

You need a Linux host with Git, Docker, and Docker Compose installed. The startup script pulls the published images and starts both the Grasp server and its Docker sandbox gateway on the host. For shared hosts, production environments, Kubernetes, or E2B, start with [Deployment configuration](/en/help/configuration/).

> This release needs a separate empty database for each of Grasp and the gateway, fresh data directories and dedicated sandbox resources. Existing data will not migrate automatically. Keep the previous deployment and its data together for rollback.

## Start the published stack {#start}

The release Compose setup uses host networking. By default, Grasp and the Docker gateway listen on all host interfaces on ports `8080` and `8899`. For local evaluation, restrict both ports to localhost with host firewall or security group rules.

```bash
git clone https://github.com/cocofhu/grasp.git
cd grasp
./start.sh -d
```

Open [http://localhost:8080](http://localhost:8080) on the host, run `./start.sh setup-code` to issue a one-time setup code, and create the first administrator account in the browser (use `./start.sh dev setup-code` for the source development mode).

Verify both health endpoints from the host:

```bash
curl -fsS http://localhost:8080/api/health
curl -fsS http://localhost:8899/healthz
```

The gateway pulls the sandbox image on demand when you create your first sandbox. Run `./start.sh pull` ahead of time if you want to pre-pull the image. Once healthy, follow [First run](/en/guide/first-run/) to configure models and agents.

## Everyday commands {#commands}

| Command | Effect |
| --- | --- |
| `./start.sh logs` | Stream live service logs. |
| `./start.sh restart` | Recreate release services while keeping `.localdata`. |
| `./start.sh down` | Stop and remove release containers while keeping `.localdata`. |
| `./start.sh pull` | Update release images and pre-pull the default sandbox image. |
| `./start.sh dev -d` | Run the local source development stack with frontend hot reload. |

## Back up app data and attachments {#backup}

Include the database, application data, gateway state, and encryption key in a single backup set so restored attachment references, sandbox records, and credentials remain consistent:

| Location | Content |
| --- | --- |
| `.localdata/db` | SQLite database and journal files. |
| `.localdata/app-data` | Agent configuration and default attachment blobs. Back up your custom path if `GRASP_BLOBS_ROOT` is set. |
| `.localdata/gateway` | Sandbox gateway state directory. |
| Deployment config and original `GRASP_SECRETS_KEY` | Restore server configuration and decrypt stored credentials. |

Sandbox working files follow their own [save and restore policy](/en/help/sandbox-lifecycle/). Pause writes or take a consistent snapshot when backing up application data. If restored attachments display `blob:` errors or return 404, verify that the database and blobs directory came from the same backup set. To use MySQL, PostgreSQL, or S3-compatible storage for workspace archives, see [Storage and backups](/en/help/storage/).
