#!/usr/bin/env python3
"""Build and verify a fresh Kubernetes pool in a disposable Linux Docker network."""

import argparse
import base64
from contextlib import ExitStack
import json
import logging
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import subprocess
import tempfile
import threading

import yaml

from k8s_probe import A, B, FaultAPI, Pool, require, wait

ROOT = Path(__file__).resolve().parents[1]
DEPLOY = ROOT / "sandbox-gateway/deploy/k8s"
K3S = "rancher/k3s:v1.33.5-k3s1"
DOCKER = ("docker", "--host=unix:///var/run/docker.sock")
INFRA = ("postgres:16", "redis:7-alpine", "nginx:stable-alpine")


def run(*args, data=None, cwd=ROOT, timeout=600):
    return subprocess.check_output(args, input=data, text=True, cwd=cwd, timeout=timeout).strip()


def docker(*args, **kwargs):
    return run(*DOCKER, *args, **kwargs)


def build_guest(args):
    # startup-check lacks the SSH policy of the toolchains stage. Match it
    # only in this disposable image and check the effective settings.
    context = ROOT / "sandbox-gateway/sandbox"
    recipe = (context / "Dockerfile").read_text() + r"""
FROM bootstrap AS pool-check
RUN mkdir -p /run/sshd && \
    sed -i 's/#PermitRootLogin prohibit-password/PermitRootLogin yes/' /etc/ssh/sshd_config && \
    sed -i 's@session\s*required\s*pam_loginuid.so@session optional pam_loginuid.so@g' /etc/pam.d/sshd && \
    sshd -T | grep -qx 'permitrootlogin yes' && sshd -T | grep -qx 'passwordauthentication yes'
"""
    docker(*args, "--target", "pool-check", "--build-arg", "BASE_IMAGE=ubuntu:22.04", "--build-arg",
           "BOOTSTRAP_BASE=startup-check", "-f", "-", context, data=recipe)


def build(stack, work, tag, sandbox, *, gateway=None):
    revision = run("git", "rev-parse", "HEAD")
    require(not run("git", "status", "--porcelain", "--", "cmd", "plugins", "kernel", "sandbox-gateway",
                    "scripts/build-sandbox-runtime.sh", "go.mod", "go.sum"), "commit build inputs before smoke")
    images = {"grasp": f"grasp:{tag}", "sandbox-gateway": f"sandbox-gateway:{tag}", "universal-sandbox": sandbox}
    if gateway is not None:
        del images["grasp"]
    for image in images.values():
        require(not docker("image", "ls", "-q", image), "temporary image already exists: " + image)
    output = work / "build"
    output.mkdir()
    if gateway is not None:
        # V5 must run the same Gateway binary on both providers.
        shutil.copy(gateway, output / "gateway")
    else:
        run("go", "build", "-ldflags", f"-s -w -X github.com/cocofhu/grasp/plugins/http/internal/version.commit={revision}",
            "-o", output / "grasp", "./cmd/grasp")
        run("go", "build", "-ldflags", "-s -w", "-o", output / "gateway", "./cmd/server", cwd=ROOT / "sandbox-gateway/gateway")
        version = run("bash", "scripts/build-sandbox-runtime.sh", output)
        run("go", "test", "-ldflags", "-s -w", "-c", "-o", work / "live", "./plugins/sandbox/gateway")
        print(f"source={revision} runtime={version}", flush=True)
    for product, image in images.items():
        args = ("build", "--label", "org.opencontainers.image.revision=" + revision, "--label", "grasp.test.run=" + tag,
                "--provenance=false", "-t", image)
        if product == "universal-sandbox":
            build_guest(args)
        else:
            program = ('COPY gateway /gateway\nENTRYPOINT ["/gateway"]' if product == "sandbox-gateway" else
                       'WORKDIR /app\nCOPY grasp /app/grasp-server\nCOPY sandbox-runtime.tgz /app/sandbox-runtime/\n'
                       'ENTRYPOINT ["/app/grasp-server"]')
            docker(*args, "-f", "-", output, data="FROM ubuntu:22.04\n" + program + "\n")
        stack.callback(docker, "image", "rm", "--no-prune", image)
        print(image, docker("image", "inspect", "-f", "{{.Id}}", image), flush=True)
    for image in INFRA:
        if not docker("image", "ls", "-q", image):
            docker("pull", image)
    docker("save", "-o", work / "pool.tar", *images.values(), *INFRA)
    return images, revision


def wait_for_nodes(kubectl):
    # /readyz can succeed before the kubelet has registered any Node.
    wait("first Node registration", lambda: kubectl("get", "nodes", "-o", "name").strip(), 300)
    kubectl("wait", "--for=condition=Ready", "nodes", "--all", "--timeout=5m")


