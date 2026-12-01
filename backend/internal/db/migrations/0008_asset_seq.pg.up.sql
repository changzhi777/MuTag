-- 0008 (PG) 资产业务序号：seq 从 1 起连续唯一、可修改、支持排序与区间筛选。
-- 存量按 asset_id 顺序回填 1..N（窗口函数）；新资产默认 MAX(seq)+1（应用层）。
ALTER TABLE assets ADD COLUMN seq INTEGER;

UPDATE assets SET seq = s.rn
FROM (SELECT asset_id, row_number() OVER (ORDER BY asset_id) AS rn FROM assets) s
WHERE assets.asset_id = s.asset_id;

CREATE UNIQUE INDEX idx_assets_seq ON assets(seq);
