-- 0009 (PG) 管理员首登强制设密：must_set_password 标记（TRUE=下次登录须自设密码）。
ALTER TABLE admins ADD COLUMN must_set_password BOOLEAN NOT NULL DEFAULT FALSE;