def cluster(stack, work, tag, airgap):
    # No host port bindings, host kubeconfig, reused node or shared storage.
    network = docker("network", "create", tag)
    stack.callback(docker, "network", "rm", network)
    mounts = ["-v", f"{work}/pool.tar:/var/lib/rancher/k3s/agent/images/pool.tar:ro"]
    if airgap:
        mounts.extend(["-v", f"{airgap.resolve(strict=True)}:/var/lib/rancher/k3s/agent/images/base.tar.zst:ro"])
    node = docker("run", "-d", "--privileged", "--network", network, "--tmpfs", "/run", "--tmpfs", "/var/run",
                  "-v", "/var/lib/rancher/k3s", "--cgroupns=private", *mounts, K3S, "server",
                  "--disable=traefik,servicelb,metrics-server", "--disable-network-policy", "--snapshotter=overlayfs",
                  "--flannel-backend=host-gw", "--cluster-cidr=10.134.0.0/16", "--service-cidr=10.135.0.0/16",
                  "--cluster-dns=10.135.0.10")
    stack.callback(docker, "rm", "-fv", node)
    addresses = json.loads(docker("inspect", "-f", "{{json .NetworkSettings.Networks}}", node))[tag]

    # kubectl reads only the kubeconfig generated inside this container.
    def up():
        return subprocess.run([*DOCKER, "exec", node, "kubectl", "get", "--raw=/readyz"],
                              capture_output=True, timeout=60).returncode == 0

    wait("new K3s API", up, 300)
    cfg = yaml.safe_load(docker("exec", node, "cat", "/etc/rancher/k3s/k3s.yaml"))
    cfg["clusters"][0]["cluster"]["server"] = "https://" + addresses["IPAddress"] + ":6443"
    (work / "kubeconfig").write_text(json.dumps(cfg))

    def kubectl(*args, data=None):
        return run("kubectl", "--kubeconfig", work / "kubeconfig", "--cache-dir", work / "kubecache",
                   *args, data=data, timeout=330)

    wait_for_nodes(kubectl)
    for app in ("coredns", "local-path-provisioner"):
        wait(app, lambda: app in kubectl("-n", "kube-system", "get", "deployment", "-o", "name"))
        kubectl("-n", "kube-system", "rollout", "status", "deployment/" + app, "--timeout=5m")
    print(K3S, kubectl("get", "nodes", "-o", "name"), "Ready", flush=True)
    return kubectl, addresses["Gateway"], addresses["IPAddress"]


def tls(work, system, bridge):
    dns = ["sandbox-gateway." + system + ".svc", *(name + ".gateway-peers." + system + ".svc" for name in (A, B))]
    san = ",".join("DNS:" + name for name in dns) + ",IP:" + bridge
    run("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes",
        "-subj", "/CN=grasp-test", "-days", "1", "-addext", "subjectAltName=" + san,
        "-keyout", work / "tls.key", "-out", work / "tls.crt")


def objects(stack, bridge):
    import boto3
    from moto.server import ThreadedMotoServer

    logging.getLogger("werkzeug").setLevel(logging.WARNING)
    server = ThreadedMotoServer(ip_address=bridge, port=0, verbose=False)
    server.start()
    stack.callback(server.stop)
    url = "http://%s:%d" % server.get_host_and_port()
    client = boto3.client("s3", endpoint_url=url, region_name="us-east-1",
                          aws_access_key_id="test", aws_secret_access_key="test")
    client.create_bucket(Bucket="grasp-test")
    return {"GRASP_STORAGE_S3_" + k: v for k, v in dict(ENDPOINT=url, BUCKET="grasp-test", ACCESS_KEY_ID="test",
                                                       SECRET_ACCESS_KEY="test", PATH_STYLE="true").items()}


def manifests(name, namespace, images):
    raw = (DEPLOY / (name + ".example.yaml")).read_text()
    raw = raw.replace("grasp-system", namespace + "-system").replace("grasp-sandboxes", namespace)
    raw = raw.replace("replace-with-your-storage-class", "local-path")
    for product, image in images.items():
        raw = raw.replace("ghcr.io/cocofhu/" + product + ":replace-with-revision", image)
    return list(yaml.safe_load_all(raw))


