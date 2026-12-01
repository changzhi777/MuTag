-- 0008 (SQLite) 资产业务序号：seq 从 1 起连续唯一、可修改、支持排序与区间筛选。
-- 存量按 asset_id 顺序回填 1..N；新资产默认 MAX(seq)+1（应用层）；删除留洞可手动改补。
ALTER TABLE assets ADD COLUMN seq INTEGER;

-- 回填：按创建顺序 1..N（相关子查询计数）
UPDATE assets SET seq = (SELECT count(*) FROM assets a2 WHERE a2.asset_id <= assets.asset_id);

CREATE UNIQUE INDEX idx_assets_seq ON assets(seq);
