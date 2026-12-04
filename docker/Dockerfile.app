# ============================================================================
# 知澜 Zilan · 主应用镜像
# ============================================================================
# 默认全部使用国内镜像源（apt 阿里 / Go goproxy.cn / pip 清华 / npm 淘宝），
# 无需额外构建参数即可在国内网络下构建。如需改回官方源，把对应 ARG 置空：
#   docker build --build-arg APT_MIRROR= --build-arg GOPROXY_ARG= ...
# ============================================================================

# Build stage
FROM golang:1.26-bookworm AS builder

WORKDIR /app

# ---------- 国内源 ----------
# apt：阿里云。debian bookworm 使用 deb822 格式的 debian.sources。
ARG APT_MIRROR=mirrors.aliyun.com
# 兼容旧参数名（历史 compose 传的是 APK_MIRROR_ARG），仅作回退
ARG APK_MIRROR_ARG
# Go 模块代理：七牛 goproxy.cn（含 sum.golang.google.cn 校验镜像）
ARG GOPROXY_ARG=https://goproxy.cn,direct
ARG GOSUMDB_ARG=sum.golang.google.cn
ARG GOPRIVATE_ARG
# pip：清华 TUNA
ARG PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple
ARG PIP_TRUSTED_HOST=pypi.tuna.tsinghua.edu.cn
# duckdb 扩展从 extensions.duckdb.org 下载，无国内镜像。
# 置 1 则下载失败仅告警不中断构建（代价：数据分析的 Excel/地理图层读取不可用）。
ARG DUCKDB_EXT_OPTIONAL=1

ENV GOPRIVATE=${GOPRIVATE_ARG}
ENV GOPROXY=${GOPROXY_ARG}
ENV GOSUMDB=${GOSUMDB_ARG}
ENV PIP_INDEX_URL=${PIP_INDEX_URL}
ENV PIP_TRUSTED_HOST=${PIP_TRUSTED_HOST}
ENV DUCKDB_EXT_OPTIONAL=${DUCKDB_EXT_OPTIONAL}

# 切换 apt 源并安装编译依赖（libsqlite3-dev 供 cgo SQLite / FTS5 使用）
RUN MIRROR="${APT_MIRROR:-$APK_MIRROR_ARG}"; \
    if [ -n "$MIRROR" ]; then \
        sed -i "s@deb.debian.org@${MIRROR}@g; s@security.debian.org@${MIRROR}@g" \
            /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get update && \
    apt-get install -y --no-install-recommends git build-essential libsqlite3-dev ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# Install migrate tool（走 GOPROXY，国内可达）
RUN go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest

# Copy go mod and sum files
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/download cmd/download
# 复用上一步 go mod download 已填充的模块缓存。此前这里没有挂载，
# 导致 duckdb-go-bindings 的 30MB 预编译静态库要从 goproxy 重新下载一次，
# 而国内代理对这种大 zip 经常 connection reset → 构建在 4 分钟处直接失败。
# 加上缓存挂载后命中已下载模块，不再重复下载；外加重试兜底。
RUN --mount=type=cache,target=/go/pkg/mod bash -c 'for i in 1 2 3 4; do go run cmd/download/duckdb/duckdb.go && exit 0; echo "duckdb download attempt $i failed, retrying"; sleep 5; done; exit 1'
# 扩展下载被跳过时该目录可能不存在，而后续 COPY --from=builder /root/.duckdb
# 要求源路径必须存在，否则构建失败。这里兜底建目录。
RUN mkdir -p /root/.duckdb
COPY . .

# Get version and commit info for build injection
ARG VERSION_ARG
ARG COMMIT_ID_ARG
ARG BUILD_TIME_ARG
ARG GO_VERSION_ARG

ENV VERSION=${VERSION_ARG}
ENV COMMIT_ID=${COMMIT_ID_ARG}
ENV BUILD_TIME=${BUILD_TIME_ARG}
ENV GO_VERSION=${GO_VERSION_ARG}

# Build the application with version info
# make build-prod 已带 -tags sqlite_fts5，产物名由 Makefile 的 BINARY_NAME 决定（Zilan）
# GOGC=20 + -p=1：本机物理内存仅 1.7G，Go 编译默认并行/低 GC 会把工作集顶到 3G 以上，
# 触发 swap 抖动（/proc/pressure/io full>80%），编译两小时只推进 1 分钟 CPU。
# 这里用激进 GC + 串行编译换取低内存占用（CPU 本来就大量空闲）。
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOGC=20 GOFLAGS=-p=1 make build-prod
RUN --mount=type=cache,target=/go/pkg/mod cp -r /go/pkg/mod/github.com/yanyiwu/ /app/yanyiwu/

