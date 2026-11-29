DROP INDEX IF EXISTS idx_users_phone;

CREATE UNIQUE INDEX idx_users_phone ON users(phone);
