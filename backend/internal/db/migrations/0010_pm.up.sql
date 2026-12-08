-- 0010 (SQLite) 项目管理模块：账号项目角色 + 项目 / 里程碑 / 费用 / 变更履历 / 月度快照 / 字典 / 导入批次。
-- 纪律：项目编号永不复用；项目只能取消不能删，里程碑与费用只能作废（voided_at）；
-- 枚举一律不用 CHECK 约束（应用层按字典校验，避免新增选项被静默吞掉）；金额以「分」存整数。
ALTER TABLE admins ADD COLUMN pm_role TEXT NOT NULL DEFAULT 'admin'; -- admin | owner | finance | viewer

CREATE TABLE IF NOT EXISTS pm_projects (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    code           TEXT NOT NULL UNIQUE,             -- P+年份+三位流水，永不复用
    name           TEXT NOT NULL,
    dept           TEXT NOT NULL,                    -- 字典 dept
    ptype          TEXT NOT NULL,                    -- 字典 ptype
    owner_admin_id INTEGER NOT NULL REFERENCES admins (id),
    priority       TEXT NOT NULL,                    -- high | medium | low
    approve_date   TEXT NOT NULL,                    -- YYYY-MM-DD 立项日期
    plan_start     TEXT NOT NULL,                    -- YYYY-MM-DD
    plan_end       TEXT NOT NULL,                    -- YYYY-MM-DD
    actual_end     TEXT,                             -- 结项时填
    status         TEXT NOT NULL,                    -- not_started | ongoing | paused | accepted | cancelled
    stage          TEXT,
    progress       INTEGER NOT NULL DEFAULT 0,       -- 0~100
    budget_cents   INTEGER NOT NULL DEFAULT 0,
    risk_level     TEXT NOT NULL,                    -- high | medium | low | none
    risks          TEXT,
    next_action    TEXT,
    remark         TEXT,
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now')),
    updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_pm_projects_status ON pm_projects (status);
CREATE INDEX IF NOT EXISTS idx_pm_projects_dept   ON pm_projects (dept);
CREATE INDEX IF NOT EXISTS idx_pm_projects_owner  ON pm_projects (owner_admin_id);
CREATE INDEX IF NOT EXISTS idx_pm_projects_end    ON pm_projects (plan_end);

CREATE TABLE IF NOT EXISTS pm_milestones (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id    INTEGER NOT NULL REFERENCES pm_projects (id),
    name          TEXT NOT NULL,
    plan_start    TEXT NOT NULL,                    -- YYYY-MM-DD
    plan_end      TEXT NOT NULL,                    -- YYYY-MM-DD
    actual_end    TEXT,
    responsible   TEXT,
    status        TEXT NOT NULL,                    -- todo | doing | done | delayed
    progress      INTEGER NOT NULL DEFAULT 0,
    deliverable   TEXT,
    delay_reason  TEXT,
    remark        TEXT,
    sort          INTEGER NOT NULL DEFAULT 0,
    voided_at     TEXT,                             -- 作废时间（NULL=有效）
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_pm_milestones_project ON pm_milestones (project_id, sort);

CREATE TABLE IF NOT EXISTS pm_expenses (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id     INTEGER NOT NULL REFERENCES pm_projects (id),
    spent_date     TEXT NOT NULL,                   -- YYYY-MM-DD
    category       TEXT NOT NULL,                   -- 字典 expense_category
    description    TEXT,
    vendor         TEXT,
    voucher_no     TEXT,
    amount_cents   INTEGER NOT NULL,               -- > 0，应用层校验
    pay_method     TEXT NOT NULL,                   -- 字典 pay_method
    invoice_status TEXT NOT NULL,                   -- not_invoiced | invoiced | not_needed
    handler        TEXT,
    remark         TEXT,
    voided_at      TEXT,                            -- 作废时间（NULL=有效）
    created_by     INTEGER,
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now')),
    updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_pm_expenses_project ON pm_expenses (project_id, spent_date);

CREATE TABLE IF NOT EXISTS pm_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES pm_projects (id),
    entity_type TEXT NOT NULL,                      -- project | milestone | expense
    entity_id   INTEGER NOT NULL,
    action      TEXT NOT NULL,                      -- create | update | void
    actor_id    INTEGER,
    actor       TEXT NOT NULL,
    changes     TEXT NOT NULL DEFAULT '{}',         -- JSON：{字段: {old, new}}
    note        TEXT,                               -- 预算调整依据 / 审批编号
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_pm_events_project ON pm_events (project_id, created_at);

CREATE TABLE IF NOT EXISTS pm_snapshots (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    period     TEXT NOT NULL UNIQUE,                -- YYYY-MM
    data       TEXT NOT NULL,                       -- JSON：月末时点各项目快照
    item_count INTEGER NOT NULL DEFAULT 0,
    created_by INTEGER,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now'))
);

CREATE TABLE IF NOT EXISTS pm_dicts (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    dict_type TEXT NOT NULL,                        -- dept | ptype | expense_category | pay_method
    value     TEXT NOT NULL,
    label     TEXT NOT NULL,
    sort      INTEGER NOT NULL DEFAULT 0,
    active    INTEGER NOT NULL DEFAULT 1,           -- 0=停用（存量数据保留取值，新数据不可选）
    UNIQUE (dict_type, value)
);

CREATE TABLE IF NOT EXISTS pm_import_batches (
    batch_id       TEXT PRIMARY KEY,
    kind           TEXT NOT NULL,                   -- projects | expenses | full
    file_name      TEXT,
    summary        TEXT NOT NULL DEFAULT '{}',      -- JSON：计数
    items          TEXT NOT NULL DEFAULT '{}',      -- JSON：全量明细（含回滚所需 id）
    status         TEXT NOT NULL DEFAULT 'pending',      -- pending | confirmed | rolled_back
    actor          TEXT NOT NULL,
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f+00:00', 'now')),
    confirmed_at   TEXT,
    rolled_back_at TEXT
);
