-- 0009 (SQLite) 管理员首登强制设密：must_set_password 标记（1=下次登录须自设密码）。
-- 创建账号时可预置临时密码+标记；登录响应携带标记，前端强制进入设密页；设密成功后标记清零。
ALTER TABLE admins ADD COLUMN must_set_password INTEGER NOT NULL DEFAULT 0;
