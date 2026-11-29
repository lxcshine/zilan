-- Migration 000015: users.phone 唯一索引容忍"无手机号"（SQLite 版）
--
-- 与 versioned/000091 同步：邮箱注册用户的 phone 为空时不应占用唯一索引
-- 名额，否则第二个邮箱账号注册必然失败。

UPDATE users SET phone = NULL WHERE phone = '';

DROP INDEX IF EXISTS idx_users_phone;

CREATE UNIQUE INDEX idx_users_phone ON users(phone)
    WHERE phone IS NOT NULL AND phone <> '';
