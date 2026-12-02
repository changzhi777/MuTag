package repo

import (
	"context"
	"database/sql"

	"mutag/backend/internal/domain"
)

// AssetRepo 资产数据访问。
type AssetRepo struct {
	db *sql.DB
}

const assetCols = `asset_id, tag_id, name, category, model, sn, buy_date, price,
	dept_id, keeper, location, status, unit, warranty_end, remark, created_at, updated_at,
	parent_tag_id, location_id, qty, brand, keeper_phone, warranty_until, lat, lng, located_at, seq`

// GetByTagID 按绑定码取资产。
func (r *AssetRepo) GetByTagID(ctx context.Context, tagID string) (*domain.Asset, error) {
	a, err := scanAsset(r.db.QueryRowContext(ctx,
		`SELECT `+assetCols+` FROM assets WHERE tag_id = ?`, tagID))
	if err != nil {
		return nil, mapErr(err)
	}
	return a, nil
}

// Create 新建资产，返回 asset_id。
func (r *AssetRepo) Create(ctx context.Context, a *domain.Asset) (int64, error) {
	now := nowText()
	// RETURNING 双方言通用（SQLite 3.35+ / PG）——PG 无 LastInsertId
	if a.Seq <= 0 {
		// 业务序号默认 MAX(seq)+1（0008：1 起连续唯一）
		_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM assets`).Scan(&a.Seq)
		a.Seq++
	}
	var id int64
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO assets (tag_id, name, category, model, sn, buy_date, price,
			dept_id, keeper, location, status, unit, warranty_end, remark, created_at, updated_at,
			parent_tag_id, location_id, qty, brand, keeper_phone, warranty_until, lat, lng, located_at, seq)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 RETURNING asset_id`,
		a.TagID, a.Name, a.Category, a.Model, a.Sn, dateToText(a.BuyDate), a.Price,
		a.DeptID, a.Keeper, a.Location, a.Status, a.Unit, dateToText(a.WarrantyEnd), a.Remark,
		now, now,
		a.ParentTagID, a.LocationID, a.Qty, a.Brand, a.KeeperPhone,
		dateToText(a.WarrantyUntil), a.Lat, a.Lng, a.LocatedAt, a.Seq).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// AssetFilter 资产列表筛选条件（财务导出与台账列表共用）。
type AssetFilter struct {
	Keyword string // 模糊匹配 name/tag_id/keeper/sn
	Status  string
	Dept    string
	BuyFrom string // 入账日期下界 YYYY-MM-DD（TEXT 字典序即时间序）
	BuyTo   string
	Seq     int64  // 业务序号精确查找（0008）
	SeqFrom int64  // 序号区间下界（0=不限）
	SeqTo   int64  // 序号区间上界（0=不限）
	SortSeq string // "" 默认 asset_id DESC；"seq_asc"=序号升序；"seq_desc"=序号降序
	// ShowScrap=false（默认）且未指定 Status 时排除已报废（台账默认不显示报废记录）；
	// ShowScrap=true 全量显示；用户主动选 Status=scrapped 时不受此开关影响
	ShowScrap bool
	Page    int
	Size    int // <=0 时不分页（导出全量）
}

// List 分页筛选列表（tag_id DESC = 新码在前；Size<=0 全量不分页）。
func (r *AssetRepo) List(ctx context.Context, f AssetFilter) ([]domain.Asset, int64, error) {
	where := "WHERE 1=1"
	args := []any{}
	if f.Keyword != "" {
		where += " AND (name LIKE ? OR tag_id LIKE ? OR keeper LIKE ? OR sn LIKE ?)"
		kw := "%" + f.Keyword + "%"
		args = append(args, kw, kw, kw, kw)
	}
	if f.Status != "" {
		where += " AND status = ?"
		args = append(args, f.Status)
	}
	if f.Dept != "" {
		where += " AND dept_id = ?"
		args = append(args, f.Dept)
	}
	if f.BuyFrom != "" {
		where += " AND buy_date >= ?"
		args = append(args, f.BuyFrom)
	}
	if f.BuyTo != "" {
		where += " AND buy_date <= ?"
		args = append(args, f.BuyTo)
	}
	if f.Seq > 0 {
		where += " AND seq = ?"
		args = append(args, f.Seq)
	}
	if !f.ShowScrap && f.Status == "" {
		where += " AND status <> ?"
		args = append(args, domain.AssetScrap)
	}
	if f.SeqFrom > 0 {
		where += " AND seq >= ?"
		args = append(args, f.SeqFrom)
	}
	if f.SeqTo > 0 {
		where += " AND seq <= ?"
		args = append(args, f.SeqTo)
	}
	var total int64
	if err := r.db.QueryRowContext(ctx,
		`SELECT count(*) FROM assets `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	orderBy := " ORDER BY asset_id DESC"
	switch f.SortSeq {
	case "seq_asc":
		orderBy = " ORDER BY seq ASC"
	case "seq_desc":
		orderBy = " ORDER BY seq DESC"
	}
	query := `SELECT ` + assetCols + ` FROM assets ` + where + orderBy
	if f.Size > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.Size, (f.Page-1)*f.Size)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var items []domain.Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *a)
	}
	return items, total, rows.Err()
}

