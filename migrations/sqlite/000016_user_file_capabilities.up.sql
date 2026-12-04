-- Migration 000016: 普通用户的文件操作能力开关（SQLite 版）
--
-- 与 versioned/000092 同步。默认 1（true）保证存量与新用户行为不变。
-- SQLite 不支持 ADD COLUMN IF NOT EXISTS，迁移框架按版本号只执行一次。

ALTER TABLE users ADD COLUMN can_upload BOOLEAN NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN can_delete BOOLEAN NOT NULL DEFAULT 1;
