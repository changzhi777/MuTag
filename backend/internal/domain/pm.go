// pm.go 项目管理模块领域模型（0010）：项目、里程碑、费用、变更履历、月度快照、字典。
// 纪律：项目编号永不复用；项目只能取消不能删；里程碑与费用只能作废；金额一律以「分」存整数；
// 日期一律 YYYY-MM-DD 文本（字典序即时间序，双方言通用）。
package domain

import "time"

// PmRole 后台账号在项目模块里的角色。
type PmRole string

const (
	PmRoleAdmin   PmRole = "admin"   // 管理员：全权
	PmRoleOwner   PmRole = "owner"   // 负责人：只改自己负责的项目及其里程碑、费用
	PmRoleFinance PmRole = "finance" // 财务：全部费用的增改作废
	PmRoleViewer  PmRole = "viewer"  // 只读
)

// PmStatus 项目状态。
type PmStatus string

const (
	PmNotStarted PmStatus = "not_started" // 未启动
	PmOngoing    PmStatus = "ongoing"     // 进行中
	PmPaused     PmStatus = "paused"      // 已暂停
	PmAccepted   PmStatus = "accepted"    // 已验收
	PmCancelled  PmStatus = "cancelled"   // 已取消
)

// PmMsStatus 里程碑完成状态。
type PmMsStatus string

const (
	PmMsTodo    PmMsStatus = "todo"    // 未开始
	PmMsDoing   PmMsStatus = "doing"   // 进行中
	PmMsDone    PmMsStatus = "done"    // 已完成
	PmMsDelayed PmMsStatus = "delayed" // 已延期
)

// PmStatuses 项目状态固定顺序（看板分布、下拉选项共用）。
var PmStatuses = []PmStatus{PmNotStarted, PmOngoing, PmPaused, PmAccepted, PmCancelled}

// PmMsStatuses 里程碑状态固定顺序。
var PmMsStatuses = []PmMsStatus{PmMsTodo, PmMsDoing, PmMsDone, PmMsDelayed}

// 发票状态（预警规则依赖「未开票」）。
const (
	PmInvoiceNotInvoiced = "not_invoiced"
	PmInvoiceInvoiced    = "invoiced"
	PmInvoiceNotNeeded   = "not_needed"
)

// 逻辑相关的固定枚举（优先级 / 风险 / 发票状态）——选项集不进字典，预警规则依赖它们。
var (
	PmPriorities      = []string{"high", "medium", "low"}
	PmRiskLevels      = []string{"high", "medium", "low", "none"}
	PmInvoiceStatuses = []string{PmInvoiceNotInvoiced, PmInvoiceInvoiced, PmInvoiceNotNeeded}
)

// 字典类型（选项后台可配置）。
const (
	PmDictDept            = "dept"             // 所属部门
	PmDictPtype           = "ptype"            // 项目类型
	PmDictExpenseCategory = "expense_category" // 费用科目
	PmDictPayMethod       = "pay_method"       // 支付方式
)

// 履历实体与动作。
const (
	PmEntityProject   = "project"
	PmEntityMilestone = "milestone"
	PmEntityExpense   = "expense"

	PmActionCreate = "create"
	PmActionUpdate = "update"
	PmActionVoid   = "void"
)

// 中文标签（与台账模板一致；导出 Excel 与预警文案共用）。
var (
	PmStatusText   = map[PmStatus]string{PmNotStarted: "未启动", PmOngoing: "进行中", PmPaused: "已暂停", PmAccepted: "已验收", PmCancelled: "已取消"}
	PmMsStatusText = map[PmMsStatus]string{PmMsTodo: "未开始", PmMsDoing: "进行中", PmMsDone: "已完成", PmMsDelayed: "已延期"}
	PmPriorityText = map[string]string{"high": "高", "medium": "中", "low": "低"}
	PmRiskText     = map[string]string{"high": "高", "medium": "中", "low": "低", "none": "无"}
	PmInvoiceText  = map[string]string{"not_invoiced": "未开票", "invoiced": "已开票", "not_needed": "无需发票"}
)

