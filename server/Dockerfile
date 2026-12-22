# grasp 镜像(构建上下文 = 仓库根,因为要把 web/ 前端一起打进来)。
#
# 硬性约定(deployment docs):**配置不打进镜像**。这里只构建并
# 承载业务二进制 + 前端静态产物;运行时配置由环境变量 + ConfigMap 挂载的
# CONFIG_PATH 提供,镜像内不 COPY 任何配置 / 密钥。
#
# go-sqlite3 使用 CGO。构建层和运行层统一采用 Debian Bookworm 的 glibc。

# 国内构建优先使用七牛镜像。竖线让 Go 在超时和 5xx 时也能切换代理。
FROM golang:1.26-bookworm AS go-base
ENV GOPROXY="https://goproxy.cn|https://proxy.golang.org|direct" \
    GOSUMDB=sum.golang.google.cn

# --- 构建时选择 ---
FROM go-base AS feature-selection
WORKDIR /src
COPY sandbox-gateway/link/ /src/sandbox-gateway/link/
ARG GRASP_PLUGINS=profiles/full.yaml
COPY ${GRASP_PLUGINS} /src/${GRASP_PLUGINS}
COPY plugins/ /src/plugins/
COPY codingtools/ /src/codingtools/
COPY go.mod go.sum architecture.json ./
COPY modules/ ./modules/
COPY cmd/gen-plugins/ ./cmd/gen-plugins/
COPY cmd/gen-codingtools/ ./cmd/gen-codingtools/
COPY internal/buildmanifest/ ./internal/buildmanifest/
COPY internal/clicatalog/backend.go ./internal/clicatalog/backend.go
COPY web/src/locales/en/pages.json /src/web/src/locales/en/pages.json
COPY web/src/locales/zh-CN/pages.json /src/web/src/locales/zh-CN/pages.json
COPY web/src/assets/provider-logos/ /src/web/src/assets/provider-logos/
COPY sandbox-gateway/sandbox/Dockerfile sandbox-gateway/sandbox/IMAGE_LEVEL /src/sandbox-gateway/sandbox/
COPY sandbox-gateway/sandbox/scripts/install-agent.sh /src/sandbox-gateway/sandbox/scripts/install-agent.sh
COPY sandbox-gateway/scripts/agent-e2e-matrix.json /src/sandbox-gateway/scripts/agent-e2e-matrix.json
RUN mkdir -p internal/envauth internal/modelconfig/api/toolpolicy internal/runtime \
        /src/web/src/data /src/sandbox-gateway/sandbox/internal/provider \
    && go run ./cmd/gen-plugins -manifest "$GRASP_PLUGINS" \
    && go run ./cmd/gen-codingtools -manifest "$GRASP_PLUGINS"

# --- Web (Vite) 构建 ---
# Node 24 与 ci-web 对齐。commander 15 要求 >=22.12；js-beautify 2 带上的
# nopt 10 要求 ^24.15，浮动标签 node:24 当前满足。
FROM node:24-bookworm-slim AS web-builder
# Keep repo-relative layout: web build runs ../scripts/assert-no-approving-brand.mjs
# which walks its parent as the project root. WORKDIR /web would put that parent
# at /, and the guard would scan the whole image (OOM).
WORKDIR /src/web
# 构建优先从官方源按 lockfile / integrity 安装，网络不通时使用 .npmrc
# 的镜像源。两条路径均限制超时与重试间隔，避免持续故障阻塞发布。
COPY web/package*.json web/.npmrc ./
RUN npm ci --no-audit --no-fund --registry=https://registry.npmjs.org \
      --replace-registry-host=always \
      --fetch-retries=2 --fetch-retry-maxtimeout=30000 --fetch-timeout=120000 || \
    npm ci --no-audit --no-fund \
      --replace-registry-host=always \
      --fetch-retries=2 --fetch-retry-maxtimeout=30000 --fetch-timeout=120000
COPY web/ ./
COPY plugins/ /src/plugins/
COPY --from=feature-selection /src/web/src/plugins/ ./src/plugins/
COPY --from=feature-selection /src/web/src/data/codingtools.generated.json ./src/data/codingtools.generated.json
COPY scripts/assert-no-approving-brand.mjs /src/scripts/assert-no-approving-brand.mjs
# Sibling of /src/web, matching the frontend import of the Go effort catalog.
COPY internal/modelconfig/api/toolpolicy/provider_efforts.json /src/internal/modelconfig/api/toolpolicy/provider_efforts.json
RUN NODE_OPTIONS=--max-old-space-size=4096 npm run build