# ============================================================================
# Final stage
# ============================================================================
FROM debian:12.12-slim

WORKDIR /app

ARG APT_MIRROR=mirrors.aliyun.com
ARG APK_MIRROR_ARG
ARG PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple
ARG PIP_TRUSTED_HOST=pypi.tuna.tsinghua.edu.cn
ARG NPM_REGISTRY=https://registry.npmmirror.com

ENV PIP_INDEX_URL=${PIP_INDEX_URL}
ENV PIP_TRUSTED_HOST=${PIP_TRUSTED_HOST}
ENV npm_config_registry=${NPM_REGISTRY}

# Create a non-root user first
RUN useradd -m -s /bin/bash appuser

# 先切 apt 源再装任何包：阿里云源为 http，无需先装 ca-certificates。
# 此前顺序相反，第一次 apt-get update 会直连 deb.debian.org，在国内极慢（实测 >20 分钟）。
RUN MIRROR="${APT_MIRROR:-$APK_MIRROR_ARG}"; \
    if [ -n "$MIRROR" ]; then \
        sed -i "s@deb.debian.org@${MIRROR}@g; s@security.debian.org@${MIRROR}@g" \
            /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# 安装运行期依赖（apt 源已在上一步切换为国内源）
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential postgresql-client default-mysql-client tzdata sed curl bash vim wget \
        libsqlite3-0 \
        python3 python3-pip python3-dev libffi-dev libssl-dev \
        nodejs npm \
        gosu \
        ffmpeg qpdf && \
    apt-get clean && \
    rm -rf /var/lib/apt/lists/*

# pip / npm 国内源持久化（容器内后续 pip install、Skills 装包同样走国内源）
RUN mkdir -p /etc/pip.conf.d && \
    printf '[global]\nindex-url = %s\ntrusted-host = %s\ntimeout = 120\n' \
        "$PIP_INDEX_URL" "$PIP_TRUSTED_HOST" > /etc/pip.conf && \
    npm config set registry "$NPM_REGISTRY" --location=global && \
    python3 -m pip install --break-system-packages --upgrade pip setuptools wheel && \
    # uv/uvx 走 pip 国内源安装，替代原先 curl https://astral.sh/uv/install.sh
    # （该脚本从 GitHub 拉二进制，国内常失败）。pip 装的 uv 自带 uvx 入口。
    python3 -m pip install --break-system-packages uv && \
    command -v uvx && \
    mkdir -p /home/appuser/.local/bin && \
    chown -R appuser:appuser /home/appuser

# Create data directories and set permissions
# /app/logs   —— 应用日志与全链路追踪 JSONL
# /data/db    —— SQLite 部署数据目录（PostgreSQL 部署下为空）
# /data/backups —— 本地备份目标目录
RUN mkdir -p /data/files /data/db /data/backups /app/logs && \
    chown -R appuser:appuser /app /data

# Copy migrate tool from builder stage
COPY --from=builder /go/bin/migrate /usr/local/bin/
COPY --from=builder /app/yanyiwu/ /go/pkg/mod/github.com/yanyiwu/

# Copy the binary from the builder stage
COPY --from=builder /app/config ./config
COPY --from=builder /app/scripts ./scripts
COPY --from=builder /app/migrations ./migrations
COPY --from=builder /app/dataset/samples ./dataset/samples
COPY --from=builder /app/skills/preloaded ./skills/preloaded
# Keep a read-only backup so bind-mount cannot erase built-in skills
COPY --from=builder /app/skills/preloaded ./skills/_builtin
COPY --from=builder /root/.duckdb /home/appuser/.duckdb
# ⚠️ 产物名必须与 Makefile 的 BINARY_NAME 一致。此前这里写死 WeKnora，
# 而 BINARY_NAME 早已改为 Zilan，导致 COPY 阶段直接失败、镜像构建不出来。
COPY --from=builder /app/Zilan .

# Copy and make entrypoint script executable
COPY --from=builder /app/scripts/docker-entrypoint.sh ./scripts/docker-entrypoint.sh

RUN chmod +x ./scripts/*.sh

EXPOSE 8080

ENTRYPOINT ["./scripts/docker-entrypoint.sh"]
CMD ["./Zilan"]
