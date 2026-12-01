# syntax=docker/dockerfile:1.7
# Tencent Cloud Agent Sandbox (AGS) adapter for a pinned Grasp environment image.
# AGS runs the image itself, so it must contain envd; everything else stays in
# the base image and the server-delivered runtime bundle.
#
#   docker build --platform=linux/amd64 -f ags.Dockerfile \
#     --build-arg BASE_IMAGE=ghcr.io/cocofhu/universal-sandbox@sha256:<digest> \
#     -t <tcr-or-ccr>/<namespace>/grasp-ags:<version> .
ARG BASE_IMAGE
ARG ENVD_IMAGE=ccr.ccs.tencentyun.com/ags-image/envd:v0.5.14@sha256:339efc1a2186ae32b9cbe388c0069c33f9c844361d7dcbc830f4e9863d6e8e51

FROM ${ENVD_IMAGE} AS envd

FROM ${BASE_IMAGE}
COPY --from=envd --chmod=755 /usr/bin/envd /usr/bin/envd
# Same login-shell defaults prepare-template.py writes for E2B templates.
COPY --chmod=644 <<'GRASP_PROFILE' /etc/profile.d/grasp-e2b-env.sh
for p in /root/go/bin /usr/local/go/bin /bin /sbin /usr/bin /usr/sbin /usr/local/bin /usr/local/sbin /root/.local/bin; do case ":$PATH:" in *":$p:"*) ;; *) PATH="$p:$PATH" ;; esac; done
unset p
export PATH
export PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
GRASP_PROFILE
