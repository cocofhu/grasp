#!/usr/bin/env python3
"""Start an isolated loopback S3 emulator and require multipart recovery tests.

Use a temporary virtualenv with moto[server]==5.2.7. Only synthetic test
credentials and an in-memory bucket are used.
"""

import logging
import os
import subprocess

import boto3
from moto.server import ThreadedMotoServer


def main():
    logging.getLogger("werkzeug").setLevel(logging.WARNING)
    server = ThreadedMotoServer(ip_address="127.0.0.1", port=0, verbose=False)
    server.start()
    try:
        host, port = server.get_host_and_port()
        url = f"http://{host}:{port}"
        client = boto3.client("s3", endpoint_url=url, region_name="us-east-1",
                              aws_access_key_id="test", aws_secret_access_key="test")
        client.create_bucket(Bucket="grasp-test")
        result = subprocess.run(["go", "test", "-v", "-count=1", "./plugins/storage",
                                 "-run", "^TestSharedS3Objects$"], text=True, stdout=subprocess.PIPE,
                                env={**os.environ, "GRASP_TEST_S3": url}, check=False)
        print(result.stdout, end="")
        if result.returncode or "--- PASS: TestSharedS3Objects " not in result.stdout:
            raise SystemExit("S3 multipart and namespace checks did not pass")
    finally:
        server.stop()


if __name__ == "__main__":
    main()
