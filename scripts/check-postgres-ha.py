#!/usr/bin/env python3
"""Exercise a synchronous PostgreSQL promotion and an isolated restore of real Grasp data."""
import base64
from contextlib import ExitStack
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile
import time

from backend_probe import SAFE_ENV, gateway_redis, test_bucket, exercise_api, free_port, wait_ready, write_config

IMAGE = "postgres:16"


def docker(*args, env=None, data=None, check=True, timeout=60):
    result = subprocess.run(["docker", *args], input=data, stdout=subprocess.PIPE, env=env,
                            check=check, timeout=timeout)
    return result.stdout.strip() if result.returncode == 0 else b""


def sql(node, statement):
    return docker("exec", node, "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
                  "-U", "postgres", "-d", "postgres", "-c", statement).decode()


def wait_for(node, check):
    end = time.monotonic() + 50
    while time.monotonic() < end:
        if check():
            return
        time.sleep(.25)
    raise RuntimeError(f"PostgreSQL did not reach the expected state on {node}")


def run_node(network, name, password, *args):
    # Only these disposable containers receive the ephemeral password.
    env = {**os.environ, "POSTGRES_PASSWORD": password, "PGPASSWORD": password}
    docker("run", "--rm", "-d", "--name", name, "--network", network,
           "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD", "-e", "PGPASSWORD",
           *args, env=env, timeout=180)
    wait_for(name, lambda: b"accepting connections" in docker(
        "exec", name, "pg_isready", "-h", "127.0.0.1", "-U", "postgres", check=False))


def start_pair(net, primary, replica, password):
    run_node(net, primary, password, "--network-alias", "primary", IMAGE,
             "postgres", "-c", "synchronous_commit=remote_apply")
    cidr = docker("network", "inspect", net, "-f", "{{(index .IPAM.Config 0).Subnet}}").decode()
    docker("exec", primary, "sh", "-ec",
           'echo "host replication postgres $1 scram-sha-256" >> "$PGDATA/pg_hba.conf"', "sh", cidr)
    sql(primary, "SELECT pg_reload_conf()")
    run_node(net, replica, password, "--user", "postgres", "-e", "PGDATA=/tmp/standby",
             IMAGE, "sh", "-ec", """
                pg_basebackup -D "$PGDATA" -c fast -R -X stream \
                  -d 'host=primary user=postgres application_name=grasp_ha'
                exec postgres -c "listen_addresses=*" -c "synchronous_standby_names="
             """)
    sql(primary, "ALTER SYSTEM SET synchronous_standby_names = 'grasp_ha'")
    sql(primary, "SELECT pg_reload_conf()")
    wait_for(primary, lambda: sql(primary, "SELECT sync_state FROM pg_stat_replication "
                                  "WHERE application_name='grasp_ha' AND state='streaming'") == "sync")
    if sql(primary, "SHOW synchronous_commit") != "remote_apply" or sql(replica, "SELECT pg_is_in_recovery()") != "t":
        raise RuntimeError("synchronous replication was not established")


def exercise(work, node, db, password, phase):
    port = docker("port", node, "5432/tcp").decode().rsplit(":", 1)[1]
    env = {**os.environ, "GRASP_TEST_S3": test_bucket()["endpoint"], "GRASP_DRILL_STAGE": phase, "GRASP_DRILL_DIR": str(work / db),
           "GRASP_DRILL_DATABASE": f"postgres://postgres:{password}@127.0.0.1:{port}/{db}?sslmode=disable"}
    run = subprocess.run([work / "probe", "-test.run=^TestPostgresPromotion$", "-test.v", "-test.timeout=50s"],
                         stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env, timeout=60)
    print(run.stdout.replace(password, "[redacted]"), end="", flush=True)
    if run.returncode or "--- PASS: TestPostgresPromotion" not in run.stdout:
        raise RuntimeError(f"missing successful probe at {phase}")


