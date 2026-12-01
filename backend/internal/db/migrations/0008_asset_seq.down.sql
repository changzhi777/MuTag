-- 0008 (SQLite down) 移除资产业务序号。
DROP INDEX IF EXISTS idx_assets_seq;
ALTER TABLE assets DROP COLUMN seq;
