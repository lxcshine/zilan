-- Migration 000092: 普通用户的文件操作能力开关（系统管理员可控）
--
-- 背景：新增「用户管理」功能，系统管理员需要能限制某个普通用户上传/删除文件。
--
-- 设计要点：
--   1) 两列默认 true —— 存量用户与新注册用户的行为完全不变，
--      只有管理员显式关闭时才生效，避免升级即降权。
--   2) 用 NOT NULL + DEFAULT，读取时无需处理 NULL 分支。
--   3) 系统管理员不受这两列约束（守卫中间件对 is_system_admin 直接放行），
--      因此不存在「管理员把自己锁死」的情况。

ALTER TABLE users ADD COLUMN IF NOT EXISTS can_upload BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS can_delete BOOLEAN NOT NULL DEFAULT TRUE;
