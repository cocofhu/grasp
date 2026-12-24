#!/usr/bin/env python3
"""Start an isolated loopback S3 emulator and require multipart recovery tests.

Use a temporary virtualenv with moto[server]==5.2.7. Only synthetic test
credentials and an in-memory bucket are used.
"""

import os
import subprocess

from backend_probe import test_bucket


def main():
    cases = ["TestSharedS3Objects", "TestCatalogSurvivesControllerReplacement", "TestS3QueueIO"]
    result = subprocess.run(["go", "test", "-v", "-count=1", "./plugins/storage", "./plugins/agent/catalog", "./plugins/conversation/queue",
                             "-run", "^(" + "|".join(cases) + ")$"], text=True, stdout=subprocess.PIPE,
                            env={**os.environ, "GRASP_TEST_S3": test_bucket()["endpoint"]}, check=False)
    print(result.stdout, end="")
    if result.returncode or any(f"--- PASS: {name} " not in result.stdout for name in cases):
        raise SystemExit("S3 multipart, catalog, queue and namespace checks did not pass")


if __name__ == "__main__":
    main()
