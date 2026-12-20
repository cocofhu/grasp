"""Start a private Docker test pool with the same link TLS as local Compose."""

import secrets
import subprocess
from pathlib import Path


def runner_environment(work, key, port, env):
    tls = work / 'link-tls'
    host = subprocess.check_output(
        ['docker', 'network', 'inspect', 'bridge', '--format', '{{(index .IPAM.Config 0).Gateway}}'],
        text=True,
    ).strip()
    pool = 'ci-' + secrets.token_hex(8)
    helper = Path(__file__).resolve().parents[2] / 'scripts' / 'runner-tls.sh'
    subprocess.run(['bash', helper, tls, host], check=True, stderr=subprocess.DEVNULL)
    env.update(GRASP_LINK_TLS_ADDR=f'{host}:{port}', GRASP_LINK_TLS_DIR=str(tls))
    return {
        'GRASP_RUNNER_CA_FILE': str(tls / 'tls.crt'),
        'GRASP_RUNNER_ID': pool,
        'GRASP_RUNNER_SERVERS': f'https://{host}:{port}',
        'SBGW_API_KEYS': key,
    }


def remove_test_guests(pool):
    if not pool:
        return
    ids = subprocess.check_output(
        ['docker', 'ps', '-aq', '--filter', f'label=grasp.runner.id={pool}'], text=True,
    ).split()
    if ids:
        subprocess.run(['docker', 'rm', '-f', *ids], check=True)
