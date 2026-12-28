# Disposable guest for scripts/e2b-recovery-smoke.py --mock-image only.
FROM ubuntu:22.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl openssh-server python3 git jq procps && rm -rf /var/lib/apt/lists/*
COPY scripts/grasp-bootstrap.sh /grasp-bootstrap.sh
COPY IMAGE_LEVEL /etc/grasp-image-level
# Match the pre-existing workspace in a standard template.
RUN install -d -m 0755 /root/workspace && rm -f /etc/ssh/ssh_host_* && chmod +x /grasp-bootstrap.sh && \
    echo 'PermitRootLogin prohibit-password' >/etc/ssh/sshd_config.d/00-test.conf && \
    ln -s /opt/grasp-runtime/current/bin/backend /usr/local/bin/backend && \
    ln -s /opt/grasp-runtime/current/share/backend /usr/local/share/backend