# --- 沙箱运行时包 ---
# backend 与 startup.sh 等脚本打成 sandbox-runtime.tgz，随服务端下发给
# 沙箱（沙箱镜像只含环境 + grasp-bootstrap.sh）。见 scripts/build-sandbox-runtime.sh。
FROM go-base AS sandbox-runtime
WORKDIR /src
COPY sandbox-gateway/link/ /src/sandbox-gateway/link/
COPY sandbox-gateway/sandbox/go.mod sandbox-gateway/sandbox/go.sum sandbox-gateway/sandbox/
RUN cd sandbox-gateway/sandbox && go mod download
COPY sandbox-gateway/sandbox/ sandbox-gateway/sandbox/
COPY scripts/build-sandbox-runtime.sh scripts/
RUN scripts/build-sandbox-runtime.sh /out

# `docker build --target sandbox-runtime-export --output type=local,dest=<dir>` 导出运行时包（CI 用）。
FROM scratch AS sandbox-runtime-export
COPY --from=sandbox-runtime /out/sandbox-runtime.tgz /

# --- Go 构建 ---
FROM go-base AS build
WORKDIR /src
COPY sandbox-gateway/link/ /src/sandbox-gateway/link/
COPY go.mod go.sum ./
COPY plugins/ /src/plugins/
RUN go mod download
COPY kernel/ ./kernel/
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=feature-selection /src/internal/serverschema/tables_gen.go ./internal/serverschema/tables_gen.go
COPY --from=feature-selection /src/internal/router/mounts_gen.go ./internal/router/mounts_gen.go
COPY --from=feature-selection /src/internal/agentcapabilities/tools_gen.go ./internal/agentcapabilities/tools_gen.go
COPY --from=feature-selection /src/cmd/grasp/plugins_gen.go ./cmd/grasp/plugins_gen.go
COPY --from=feature-selection /src/internal/plugintest/registry_gen.go ./internal/plugintest/registry_gen.go
COPY --from=feature-selection /src/internal/modelconfig/api/toolpolicy/codingtools_gen.go ./internal/modelconfig/api/toolpolicy/codingtools_gen.go
COPY --from=feature-selection /src/internal/envauth/codingtools_gen.go ./internal/envauth/codingtools_gen.go
COPY --from=feature-selection /src/internal/runtime/codingtools_gen.go ./internal/runtime/codingtools_gen.go
COPY --from=feature-selection /src/internal/clicatalog/codingtools_gen.go ./internal/clicatalog/codingtools_gen.go
# 前端产物随二进制由 Go 进程从文件系统服务(非 go:embed)。
COPY --from=web-builder /src/web/dist /src/web/dist
# Optional revision stamp for the overview-page service commit badge.
# Production images have no .git (root .dockerignore); pass GIT_COMMIT or
# GITHUB_SHA as build-arg. Empty args still produce a working binary.
ARG GIT_COMMIT=""
ARG GITHUB_SHA=""
RUN COMMIT_SHA="${GIT_COMMIT:-$GITHUB_SHA}" && \
    CGO_ENABLED=1 go build -trimpath \
      -ldflags="-s -w -X github.com/cocofhu/grasp/internal/version.commit=${COMMIT_SHA}" \
      -o /out/grasp-server ./cmd/grasp
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/grasp ./cmd/doctor

# --- 运行 ---
FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends --only-upgrade libgnutls30 perl-base && \
    rm -rf /var/lib/apt/lists/*
# Runner and Runtime open outbound links to Server. Only the Docker Runner needs the Docker CLI.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
WORKDIR /app
COPY --from=build /out/grasp-server /app/grasp-server
COPY --from=build /out/grasp /app/grasp
COPY --from=build /src/web/dist /app/web/dist
COPY --from=sandbox-runtime /out/sandbox-runtime.tgz /app/sandbox-runtime/sandbox-runtime.tgz

# 数据落 SQLite,挂到持久卷;端口与默认 DB 路径可被部署的 env 覆盖。
ENV GRASP_PORT=8080 \
    GRASP_DB=/data/grasp.db
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/app/grasp-server"]
