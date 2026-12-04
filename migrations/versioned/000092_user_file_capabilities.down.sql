-- Rollback 000092: 移除普通用户文件操作能力开关
ALTER TABLE users DROP COLUMN IF EXISTS can_upload;
ALTER TABLE users DROP COLUMN IF EXISTS can_delete;