// PmProject 项目。
type PmProject struct {
	ID           int64     `json:"id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Dept         string    `json:"dept"`
	Ptype        string    `json:"ptype"`
	OwnerAdminID int64     `json:"owner_admin_id"`
	OwnerName    string    `json:"owner_name"` // 负责人显示名（查询时带出）
	Priority     string    `json:"priority"`
	ApproveDate  string    `json:"approve_date"`
	PlanStart    string    `json:"plan_start"`
	PlanEnd      string    `json:"plan_end"`
	ActualEnd    *string   `json:"actual_end"`
	Status       PmStatus  `json:"status"`
	Stage        *string   `json:"stage"`
	Progress     int       `json:"progress"`
	BudgetCents  int64     `json:"budget_cents"`
	RiskLevel    string    `json:"risk_level"`
	Risks        *string   `json:"risks"`
	NextAction   *string   `json:"next_action"`
	Remark       *string   `json:"remark"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	SpentCents   int64     `json:"spent_cents"` // 派生：未作废费用合计（查询时聚合）
}

// PmMilestone 里程碑 / 阶段。
type PmMilestone struct {
	ID          int64      `json:"id"`
	ProjectID   int64      `json:"project_id"`
	Name        string     `json:"name"`
	PlanStart   string     `json:"plan_start"`
	PlanEnd     string     `json:"plan_end"`
	ActualEnd   *string    `json:"actual_end"`
	Responsible *string    `json:"responsible"`
	Status      PmMsStatus `json:"status"`
	Progress    int        `json:"progress"`
	Deliverable *string    `json:"deliverable"`
	DelayReason *string    `json:"delay_reason"`
	Remark      *string    `json:"remark"`
	Sort        int        `json:"sort"`
	VoidedAt    *time.Time `json:"voided_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// PmExpense 费用。
type PmExpense struct {
	ID            int64      `json:"id"`
	ProjectID     int64      `json:"project_id"`
	ProjectCode   string     `json:"project_code,omitempty"` // 全局费用列表带出
	ProjectName   string     `json:"project_name,omitempty"`
	SpentDate     string     `json:"spent_date"`
	Category      string     `json:"category"`
	Description   *string    `json:"description"`
	Vendor        *string    `json:"vendor"`
	VoucherNo     *string    `json:"voucher_no"`
	AmountCents   int64      `json:"amount_cents"`
	PayMethod     string     `json:"pay_method"`
	InvoiceStatus string     `json:"invoice_status"`
	Handler       *string    `json:"handler"`
	Remark        *string    `json:"remark"`
	VoidedAt      *time.Time `json:"voided_at,omitempty"`
	CreatedBy     int64      `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// PmEvent 字段级变更履历：changes = {字段: {old, new}}。
type PmEvent struct {
	ID         int64          `json:"id"`
	ProjectID  int64          `json:"project_id"`
	EntityType string         `json:"entity_type"`
	EntityID   int64          `json:"entity_id"`
	Action     string         `json:"action"`
	ActorID    int64          `json:"actor_id"`
	Actor      string         `json:"actor"`
	Changes    map[string]any `json:"changes"`
	Note       *string        `json:"note"`
	CreatedAt  time.Time      `json:"created_at"`
}

// PmDict 字典项（字典项只能停用不能删）。
type PmDict struct {
	ID       int64  `json:"id"`
	DictType string `json:"dict_type"`
	Value    string `json:"value"`
	Label    string `json:"label"`
	Sort     int    `json:"sort"`
	Active   int    `json:"active"`
}

// PmSnapshot 月度快照：月末时点各项目的状态 / 进度 / 预算 / 截至当月支出。
type PmSnapshot struct {
	ID        int64          `json:"id"`
	Period    string         `json:"period"` // YYYY-MM
	Data      map[string]any `json:"-"`
	ItemCount int            `json:"item_count"`
	CreatedBy int64          `json:"created_by"`
	CreatedAt time.Time      `json:"created_at"`
}

// PmDictTypes 全部字典类型（固定顺序）。
var PmDictTypes = []string{PmDictDept, PmDictPtype, PmDictExpenseCategory, PmDictPayMethod}