def install(pool, images, work, source, storage):
    kube, system = pool.kube, pool.system

    def create(kind, name, values, field="stringData"):
        kube("create", "-f", "-", data=json.dumps(dict(apiVersion="v1", kind=kind,
             metadata=dict(namespace=system, name=name), **{field: values})))

    # Namespaces are create-only. The default ServiceAccount may already
    # have been generated by the namespace controller.
    for item in manifests("rbac", pool.namespace, images):
        command = "apply" if item["kind"] == "ServiceAccount" and item["metadata"]["name"] == "default" else "create"
        kube(command, "-f", "-", data=json.dumps(item))
    account = "--as=system:serviceaccount:" + system + ":sandbox-gateway"
    for verb, resource in [("create", "deployments.apps"), ("get", "pods"), ("delete", "pods"),
                           ("get", "secrets"), ("create", "pvc")]:
        require(kube("auth", "can-i", verb, resource, "-n", pool.namespace, account) == "yes", "incomplete RBAC")

    require(kube("auth", "can-i", "get", "pods", "--subresource=log", "-n", pool.namespace, account) == "yes",
            "missing Pod log RBAC")
    try:
        kube("auth", "can-i", "get", "secrets", "-n", system, account)
    except subprocess.CalledProcessError as err:
        require(err.output.strip() == "no", "RBAC check failed")
    else:
        raise RuntimeError("Gateway can read control namespace Secrets")

    def key(name):
        run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", work / name)
        return (work / name).read_text()

    def random_key():
        return base64.b64encode(secrets.token_bytes(32)).decode()

    secret, password = secrets.token_hex(32), secrets.token_hex(32)
    redis_password = secrets.token_hex(32)
    create("Secret", "grasp-secrets", {"gateway-secret": secret, "secrets-key": random_key(),
                                       "server-redis-url": f"redis://:{redis_password}@gateway-redis:6379/1",
                                       "gateway": key("gateway-key"), "sandbox": key("sandbox-key")})
    create("Secret", "grasp-postgres", dict(GRASP_PG_ADMIN_PASSWORD=secrets.token_hex(32),
           GRASP_PG_SERVER_PASSWORD=password, GRASP_PG_GATEWAY_PASSWORD=secrets.token_hex(32)))
    create("ConfigMap", "grasp-postgres-init", {"10-grasp.sql": (ROOT / "deploy/postgres/init.sql").read_text()}, "data")
    create("Secret", "gateway-state", dict(REDIS_PASSWORD=redis_password, SBGW_STATE_KEY=random_key()))
    if storage is not None:
        create("Secret", "grasp-object-store", storage)
    create("Secret", "unrelated", {"keep": "true"})
    create("Secret", "gateway-tls", {f: (work / f).read_text() for f in ("tls.crt", "tls.key")})
    create("ConfigMap", "gateway-ca", {"ca.crt": (work / "tls.crt").read_text()}, "data")
    if pool.api is not None:
        cfg = {"apiVersion": "v1", "kind": "Config", "current-context": "probe",
               "clusters": [{"name": "probe", "cluster": {"server": "https://%s:%d" % pool.api.server_address,
                             "certificate-authority": "/etc/pool-ca/ca.crt"}}],
               "contexts": [{"name": "probe", "context": {"cluster": "probe", "user": "gateway"}}],
               "users": [{"name": "gateway", "user": {"tokenFile": "/var/run/secrets/kubernetes.io/serviceaccount/token"}}]}
    docs = manifests("stack", pool.namespace, images)
    # V5 starts the business Server on the host, outside the pool.
    if storage is None:
        docs = [doc for doc in docs if doc["metadata"]["name"] not in ("grasp", "grasp-config", "grasp-runner-tools")]
    for item in docs:
        if item["metadata"]["name"] == "sandbox-gateway-config":
            config = yaml.safe_load(item["data"]["config.yaml"])
            config["kubernetes"]["imagePullPolicy"] = "Never"
            if pool.api is not None:
                config["kubernetes"].update(inCluster=False, kubeconfig="/etc/sandbox-gateway/probe")
                item["data"]["probe"] = json.dumps(cfg)
            item["data"]["config.yaml"] = yaml.safe_dump(config)
        if item["kind"] == "StatefulSet" and item["metadata"]["name"] == "sandbox-gateway":
            gateway = item["spec"]["template"]["spec"]["containers"][0]
            next(v for v in gateway["env"] if v["name"] == "SBGW_BOOTSTRAP_SOURCE")["value"] = "http://" + source
    for name, selector, port, target in [
        ("a", {"statefulset.kubernetes.io/pod-name": A}, 30090, 8090),
        ("b", {"statefulset.kubernetes.io/pod-name": B}, 30091, 8090),
        ("fixture", {"app": "grasp-postgres"}, 30432, 5432), ("server", {"app": "grasp"}, 30080, 8080)]:
        if storage is None and name in ("fixture", "server"):
            continue
        create("Service", "test-" + name, dict(type="NodePort", selector=selector, publishNotReadyAddresses=True,
               ports=[dict(port=target, nodePort=port)]), "spec")
    # Avoid unpacking postgres:16 concurrently for the DB and both init containers.
    state = [doc for doc in docs if doc["metadata"]["name"] in ("grasp-postgres", "gateway-redis")]
    kube("create", "-f", "-", data=yaml.safe_dump_all(state))
    for target in ("statefulset/grasp-postgres", "deployment/gateway-redis"):
        pool.control("rollout", "status", target, "--timeout=5m")
    kube("create", "-f", "-", data=yaml.safe_dump_all(doc for doc in docs if doc not in state))
    kube("create", "--dry-run=server", "-f", "-", data=yaml.safe_dump_all(manifests("ingress", pool.namespace, images)))
    pool.rollout()
    if storage is not None:
        pool.control("rollout", "status", "deployment/grasp", "--timeout=5m")
    return secret, f"postgres://grasp:{password}@{pool.node}:30432/grasp?sslmode=disable"


