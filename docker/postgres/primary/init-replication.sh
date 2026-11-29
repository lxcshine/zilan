#!/bin/bash
# ============================================================================
# PostgreSQL 主库初始化：创建流复制账号并放行复制连接
# ============================================================================
# 由官方 postgres 镜像的 /docker-entrypoint-initdb.d 机制在**首次初始化数据目录**
# 时自动执行一次。已存在数据目录时不会重跑，因此改完本脚本需要重建数据卷。
#
# 依赖环境变量：
#   POSTGRES_USER / POSTGRES_DB   —— 镜像自带，由 compose 传入
#   REPLICATION_USER              —— 复制账号名，默认 repl_user
#   REPLICATION_PASSWORD          —— 复制账号口令，必须显式设置
# ============================================================================
set -euo pipefail

REPLICATION_USER="${REPLICATION_USER:-repl_user}"
if [ -z "${REPLICATION_PASSWORD:-}" ]; then
    echo "[init-replication] ERROR: REPLICATION_PASSWORD is required" >&2
    exit 1
fi

echo "[init-replication] creating replication role '${REPLICATION_USER}'"

# 幂等创建复制角色。口令用单引号包裹，若口令含单引号需自行转义。
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-SQL
DO \$\$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '${REPLICATION_USER}') THEN
        CREATE ROLE ${REPLICATION_USER} WITH REPLICATION LOGIN PASSWORD '${REPLICATION_PASSWORD}';
    ELSE
        ALTER ROLE ${REPLICATION_USER} WITH REPLICATION LOGIN PASSWORD '${REPLICATION_PASSWORD}';
    END IF;
END
\$\$;
SQL

# 放行容器网络内的复制连接。pg_hba.conf 里已有同类的 host all all all 规则，
# 但 replication 是独立的一类连接，必须单独授权，否则副本 pg_basebackup 会
# 报 "no pg_hba.conf entry for replication connection"。
if ! grep -q "replication[[:space:]]*${REPLICATION_USER}" "$PGDATA/pg_hba.conf"; then
    cat >> "$PGDATA/pg_hba.conf" <<-EOF

# --- Zilan streaming replication (added by init-replication.sh) ---
host    replication     ${REPLICATION_USER}     0.0.0.0/0       scram-sha-256
host    replication     ${REPLICATION_USER}     ::/0            scram-sha-256
EOF
    echo "[init-replication] pg_hba.conf updated for replication user"
fi

# 让 pg_hba 生效（无需重启）
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
    -c "SELECT pg_reload_conf();" >/dev/null

echo "[init-replication] done"
