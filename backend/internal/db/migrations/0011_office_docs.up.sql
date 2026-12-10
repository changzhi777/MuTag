-- 0011 (SQLite) Web 办公集成：文档中心（Collabora WOPI）。文件本体落盘（OFFICE_DOCS_DIR），本表只存元数据。
-- 纪律：扩展名白名单 docx/pptx/xlsx（应用层校验）；name 含扩展名；仅管理员可操作。
CREATE TABLE IF NOT EXISTS office_docs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,                     -- 展示名，含扩展名
    ext        TEXT NOT NULL,                     -- 小写扩展名：docx | pptx | xlsx
    size_bytes INTEGER NOT NULL,
    created_by INTEGER REFERENCES admins (id),     -- 免鉴权形态为 NULL
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);
