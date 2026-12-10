-- 0011 (PG) Web 办公集成：文档中心（Collabora WOPI）。文件本体落盘（OFFICE_DOCS_DIR），本表只存元数据。
-- 纪律：扩展名白名单 docx/pptx/xlsx（应用层校验）；name 含扩展名；仅管理员可操作。
CREATE TABLE IF NOT EXISTS office_docs (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,                     -- 展示名，含扩展名
    ext        TEXT NOT NULL,                     -- 小写扩展名：docx | pptx | xlsx
    size_bytes BIGINT NOT NULL,
    created_by BIGINT REFERENCES admins (id),     -- 免鉴权形态为 NULL
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
