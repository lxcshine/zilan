-- 回滚：恢复为普通唯一索引（要求 phone 无重复非空值，且空串需重新归一）
DROP INDEX IF EXISTS idx_users_phone;

CREATE UNIQUE INDEX idx_users_phone ON users(phone);