// GetBySN 按序列号查资产（财务导入匹配键；SN 非唯一约束，命中多条时由调用方报错）。
func (r *AssetRepo) GetBySN(ctx context.Context, sn string) ([]domain.Asset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+assetCols+` FROM assets WHERE sn = ? ORDER BY asset_id`, sn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	return items, rows.Err()
}

// Update 全字段更新（updated_at 由 SQL 刷新）。
func (r *AssetRepo) Update(ctx context.Context, a *domain.Asset) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE assets SET name=?, category=?, model=?, sn=?, buy_date=?, price=?,
		 dept_id=?, keeper=?, location=?, status=?, unit=?, warranty_end=?, remark=?,
		 parent_tag_id=?, location_id=?, qty=?, brand=?, keeper_phone=?, warranty_until=?,
		 lat=?, lng=?, located_at=?, seq=?,
		 updated_at=?
		 WHERE tag_id=?`,
		a.Name, a.Category, a.Model, a.Sn, dateToText(a.BuyDate), a.Price,
		a.DeptID, a.Keeper, a.Location, a.Status, a.Unit, dateToText(a.WarrantyEnd), a.Remark,
		a.ParentTagID, a.LocationID, a.Qty, a.Brand, a.KeeperPhone,
		dateToText(a.WarrantyUntil), a.Lat, a.Lng, a.LocatedAt, a.Seq,
		nowText(), a.TagID)
	return err
}

// ListByParent 列出某设备下的部件（parent_tag_id = tagID）。
func (r *AssetRepo) ListByParent(ctx context.Context, tagID string) ([]domain.Asset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+assetCols+` FROM assets WHERE parent_tag_id = ? ORDER BY asset_id`, tagID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	return items, rows.Err()
}

// SetStatus 更新资产状态（作废联动用）。
func (r *AssetRepo) SetStatus(ctx context.Context, tagID string, status domain.AssetStatus) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE assets SET status=?, updated_at=? WHERE tag_id=?`,
		status, nowText(), tagID)
	return err
}

// assetScanner 行扫描复用（List 多行 / GetByTagID 单行共用）。
type assetScanner interface{ Scan(dest ...any) error }

func scanAsset(row assetScanner) (*domain.Asset, error) {
	a := &domain.Asset{}
	var category, model, sn, keeper, location, unit, remark, deptID sql.NullString
	var price, lat, lng sql.NullFloat64
	var buyDate, warrantyEnd, createdAt, updatedAt, warrantyUntilNull sql.NullString
	var parentTagID, brand, keeperPhone, locatedAt sql.NullString
	var locationID, qty sql.NullInt64
	var seq sql.NullInt64
	if err := row.Scan(&a.AssetID, &a.TagID, &a.Name, &category, &model, &sn,
		&buyDate, &price, &deptID, &keeper, &location, &a.Status, &unit,
		&warrantyEnd, &remark, &createdAt, &updatedAt,
		&parentTagID, &locationID, &qty, &brand, &keeperPhone,
		&warrantyUntilNull, &lat, &lng, &locatedAt, &seq); err != nil {
		return nil, err
	}
	if seq.Valid {
		a.Seq = seq.Int64
	}
	a.Category = nullToPtr(category)
	a.Model = nullToPtr(model)
	a.Sn = nullToPtr(sn)
	a.DeptID = nullToPtr(deptID)
	a.Keeper = nullToPtr(keeper)
	a.Location = nullToPtr(location)
	a.Unit = nullToPtr(unit)
	a.Remark = nullToPtr(remark)
	if price.Valid {
		a.Price = &price.Float64
	}
	a.ParentTagID = nullToPtr(parentTagID)
	a.Brand = nullToPtr(brand)
	a.KeeperPhone = nullToPtr(keeperPhone)
	a.LocatedAt = nullToPtr(locatedAt)
	if locationID.Valid {
		v := locationID.Int64
		a.LocationID = &v
	}
	if lat.Valid {
		v := lat.Float64
		a.Lat = &v
	}
	if lng.Valid {
		v := lng.Float64
		a.Lng = &v
	}
	a.Qty = int(qty.Int64)
	if !qty.Valid {
		a.Qty = 1
	}
	var err error
	if a.BuyDate, err = dateFromNull(buyDate); err != nil {
		return nil, err
	}
	if a.WarrantyEnd, err = dateFromNull(warrantyEnd); err != nil {
		return nil, err
	}
	if a.WarrantyUntil, err = dateFromNull(warrantyUntilNull); err != nil {
		return nil, err
	}
	if a.CreatedAt, err = timeFromText(createdAt.String); err != nil {
		return nil, err
	}
	if a.UpdatedAt, err = timeFromText(updatedAt.String); err != nil {
		return nil, err
	}
	return a, nil
}