def live(pool, work, source, secret, dsn):
    env = dict(PATH=os.environ["PATH"], HOME=str(work), TEST_POSTGRES_DSN=dsn, GRASP_LIVE_POOL="cluster",
               GRASP_RUNTIME_BUNDLE=str(work / "build/sandbox-runtime.tgz"), GRASP_LIVE_INJECT_LISTEN=source,
               GRASP_LIVE_RESUME_DRIVER="kubernetes", GRASP_GATEWAY_SECRET=secret,
               GRASP_LIVE_GATEWAY=f"http://{pool.node}:30091", GRASP_LIVE_K8S_PEER=f"http://{pool.node}:30090")
    phases = ["created", "taken", "released", "restored", "online"]
    with subprocess.Popen([work / "live", "-test.run=^TestLiveRunnerWorkspaceResume$", "-test.v", "-test.timeout=25m"],
                          env=env, cwd=work, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as process:
        try:
            try:
                pool.timeout(process)
            except RuntimeError:
                if process.poll() is not None:
                    for line in process.stdout:
                        if not line.startswith("K8S "):
                            print(line.rstrip(), flush=True)
                raise
            for line in process.stdout:
                if not line.startswith("K8S "):
                    print(line.rstrip(), flush=True)
                    continue
                _, phase, native, binding = line.split()
                require(phases and phases.pop(0) == phase, "unexpected checkpoint")
                pool.exercise(phase, native, binding)
                print(phase, file=process.stdin, flush=True)
            require(process.wait() == 0 and not phases, "live exercise failed or skipped")
        finally:
            if process.poll() is None:
                process.kill()
    pool.empty()
    require(pool.api.count == 2 and pool.sql("select count(*) from sandboxes") == "0", "replay or leaked allocation")
    print("ok   2 Deployment POSTs, 0 allocations, 0 workload objects/PVs", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    tag = "v3-" + secrets.token_hex(6)
    parser.add_argument("--namespace", default=tag, help="new workload namespace, control namespace adds -system")
    parser.add_argument("--sandbox-image", default="universal-sandbox:" + tag, help="unused temporary local build tag")
    parser.add_argument("--airgap-images", type=Path, help="matching K3s amd64 .tar.zst for offline startup")
    args = parser.parse_args()
    if not re.fullmatch("[a-z][a-z0-9-]{0,42}[a-z0-9]", args.namespace):
        parser.error("expected a short DNS label")
    if not re.fullmatch("[a-z0-9][a-z0-9._/-]*:[A-Za-z0-9_][A-Za-z0-9_.-]*", args.sandbox_image):
        parser.error("expected an explicit temporary image tag")
    with tempfile.TemporaryDirectory(prefix=tag) as tmp, ExitStack() as stack:
        work = Path(tmp)
        images, revision = build(stack, work, tag, args.sandbox_image)
        kube, bridge, node = cluster(stack, work, tag, args.airgap_images)
        tls(work, args.namespace + "-system", bridge)
        ca = kube("get", "configmap", "kube-root-ca.crt", "-o", "jsonpath={.data.ca\\.crt}")
        api = stack.enter_context(FaultAPI(bridge, node, ca, work, args.namespace))
        threading.Thread(target=api.serve_forever, daemon=True).start()
        stack.callback(api.shutdown)
        pool = Pool(kube, args.namespace, node, api)
        with socket.socket() as sock:
            sock.bind((bridge, 0))
            source = "%s:%d" % sock.getsockname()
        secret, dsn = install(pool, images, work, source, objects(stack, bridge))
        health = json.loads(run("curl", "--noproxy", "*", "-fsS", f"http://{node}:30080/api/health"))
        require(health["commit"] == revision[:7], "Server revision mismatch")
        pool.probes()
        live(pool, work, source, secret, dsn)


if __name__ == "__main__":
    main()