def node_drill(work, primary, password):
    sql(primary, "CREATE DATABASE grasp_nodes")
    sql(primary, "CREATE DATABASE grasp_gateway")
    port = docker("port", primary, "5432/tcp").decode().rsplit(":", 1)[1]
    database = {"driver": "postgres", "max_open_conns": 8,
                "dsn": f"postgres://postgres:{password}@127.0.0.1:{port}/grasp_nodes?sslmode=disable"}
    gateway_dsn = f"postgres://postgres:{password}@127.0.0.1:{port}/grasp_gateway?sslmode=disable"
    master = base64.b64encode(secrets.token_bytes(32)).decode("ascii")
    key = secrets.token_hex(32)
    control = f"127.0.0.1:{free_port()}"
    addresses = []
    configs = []
    for name in ("first", "second"):
        root = work / name
        root.mkdir()
        port = free_port()
        while f"http://127.0.0.1:{port}" in addresses:
            port = free_port()
        config, url = write_config(root, port, secrets_dir=work / "secrets", database=database, control=control, cluster=True, master_key=master)
        configs.append(config)
        addresses.append(url)
    server = work / "grasp"
    common = dict(SAFE_ENV, GRASP_GATEWAY_SECRET=key)
    tenant = subprocess.run([server, "init", configs[0]], cwd=work, env=common,
                            capture_output=True, text=True, check=True, timeout=40).stdout.splitlines()[-1]
    if not tenant.isalnum():
        raise RuntimeError("init did not emit the installed tenant identifier")
    common["GRASP_TENANT_ID"] = tenant
    guest = f"127.0.0.1:{free_port()}"
    readers = [f"127.0.0.1:{free_port()}" for _ in configs]
    gateway_env = dict(SAFE_ENV, SBGW_BOOTSTRAP_ADDR=guest, SBGW_BOOTSTRAP_URL="http://" + guest,
                      SBGW_BOOTSTRAP_SOURCE="http://" + readers[-1], SBGW_CONTROL_ADDR=control, SBGW_POOL_ID="local", SBGW_RUNNER_ADDR=f"127.0.0.1:{free_port()}", SBGW_RUNNER_URL="wss://pool.invalid/runner",
                      SBGW_REDIS_URL=gateway_redis(), SBGW_DB_DRIVER="postgres", SBGW_DB_DSN=gateway_dsn, SBGW_API_KEYS=key)

    def stop(proc):
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=30)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()

    with ExitStack() as stack:
        log = stack.enter_context((work / "cluster.log").open("w"))

        def launch(command, cwd, env):
            proc = subprocess.Popen(command, cwd=cwd, env=env, stdout=log, stderr=subprocess.STDOUT)
            stack.callback(stop, proc)
            return proc

        launch([work / "gateway"], work, gateway_env)
        servers = [launch([server, config], config.parent, dict(common, TMPDIR=str(config.parent), GRASP_BOOTSTRAP_ADDR=reader))
                   for config, reader in zip(configs, readers)]
        for url, proc in zip(addresses, servers):
            wait_ready(url, proc, 60)
        code = subprocess.run([server, "setup-code", configs[0]], cwd=work, env=common,
                              capture_output=True, text=True, check=True, timeout=30).stdout.strip()

        def switch():
            servers[0].kill()
            servers[0].wait(timeout=10)
            wait_ready(addresses[1], servers[1], 10)
            return addresses[1]

        exercise_api(addresses[0], code, ["artifact", "reference"], switch)
        print("replicas=2 gateway=1 server_redis=off gateway_redis=on after_kill=authenticated same_project=1", flush=True)


def drill(work, net, primary, replica):
    password = secrets.token_hex(24)
    start_pair(net, primary, replica, password)
    node_drill(work, primary, password)
    (work / "postgres").mkdir()
    exercise(work, primary, "postgres", password, "commit")
    # Isolate the old writer before promotion. No external database is accepted.
    failure = time.monotonic()
    docker("kill", primary)
    sql(replica, "SELECT pg_promote(true, 30)")
    wait_for(replica, lambda: sql(replica, "SELECT pg_is_in_recovery()") == "f")
    print(f"promotion_ms={round((time.monotonic()-failure)*1000)}")
    # Keep application writes stopped while taking both halves of the recovery point.
    snapshot = subprocess.check_output(["docker", "exec", replica, "pg_dump", "-U", "postgres",
                                       "-Fc", "postgres"], timeout=60)
    # Only a test manifest is passed between probes. Application files stay in S3.
    (work / "restored").mkdir()
    shutil.copyfile(work / "postgres/checkpoint.json", work / "restored/checkpoint.json")
    exercise(work, replica, "postgres", password, "promoted")
    print(f"service_recovery_ms={round((time.monotonic()-failure)*1000)}")
    start = time.monotonic()
    sql(replica, "CREATE DATABASE restored")
    docker("exec", "-i", replica, "pg_restore", "-U", "postgres", "--exit-on-error",
           "-d", "restored", data=snapshot)
    exercise(work, replica, "restored", password, "restored")
    print(f"restore_ms={round((time.monotonic()-start)*1000)}")


def main():
    net = "grasp-ha-" + secrets.token_hex(8)
    primary, replica = net + "-primary", net + "-standby"
    with tempfile.TemporaryDirectory(prefix="grasp-ha-") as folder:
        work = Path(folder)
        subprocess.run(["go", "test", "-c", "-o", work / "probe", "./cmd/grasp"], check=True)
        subprocess.run(["go", "build", "-o", work / "grasp", "./cmd/grasp"], check=True)
        subprocess.run(["go", "build", "-o", work / "gateway", "./cmd/server"],
                       cwd="sandbox-gateway/gateway", check=True)
        docker("network", "create", net)
        try:
            drill(work, net, primary, replica)
        finally:
            for name in (primary, replica):
                if docker("ps", "-aq", "--filter", f"name=^/{name}$"):
                    docker("rm", "-fv", name, check=False)
            docker("network", "rm", net)


if __name__ == "__main__":
    main()
