-- Migration 000091: users.phone 唯一索引容忍"无手机号"
--
-- 背景：000082 建的 idx_users_phone 是普通唯一索引。邮箱注册用户的 phone
-- 在 Go 里是零值 ""，写入 varchar 列后就是一个真实值；PostgreSQL 的唯一
-- 索引只对 NULL 放行多行，空串不行。结果：第一个邮箱账号注册成功后，第二
-- 个邮箱账号必然撞唯一约束，接口返回 500「failed to create user」。
--
-- 修复分两层：
--   1) 存量数据：把空串统一成 NULL（语义就是"没有手机号"）。
--   2) 索引改为部分唯一索引：只对真实的手机号去重，NULL/空串一律放行。
-- 代码侧（repository.CreateUser）同时改为 phone 为空时省略该列，落库 NULL。

UPDATE users SET phone = NULL WHERE phone = '';

DROP INDEX IF EXISTS idx_users_phone;

CREATE UNIQUE INDEX idx_users_phone ON users(phone)
    WHERE phone IS NOT NULL AND phone <> '';
