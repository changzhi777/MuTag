// pm_repo.go 项目管理域数据访问：项目 / 里程碑 / 费用 / 变更履历。
// 写操作统一接收 DBTx（*sql.DB 或 *sql.Tx），调用方用 Store.PmTx 把业务写入与履历写进同一事务。
// 金额列为「分」整数；日期为 YYYY-MM-DD 文本；时间戳由应用层显式传值（双方言通用）。
package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"mutag/backend/internal/domain"
)

// DBTx 读写接口（*sql.DB 与 *sql.Tx 均满足）。
type DBTx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// PmTx 在一个事务里执行 fn（SQLite 单连接：fn 内的全部读写须走传入的 tx）。
func (s *Store) PmTx(ctx context.Context, fn func(DBTx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// IsUniqueErr 唯一约束冲突（SQLite "UNIQUE constraint failed" / PG SQLSTATE 23505）。
func IsUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE") || strings.Contains(msg, "unique constraint") || strings.Contains(msg, "23505")
}

// pmScanner 行扫描复用。
type pmScanner interface{ Scan(dest ...any) error }

// ---------------------------------------------------------------------------
// 项目
// ---------------------------------------------------------------------------

// PmProjectRepo 项目数据访问。
type PmProjectRepo struct{ db *sql.DB }

// pmProjectFrom 项目查询的公共 FROM：带出负责人显示名与未作废费用合计（派生列 spent）。
const pmProjectFrom = ` FROM pm_projects p
	LEFT JOIN admins a ON a.id = p.owner_admin_id
	LEFT JOIN (SELECT project_id, SUM(amount_cents) AS spent
	           FROM pm_expenses WHERE voided_at IS NULL GROUP BY project_id) s ON s.project_id = p.id `

const pmProjectCols = `p.id, p.code, p.name, p.dept, p.ptype, p.owner_admin_id,
	COALESCE(NULLIF(a.display_name, ''), a.username, ''),
	p.priority, p.approve_date, p.plan_start, p.plan_end, p.actual_end, p.status, p.stage,
	p.progress, p.budget_cents, p.risk_level, p.risks, p.next_action, p.remark, p.created_at, p.updated_at,
	COALESCE(s.spent, 0)`

func scanPmProject(row pmScanner) (*domain.PmProject, error) {
	p := &domain.PmProject{}
	var actualEnd, stage, risks, nextAction, remark, createdAt, updatedAt sql.NullString
	if err := row.Scan(&p.ID, &p.Code, &p.Name, &p.Dept, &p.Ptype, &p.OwnerAdminID, &p.OwnerName,
		&p.Priority, &p.ApproveDate, &p.PlanStart, &p.PlanEnd, &actualEnd, &p.Status, &stage,
		&p.Progress, &p.BudgetCents, &p.RiskLevel, &risks, &nextAction, &remark, &createdAt, &updatedAt,
		&p.SpentCents); err != nil {
		return nil, mapErr(err)
	}
	p.ActualEnd = nullToPtr(actualEnd)
	p.Stage = nullToPtr(stage)
	p.Risks = nullToPtr(risks)
	p.NextAction = nullToPtr(nextAction)
	p.Remark = nullToPtr(remark)
	var err error
	if p.CreatedAt, err = timeFromText(createdAt.String); err != nil {
		return nil, err
	}
	if p.UpdatedAt, err = timeFromText(updatedAt.String); err != nil {
		return nil, err
	}
	return p, nil
}

// PmProjectFilter 项目列表筛选。
type PmProjectFilter struct {
	Keyword       string // 模糊匹配 code / name
	Dept          string
	Status        string
	Ptype         string
	OwnerID       int64 // 0=不限
	Risk          string
	ShowCancelled bool   // false 且未指定 Status 时排除已取消（台账默认不显示已取消项目）
	Sort          string // code_desc（默认）| code_asc | plan_end_asc | plan_end_desc | updated_desc | progress_asc
	Page, Size    int    // Size<=0 不分页
}

// List 筛选列表（含派生列）。
func (r *PmProjectRepo) List(ctx context.Context, f PmProjectFilter) ([]domain.PmProject, int64, error) {
	where := "WHERE 1=1"
	args := []any{}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		where += " AND (UPPER(p.code) LIKE UPPER(?) OR p.name LIKE ?)"
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	if f.Dept != "" {
		where += " AND p.dept = ?"
		args = append(args, f.Dept)
	}
	if f.Status != "" {
		where += " AND p.status = ?"
		args = append(args, f.Status)
	}
	if !f.ShowCancelled && f.Status == "" {
		where += " AND p.status <> ?"
		args = append(args, domain.PmCancelled)
	}
	if f.Ptype != "" {
		where += " AND p.ptype = ?"
		args = append(args, f.Ptype)
	}
	if f.OwnerID > 0 {
		where += " AND p.owner_admin_id = ?"
		args = append(args, f.OwnerID)
	}
	if f.Risk != "" {
		where += " AND p.risk_level = ?"
		args = append(args, f.Risk)
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM pm_projects p `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	orderBy := " ORDER BY p.code DESC"
	switch f.Sort {
	case "code_asc":
		orderBy = " ORDER BY p.code ASC"
	case "plan_end_asc":
		orderBy = " ORDER BY p.plan_end ASC, p.code ASC"
	case "plan_end_desc":
		orderBy = " ORDER BY p.plan_end DESC, p.code ASC"
	case "updated_desc":
		orderBy = " ORDER BY p.updated_at DESC"
	case "progress_asc":
		orderBy = " ORDER BY p.progress ASC, p.code ASC"
	}
	query := `SELECT ` + pmProjectCols + pmProjectFrom + where + orderBy
	if f.Size > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.Size, (f.Page-1)*f.Size)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []domain.PmProject{}
	for rows.Next() {
		p, err := scanPmProject(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *p)
	}
	return items, total, rows.Err()
}

// ListAll 全量（含已取消；看板聚合与快照用）。
func (r *PmProjectRepo) ListAll(ctx context.Context) ([]domain.PmProject, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+pmProjectCols+pmProjectFrom+` ORDER BY p.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmProject{}
	for rows.Next() {
		p, err := scanPmProject(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *p)
	}
	return items, rows.Err()
}

// Get 按 id 取项目（含派生列）。
func (r *PmProjectRepo) Get(ctx context.Context, id int64) (*domain.PmProject, error) {
	p, err := scanPmProject(r.db.QueryRowContext(ctx,
		`SELECT `+pmProjectCols+pmProjectFrom+` WHERE p.id = ?`, id))
	if err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// GetByCode 按项目编号取项目。
func (r *PmProjectRepo) GetByCode(ctx context.Context, code string) (*domain.PmProject, error) {
	p, err := scanPmProject(r.db.QueryRowContext(ctx,
		`SELECT `+pmProjectCols+pmProjectFrom+` WHERE p.code = ?`, code))
	if err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// NextCode 生成下一个项目编号 P+年份+三位流水：取当年最大流水 +1（永不复用）。
func (r *PmProjectRepo) NextCode(ctx context.Context, q DBTx, year int) (string, error) {
	prefix := fmt.Sprintf("P%d-", year)
	rows, err := q.QueryContext(ctx, `SELECT code FROM pm_projects WHERE code LIKE ?`, prefix+"%")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	max := 0
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return "", err
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(code, prefix)); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("%s%03d", prefix, max+1), rows.Err()
}

// Create 新建项目（code 须已由 NextCode 赋值），返回 id。
func (r *PmProjectRepo) Create(ctx context.Context, q DBTx, p *domain.PmProject) (int64, error) {
	now := nowText()
	var id int64
	err := q.QueryRowContext(ctx,
		`INSERT INTO pm_projects (code, name, dept, ptype, owner_admin_id, priority, approve_date,
			plan_start, plan_end, actual_end, status, stage, progress, budget_cents, risk_level,
			risks, next_action, remark, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		p.Code, p.Name, p.Dept, p.Ptype, p.OwnerAdminID, p.Priority, p.ApproveDate,
		p.PlanStart, p.PlanEnd, p.ActualEnd, p.Status, p.Stage, p.Progress, p.BudgetCents, p.RiskLevel,
		p.Risks, p.NextAction, p.Remark, now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Update 全字段更新（code 不改；updated_at 刷新）。
func (r *PmProjectRepo) Update(ctx context.Context, q DBTx, p *domain.PmProject) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pm_projects SET name=?, dept=?, ptype=?, owner_admin_id=?, priority=?, approve_date=?,
			plan_start=?, plan_end=?, actual_end=?, status=?, stage=?, progress=?, budget_cents=?,
			risk_level=?, risks=?, next_action=?, remark=?, updated_at=?
		 WHERE id=?`,
		p.Name, p.Dept, p.Ptype, p.OwnerAdminID, p.Priority, p.ApproveDate,
		p.PlanStart, p.PlanEnd, p.ActualEnd, p.Status, p.Stage, p.Progress, p.BudgetCents,
		p.RiskLevel, p.Risks, p.NextAction, p.Remark, nowText(), p.ID)
	return err
}

// Touch 刷新项目 updated_at（里程碑 / 费用变动时调用：项目「更新日期」= 最近一次活动）。
func (r *PmProjectRepo) Touch(ctx context.Context, q DBTx, id int64) error {
	_, err := q.ExecContext(ctx, `UPDATE pm_projects SET updated_at=? WHERE id=?`, nowText(), id)
	return err
}

// CountByOwner 某账号负责的项目数（删除账号前的引用校验）。
func (r *PmProjectRepo) CountByOwner(ctx context.Context, adminID int64) (int64, error) {
	var n int64
	err := r.db.QueryRowContext(ctx,
		`SELECT count(*) FROM pm_projects WHERE owner_admin_id = ?`, adminID).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------------------
// 里程碑
// ---------------------------------------------------------------------------

// PmMilestoneRepo 里程碑数据访问。
type PmMilestoneRepo struct{ db *sql.DB }

const pmMilestoneCols = `id, project_id, name, plan_start, plan_end, actual_end, responsible, status,
	progress, deliverable, delay_reason, remark, sort, voided_at, created_at, updated_at`

func scanPmMilestone(row pmScanner) (*domain.PmMilestone, error) {
	m := &domain.PmMilestone{}
	var actualEnd, responsible, deliverable, delayReason, remark sql.NullString
	var voidedAt, createdAt, updatedAt sql.NullString
	if err := row.Scan(&m.ID, &m.ProjectID, &m.Name, &m.PlanStart, &m.PlanEnd, &actualEnd, &responsible,
		&m.Status, &m.Progress, &deliverable, &delayReason, &remark, &m.Sort, &voidedAt, &createdAt, &updatedAt); err != nil {
		return nil, mapErr(err)
	}
	m.ActualEnd = nullToPtr(actualEnd)
	m.Responsible = nullToPtr(responsible)
	m.Deliverable = nullToPtr(deliverable)
	m.DelayReason = nullToPtr(delayReason)
	m.Remark = nullToPtr(remark)
	var err error
	if m.CreatedAt, err = timeFromText(createdAt.String); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = timeFromText(updatedAt.String); err != nil {
		return nil, err
	}
	if voidedAt.Valid && voidedAt.String != "" {
		t, err := timeFromText(voidedAt.String)
		if err != nil {
			return nil, err
		}
		m.VoidedAt = &t
	}
	return m, nil
}

// List 项目的有效里程碑（按 sort, id）。
func (r *PmMilestoneRepo) List(ctx context.Context, projectID int64) ([]domain.PmMilestone, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+pmMilestoneCols+` FROM pm_milestones WHERE project_id = ? AND voided_at IS NULL ORDER BY sort, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmMilestone{}
	for rows.Next() {
		m, err := scanPmMilestone(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

// Get 按 id 取里程碑。
func (r *PmMilestoneRepo) Get(ctx context.Context, id int64) (*domain.PmMilestone, error) {
	m, err := scanPmMilestone(r.db.QueryRowContext(ctx,
		`SELECT `+pmMilestoneCols+` FROM pm_milestones WHERE id = ?`, id))
	if err != nil {
		return nil, mapErr(err)
	}
	return m, nil
}

// ListAll 全部有效里程碑（跨项目；看板预警用）。
func (r *PmMilestoneRepo) ListAll(ctx context.Context) ([]domain.PmMilestone, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+pmMilestoneCols+` FROM pm_milestones WHERE voided_at IS NULL ORDER BY project_id, sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmMilestone{}
	for rows.Next() {
		m, err := scanPmMilestone(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

// ListAllWithVoided 全部里程碑（含已作废；同步匹配要看到作废记录，避免复活）。
func (r *PmMilestoneRepo) ListAllWithVoided(ctx context.Context) ([]domain.PmMilestone, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+pmMilestoneCols+` FROM pm_milestones ORDER BY project_id, sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmMilestone{}
	for rows.Next() {
		m, err := scanPmMilestone(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

// Create 新建里程碑，返回 id。
func (r *PmMilestoneRepo) Create(ctx context.Context, q DBTx, m *domain.PmMilestone) (int64, error) {
	now := nowText()
	var id int64
	err := q.QueryRowContext(ctx,
		`INSERT INTO pm_milestones (project_id, name, plan_start, plan_end, actual_end, responsible,
			status, progress, deliverable, delay_reason, remark, sort, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		m.ProjectID, m.Name, m.PlanStart, m.PlanEnd, m.ActualEnd, m.Responsible,
		m.Status, m.Progress, m.Deliverable, m.DelayReason, m.Remark, m.Sort, now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Update 全字段更新（updated_at 刷新）。
func (r *PmMilestoneRepo) Update(ctx context.Context, q DBTx, m *domain.PmMilestone) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pm_milestones SET name=?, plan_start=?, plan_end=?, actual_end=?, responsible=?,
			status=?, progress=?, deliverable=?, delay_reason=?, remark=?, sort=?, updated_at=?
		 WHERE id=?`,
		m.Name, m.PlanStart, m.PlanEnd, m.ActualEnd, m.Responsible,
		m.Status, m.Progress, m.Deliverable, m.DelayReason, m.Remark, m.Sort, nowText(), m.ID)
	return err
}

// Void 作废里程碑（不物理删）。
func (r *PmMilestoneRepo) Void(ctx context.Context, q DBTx, id int64) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pm_milestones SET voided_at=?, updated_at=? WHERE id=? AND voided_at IS NULL`, nowText(), nowText(), id)
	return err
}

// ---------------------------------------------------------------------------
// 费用
// ---------------------------------------------------------------------------

// PmExpenseRepo 费用数据访问。
type PmExpenseRepo struct{ db *sql.DB }

// pmExpenseCols 费用列（别名 e）。全局列表在 project_id 之后另查项目编号与名称（见 pmExpenseListSelect）。
const pmExpenseCols = `e.id, e.project_id, e.spent_date, e.category, e.description, e.vendor, e.voucher_no,
	e.amount_cents, e.pay_method, e.invoice_status, e.handler, e.remark, e.voided_at, e.created_by,
	e.created_at, e.updated_at`

const pmExpenseListSelect = `SELECT e.id, e.project_id, COALESCE(p.code, ''), COALESCE(p.name, ''),
	e.spent_date, e.category, e.description, e.vendor, e.voucher_no, e.amount_cents, e.pay_method,
	e.invoice_status, e.handler, e.remark, e.voided_at, e.created_by, e.created_at, e.updated_at
	FROM pm_expenses e LEFT JOIN pm_projects p ON p.id = e.project_id `

// scanPmExpense 行扫描；withProject=true 对应全局列表（project_id 后紧跟项目编号与名称）。
func scanPmExpense(row pmScanner, withProject bool) (*domain.PmExpense, error) {
	e := &domain.PmExpense{}
	var description, vendor, voucherNo, handler, remark sql.NullString
	var voidedAt, createdAt, updatedAt sql.NullString
	dest := []any{&e.ID, &e.ProjectID}
	if withProject {
		dest = append(dest, &e.ProjectCode, &e.ProjectName)
	}
	dest = append(dest, &e.SpentDate, &e.Category, &description, &vendor, &voucherNo,
		&e.AmountCents, &e.PayMethod, &e.InvoiceStatus, &handler, &remark, &voidedAt, &e.CreatedBy,
		&createdAt, &updatedAt)
	if err := row.Scan(dest...); err != nil {
		return nil, mapErr(err)
	}
	e.Description = nullToPtr(description)
	e.Vendor = nullToPtr(vendor)
	e.VoucherNo = nullToPtr(voucherNo)
	e.Handler = nullToPtr(handler)
	e.Remark = nullToPtr(remark)
	var err error
	if e.CreatedAt, err = timeFromText(createdAt.String); err != nil {
		return nil, err
	}
	if e.UpdatedAt, err = timeFromText(updatedAt.String); err != nil {
		return nil, err
	}
	if voidedAt.Valid && voidedAt.String != "" {
		t, err := timeFromText(voidedAt.String)
		if err != nil {
			return nil, err
		}
		e.VoidedAt = &t
	}
	return e, nil
}

// ListByProject 项目的有效费用（按支出日期倒序）。
func (r *PmExpenseRepo) ListByProject(ctx context.Context, projectID int64) ([]domain.PmExpense, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+pmExpenseCols+` FROM pm_expenses e
		 WHERE e.project_id = ? AND e.voided_at IS NULL ORDER BY e.spent_date DESC, e.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmExpense{}
	for rows.Next() {
		e, err := scanPmExpense(rows, false)
		if err != nil {
			return nil, err
		}
		items = append(items, *e)
	}
	return items, rows.Err()
}

// PmExpenseFilter 全公司费用台账筛选。
type PmExpenseFilter struct {
	ProjectID               int64 // 0=不限
	Category, InvoiceStatus string
	PayMethod               string
	From, To                string // 支出日期区间 YYYY-MM-DD
	Keyword                 string // 模糊匹配 说明 / 供应商 / 凭证号 / 项目编号 / 项目名
	Page, Size              int    // Size<=0 不分页
}

// List 全公司费用台账（带项目编号与名称）。
func (r *PmExpenseRepo) List(ctx context.Context, f PmExpenseFilter) ([]domain.PmExpense, int64, error) {
	where := "WHERE e.voided_at IS NULL"
	args := []any{}
	if f.ProjectID > 0 {
		where += " AND e.project_id = ?"
		args = append(args, f.ProjectID)
	}
	if f.Category != "" {
		where += " AND e.category = ?"
		args = append(args, f.Category)
	}
	if f.InvoiceStatus != "" {
		where += " AND e.invoice_status = ?"
		args = append(args, f.InvoiceStatus)
	}
	if f.PayMethod != "" {
		where += " AND e.pay_method = ?"
		args = append(args, f.PayMethod)
	}
	if f.From != "" {
		where += " AND e.spent_date >= ?"
		args = append(args, f.From)
	}
	if f.To != "" {
		where += " AND e.spent_date <= ?"
		args = append(args, f.To)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		where += " AND (e.description LIKE ? OR e.vendor LIKE ? OR e.voucher_no LIKE ? OR p.code LIKE ? OR p.name LIKE ?)"
		like := "%" + kw + "%"
		args = append(args, like, like, like, like, like)
	}

	from := ` FROM pm_expenses e LEFT JOIN pm_projects p ON p.id = e.project_id `
	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT count(*)`+from+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := pmExpenseListSelect + where + ` ORDER BY e.spent_date DESC, e.id DESC`
	if f.Size > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.Size, (f.Page-1)*f.Size)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []domain.PmExpense{}
	for rows.Next() {
		e, err := scanPmExpense(rows, true)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *e)
	}
	return items, total, rows.Err()
}

// Get 按 id 取费用。
func (r *PmExpenseRepo) Get(ctx context.Context, id int64) (*domain.PmExpense, error) {
	e, err := scanPmExpense(r.db.QueryRowContext(ctx,
		`SELECT `+pmExpenseCols+` FROM pm_expenses e WHERE e.id = ?`, id), false)
	if err != nil {
		return nil, mapErr(err)
	}
	return e, nil
}

// ListAllWithVoided 全部费用（含已作废；同步匹配要看到作废记录，避免按数量重建）。
func (r *PmExpenseRepo) ListAllWithVoided(ctx context.Context) ([]domain.PmExpense, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+pmExpenseCols+` FROM pm_expenses e ORDER BY e.project_id, e.spent_date, e.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmExpense{}
	for rows.Next() {
		e, err := scanPmExpense(rows, false)
		if err != nil {
			return nil, err
		}
		items = append(items, *e)
	}
	return items, rows.Err()
}

// Create 登记费用，返回 id。
func (r *PmExpenseRepo) Create(ctx context.Context, q DBTx, e *domain.PmExpense) (int64, error) {
	now := nowText()
	var id int64
	err := q.QueryRowContext(ctx,
		`INSERT INTO pm_expenses (project_id, spent_date, category, description, vendor, voucher_no,
			amount_cents, pay_method, invoice_status, handler, remark, created_by, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		e.ProjectID, e.SpentDate, e.Category, e.Description, e.Vendor, e.VoucherNo,
		e.AmountCents, e.PayMethod, e.InvoiceStatus, e.Handler, e.Remark, e.CreatedBy, now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Update 全字段更新（updated_at 刷新）。
func (r *PmExpenseRepo) Update(ctx context.Context, q DBTx, e *domain.PmExpense) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pm_expenses SET spent_date=?, category=?, description=?, vendor=?, voucher_no=?,
			amount_cents=?, pay_method=?, invoice_status=?, handler=?, remark=?, updated_at=?
		 WHERE id=?`,
		e.SpentDate, e.Category, e.Description, e.Vendor, e.VoucherNo,
		e.AmountCents, e.PayMethod, e.InvoiceStatus, e.Handler, e.Remark, nowText(), e.ID)
	return err
}

// Void 作废费用（不物理删；作废后不再计入累计支出）。
func (r *PmExpenseRepo) Void(ctx context.Context, q DBTx, id int64) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pm_expenses SET voided_at=?, updated_at=? WHERE id=? AND voided_at IS NULL`, nowText(), nowText(), id)
	return err
}

// ---------------------------------------------------------------------------
// 变更履历
// ---------------------------------------------------------------------------

// PmEventRepo 项目变更履历数据访问。
type PmEventRepo struct{ db *sql.DB }

// Create 写一条履历（须与业务写入同一事务）。
func (r *PmEventRepo) Create(ctx context.Context, q DBTx, e *domain.PmEvent) error {
	changes, err := jsonToNull(e.Changes)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx,
		`INSERT INTO pm_events (project_id, entity_type, entity_id, action, actor_id, actor, changes, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ProjectID, e.EntityType, e.EntityID, e.Action, e.ActorID, e.Actor, changes, e.Note, nowText())
	return err
}

// List 项目的履历（新→旧）。
func (r *PmEventRepo) List(ctx context.Context, projectID int64, limit int) ([]domain.PmEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, project_id, entity_type, entity_id, action, actor_id, actor, changes, note, created_at
		 FROM pm_events WHERE project_id = ? ORDER BY id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.PmEvent{}
	for rows.Next() {
		ev := domain.PmEvent{}
		var actorID sql.NullInt64
		var changes, createdAt sql.NullString
		if err := rows.Scan(&ev.ID, &ev.ProjectID, &ev.EntityType, &ev.EntityID, &ev.Action,
			&actorID, &ev.Actor, &changes, &ev.Note, &createdAt); err != nil {
			return nil, err
		}
		if actorID.Valid {
			ev.ActorID = actorID.Int64
		}
		if ev.Changes, err = jsonFromNull(changes); err != nil {
			return nil, err
		}
		if ev.CreatedAt, err = timeFromText(createdAt.String); err != nil {
			return nil, err
		}
		items = append(items, ev)
	}
	return items, rows.Err()
}
