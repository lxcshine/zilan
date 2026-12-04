-- Rollback 000016: 移除普通用户文件操作能力开关（SQLite 版）
ALTER TABLE users DROP COLUMN can_upload;
ALTER TABLE users DROP COLUMN can_delete;
