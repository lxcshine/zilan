#!/bin/bash
# ============================================================================
# PostgreSQL 只读副本（standby）启动脚本
# ============================================================================
# 首次启动：数据目录为空 → 用 pg_basebackup 从主库拉全量并写入
#            standby.signal + primary_conninfo（-R 参数自动生成）。
# 之后启动：数据目录已有内容 → 直接以 standby 身份启动，持续接收 WAL 流。
#
# 依赖环境变量：
#   PRIMARY_HOST / PRIMARY_PORT   —— 主库地址（compose 服务名与端口）
#   REPLICATION_USER / REPLICATION_PASSWORD
#   PGDATA                        —— 镜像自带，默认 /var/lib/postgresql/data
#
# 语义：standby 默认 read-only，正好承担读写分离里的只读查询流量。
# ============================================================================
set -euo pipefail

: "${PRIMARY_HOST:?PRIMARY_HOST is required}"
: "${REPLICATION_USER:?REPLICATION_USER is required}"
: "${REPLICATION_PASSWORD:?REPLICATION_PASSWORD is required}"
PRIMARY_PORT="${PRIMARY_PORT:-5432}"

if [ ! -s "$PGDATA/PG_VERSION" ]; then
    echo "[replica] PGDATA empty, running pg_basebackup from ${PRIMARY_HOST}:${PRIMARY_PORT}"

    # 清空可能残留的初始化文件（官方镜像可能已放过 lost+found 之类）
    find "$PGDATA" -mindepth 1 -maxdepth 1 -exec rm -rf {} + 2>/dev/null || true

    # 以 postgres 用户身份执行：容器默认以 root 启动，若 root 直接写 PGDATA，
    # 后续 postgres 进程会因属主不对而无法启动。
    mkdir -p "$PGDATA"
    chown -R postgres:postgres "$PGDATA"

    # 主库可能还在初始化，重试直到成功，避免副本容器先起时直接退出。
    attempt=0
    until gosu postgres env PGPASSWORD="$REPLICATION_PASSWORD" pg_basebackup \
            -h "$PRIMARY_HOST" \
            -p "$PRIMARY_PORT" \
            -U "$REPLICATION_USER" \
            -D "$PGDATA" \
            -Fp -Xs -P -R; do
        attempt=$((attempt + 1))
        if [ "$attempt" -ge 60 ]; then
            echo "[replica] pg_basebackup failed after ${attempt} attempts, giving up" >&2
            exit 1
        fi
        echo "[replica] pg_basebackup failed (attempt ${attempt}), retry in 5s..."
        sleep 5
    done
    echo "[replica] base backup completed"

    # 显式确认 hot_standby，允许只读查询（PG 默认即 on，这里写死避免被覆盖）
    if [ -f "$PGDATA/postgresql.auto.conf" ]; then
        grep -q 'hot_standby' "$PGDATA/postgresql.auto.conf" || \
            echo "hot_standby = 'on'" >> "$PGDATA/postgresql.auto.conf"
    fi
fi

echo "[replica] starting postgres in standby mode"
exec docker-entrypoint.sh postgres \
    -c hot_standby=on \
    -c wal_receiver_status_interval=5s
