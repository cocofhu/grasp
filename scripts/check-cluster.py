#!/usr/bin/env python3
"""Require the distributed storage tests to pass on their real drivers."""
import json
import os
import subprocess
import sys

from backend_probe import test_bucket

REQUIRED = {
    "TestConcurrentOpenAndRestart": ("sqlite", "postgres", "mysql"),
    "TestIndependentSessionExecutions": ("sqlite", "postgres", "mysql"),
    "TestProductBootstrapAndReopen": ("sqlite", "postgres", "mysql"),
    "TestOfflineKeyRotation": ("sqlite", "postgres", "mysql"),
    "TestLeaseClockAfterLockWait": ("mysql", "postgres"),
    "TestExecutionFencing": ("sqlite", "postgres", "mysql"),
    "TestConcurrentFirstAdmissions": ("sqlite", "postgres", "mysql"),
    "TestConcurrentWorkspaceCaptures": ("sqlite", "postgres", "mysql"),
    "TestConcurrentRetiredDeletes": ("sqlite", "postgres", "mysql"),
    "TestStreamAcrossNodes": ("sqlite", "postgres", "mysql"),
    "TestJournalResolvesUnknownCommit": ("sqlite", "postgres", "mysql"),
    "TestTakeoverRollsBackWithQueue": ("sqlite", "postgres", "mysql"),
    "TestPeerNotificationLoad": ("postgres/poll", "mysql/poll", "postgres/redis", "mysql/redis"),
    "TestClusterOwnerKilled": ("postgres", "mysql"),
    "TestClusterConnectionLoss": ("postgres", "mysql"),
    "TestForwardEdit": ("sqlite", "postgres", "mysql"),
}


def main():
    missing = [key for key in ("TEST_MYSQL_DSN", "TEST_POSTGRES_DSN", "TEST_REDIS_ADDR") if not os.getenv(key)]
    if missing:
        sys.exit("Set dedicated test services for " + ", ".join(missing))
    pending = {f"{case}/{db}" for case, drivers in REQUIRED.items() for db in drivers}
    single = {"TestRedisEmptyRestart", "TestRedisRecovery", "TestAccountMutationRequiresAudit", "TestSharedS3Objects"}
    pending.update(single)
    cmd = ["go", "test", "-json", "-count=1", "-timeout=2m", "./plugins/conversation/queue", "./plugins/redis", "./plugins/agent-loop/execution/session",
            "./plugins/workspace-changes/internal/app",
            "./cmd/grasp", "./cmd/grasp/serverschema", "./plugins/identity", "./plugins/storage", "./plugins/storage/database",
           "-run", "^(" + "|".join([*REQUIRED, *sorted(single)]) + ")$"]
    with subprocess.Popen(cmd, env={**os.environ, "GRASP_CLUSTER_TEST": "1", "GRASP_TEST_S3": test_bucket()["endpoint"]},
                          text=True, stdout=subprocess.PIPE) as runner:
        for line in runner.stdout:
            event = json.loads(line)
            if event["Action"] == "output":
                print(event["Output"], end="")
            elif event["Action"] == "pass":
                pending.discard(event.get("Test"))
        status = runner.wait()
    if pending:
        sys.exit("Missing, skipped or failed checks " + ", ".join(sorted(pending)))
    return status


if __name__ == "__main__":
    sys.exit(main())
