// pm_meta_repo.go 项目管理域数据访问：字典（含默认值播种）与月度快照。
package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"mutag/backend/internal/domain"
)

// ErrExists 已存在（如快照 period 唯一冲突）。
var ErrExists = errors.New("already exists")

// ---------------------------------------------------------------------------
// 字典
// ---------------------------------------------------------------------------

// PmDictRepo 字典数据访问（字典项只能停用不能删）。
type PmDictRepo struct{ db *sql.DB }

// ListAll 全部字典项（按类型、sort、id）。
func (r *PmDictRepo) ListAll(ctx context.Context) ([]domain.PmDict, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, dict_type, value, label, sort, active FROM pm_dicts ORDER BY dict_type, sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmDict{}
	for rows.Next() {
		var d domain.PmDict
		if err := rows.Scan(&d.ID, &d.DictType, &d.Value, &d.Label, &d.Sort, &d.Active); err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

// IsActive 某取值是否为该类型的启用项（新数据只能选启用项）。
func (r *PmDictRepo) IsActive(ctx context.Context, dictType, value string) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pm_dicts WHERE dict_type = ? AND value = ? AND active = 1)`,
		dictType, value).Scan(&ok)
	return ok, err
}

// UpsertType 整类保存：载荷内的项新增或更新；载荷里没出现的既有项停用（不删）。
func (r *PmDictRepo) UpsertType(ctx context.Context, dictType string, items []domain.PmDict) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pm_dicts SET active = 0 WHERE dict_type = ?`, dictType); err != nil {
		_ = tx.Rollback()
		return err
	}
	for i, it := range items {
		sort := it.Sort
		if sort <= 0 {
			sort = i + 1
		}
		active := 1
		if it.Active == 0 {
			active = 0
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE pm_dicts SET label = ?, sort = ?, active = ? WHERE dict_type = ? AND value = ?`,
			it.Label, sort, active, dictType, it.Value)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO pm_dicts (dict_type, value, label, sort, active) VALUES (?, ?, ?, ?, ?)`,
			dictType, it.Value, it.Label, sort, active); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// pmDefaultDicts 字典默认值（与台账模板的下拉选项一致）。
func pmDefaultDicts() []domain.PmDict {
	return []domain.PmDict{
		{DictType: domain.PmDictDept, Value: "rd", Label: "研发部", Sort: 1},
		{DictType: domain.PmDictDept, Value: "marketing", Label: "市场部", Sort: 2},
		{DictType: domain.PmDictDept, Value: "sales", Label: "销售部", Sort: 3},
		{DictType: domain.PmDictDept, Value: "ops", Label: "运营部", Sort: 4},
		{DictType: domain.PmDictDept, Value: "finance", Label: "财务部", Sort: 5},
		{DictType: domain.PmDictDept, Value: "admin", Label: "行政部", Sort: 6},
		{DictType: domain.PmDictDept, Value: "other", Label: "其他", Sort: 7},

		{DictType: domain.PmDictPtype, Value: "rd", Label: "产品研发", Sort: 1},
		{DictType: domain.PmDictPtype, Value: "marketing", Label: "市场活动", Sort: 2},
		{DictType: domain.PmDictPtype, Value: "internal", Label: "内部管理", Sort: 3},
		{DictType: domain.PmDictPtype, Value: "delivery", Label: "客户交付", Sort: 4},
		{DictType: domain.PmDictPtype, Value: "procurement", Label: "基建采购", Sort: 5},
		{DictType: domain.PmDictPtype, Value: "other", Label: "其他", Sort: 6},

		{DictType: domain.PmDictExpenseCategory, Value: "labor", Label: "人力成本", Sort: 1},
		{DictType: domain.PmDictExpenseCategory, Value: "hardware", Label: "软硬件采购", Sort: 2},
		{DictType: domain.PmDictExpenseCategory, Value: "outsourcing", Label: "外包服务", Sort: 3},
		{DictType: domain.PmDictExpenseCategory, Value: "marketing", Label: "市场推广", Sort: 4},
		{DictType: domain.PmDictExpenseCategory, Value: "travel", Label: "差旅", Sort: 5},
		{DictType: domain.PmDictExpenseCategory, Value: "venue", Label: "场地", Sort: 6},
		{DictType: domain.PmDictExpenseCategory, Value: "other", Label: "其他", Sort: 7},

		{DictType: domain.PmDictPayMethod, Value: "transfer", Label: "转账", Sort: 1},
		{DictType: domain.PmDictPayMethod, Value: "reimburse", Label: "报销", Sort: 2},
		{DictType: domain.PmDictPayMethod, Value: "cash", Label: "现金", Sort: 3},
		{DictType: domain.PmDictPayMethod, Value: "other", Label: "其他", Sort: 4},
	}
}

// EnsurePmDictDefaults 幂等播种字典默认值（已存在的项——包括被停用的——不动）。
func EnsurePmDictDefaults(ctx context.Context, db *sql.DB) error {
	for _, d := range pmDefaultDicts() {
		var exists bool
		if err := db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pm_dicts WHERE dict_type = ? AND value = ?)`,
			d.DictType, d.Value).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO pm_dicts (dict_type, value, label, sort, active) VALUES (?, ?, ?, ?, 1)`,
			d.DictType, d.Value, d.Label, d.Sort); err != nil {
			if IsUniqueErr(err) { // 双机同时首启：对方已插入
				continue
			}
			return fmt.Errorf("seed pm dict %s/%s: %w", d.DictType, d.Value, err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 月度快照
// ---------------------------------------------------------------------------

// PmSnapshotRepo 月度快照数据访问。
type PmSnapshotRepo struct{ db *sql.DB }

// Create 写入快照；period 已存在返回 ErrExists（双机并发补生成靠它去重）。
func (r *PmSnapshotRepo) Create(ctx context.Context, s *domain.PmSnapshot) error {
	data, err := json.Marshal(s.Data)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO pm_snapshots (period, data, item_count, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		s.Period, string(data), s.ItemCount, s.CreatedBy, nowText())
	if IsUniqueErr(err) {
		return ErrExists
	}
	return err
}

// List 快照列表（月份倒序）。
func (r *PmSnapshotRepo) List(ctx context.Context) ([]domain.PmSnapshot, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, period, item_count, created_by, created_at FROM pm_snapshots ORDER BY period DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmSnapshot{}
	for rows.Next() {
		var s domain.PmSnapshot
		var createdBy sql.NullInt64
		var createdAt sql.NullString
		if err := rows.Scan(&s.ID, &s.Period, &s.ItemCount, &createdBy, &createdAt); err != nil {
			return nil, err
		}
		if createdBy.Valid {
			s.CreatedBy = createdBy.Int64
		}
		if s.CreatedAt, err = timeFromText(createdAt.String); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// Get 按月份取快照（含 data）。
func (r *PmSnapshotRepo) Get(ctx context.Context, period string) (*domain.PmSnapshot, error) {
	var s domain.PmSnapshot
	var data sql.NullString
	var createdBy sql.NullInt64
	var createdAt sql.NullString
	if err := r.db.QueryRowContext(ctx,
		`SELECT id, period, data, item_count, created_by, created_at FROM pm_snapshots WHERE period = ?`, period).
		Scan(&s.ID, &s.Period, &data, &s.ItemCount, &createdBy, &createdAt); err != nil {
		return nil, mapErr(err)
	}
	if err := json.Unmarshal([]byte(data.String), &s.Data); err != nil {
		return nil, fmt.Errorf("snapshot data json: %w", err)
	}
	if createdBy.Valid {
		s.CreatedBy = createdBy.Int64
	}
	var err error
	if s.CreatedAt, err = timeFromText(createdAt.String); err != nil {
		return nil, err
	}
	return &s, nil
}
