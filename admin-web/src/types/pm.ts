// 项目管理模块（0010）前端类型 / 标签 / 格式化。
// 枚举口径与后端 domain/pm.go 一致；金额一律「分」存取、显示时转元。

export type PmRole = "admin" | "owner" | "finance" | "viewer";
export type PmStatus = "not_started" | "ongoing" | "paused" | "accepted" | "cancelled";
export type PmMsStatus = "todo" | "doing" | "done" | "delayed";

export interface PmProject {
  id: number;
  code: string;
  name: string;
  dept: string;
  ptype: string;
  owner_admin_id: number;
  owner_name: string;
  priority: string;
  approve_date: string;
  plan_start: string;
  plan_end: string;
  actual_end: string | null;
  status: PmStatus;
  stage: string | null;
  progress: number;
  budget_cents: number;
  risk_level: string;
  risks: string | null;
  next_action: string | null;
  remark: string | null;
  created_at: string;
  updated_at: string;
  spent_cents: number;
}

export interface PmMilestone {
  id: number;
  project_id: number;
  name: string;
  plan_start: string;
  plan_end: string;
  actual_end: string | null;
  responsible: string | null;
  status: PmMsStatus;
  progress: number;
  deliverable: string | null;
  delay_reason: string | null;
  remark: string | null;
  sort: number;
}

export interface PmExpense {
  id: number;
  project_id: number;
  project_code?: string;
  project_name?: string;
  spent_date: string;
  category: string;
  description: string | null;
  vendor: string | null;
  voucher_no: string | null;
  amount_cents: number;
  pay_method: string;
  invoice_status: string;
  handler: string | null;
  remark: string | null;
}

export interface PmEvent {
  id: number;
  entity_type: "project" | "milestone" | "expense";
  entity_id: number;
  action: "create" | "update" | "void";
  actor: string;
  changes: Record<string, { old: unknown; new: unknown }> | null;
  note: string | null;
  created_at: string;
}

export interface PmDict {
  id: number;
  dict_type: string;
  value: string;
  label: string;
  sort: number;
  active: number;
}

export interface PmKpis {
  total: number;
  ongoing: number;
  accepted: number;
  avg_progress: number;
  budget_cents: number;
  spent_cents: number;
  exec_rate: number | null;
  overspend_count: number;
}

export interface PmStatusRow {
  status: string;
  label: string;
  count: number;
  budget_cents: number;
  spent_cents: number;
}

export interface PmDeptRow {
  dept: string;
  label: string;
  count: number;
  budget_cents: number;
  spent_cents: number;
  exec_rate: number | null;
  overspend_count: number;
}

export interface PmTrendRow {
  month: string;
  spent_cents: number;
}

export interface PmDashboard {
  as_of: string;
  kpis: PmKpis;
  by_status: PmStatusRow[];
  by_dept: PmDeptRow[];
  trend: PmTrendRow[];
  alerts: { red: number; yellow: number };
}

export interface PmAlert {
  level: "red" | "yellow";
  type: string;
  project_id: number;
  project_code: string;
  project_name: string;
  message: string;
  milestone_id?: number;
  milestone_name?: string;
  delay_days?: number;
  uninvoiced_count?: number;
  uninvoiced_cents?: number;
}

export interface PmAlerts {
  as_of: string;
  items: PmAlert[];
  red: number;
  yellow: number;
}

export interface PmSnapshotMeta {
  id: number;
  period: string;
  item_count: number;
  created_by: number;
  created_at: string;
}

export interface PmSnapshot {
  period: string;
  item_count: number;
  created_by: number;
  created_at: string;
  data: { kpis: PmKpis; by_status: PmStatusRow[]; by_dept: PmDeptRow[] };
}

export interface PmDetail {
  project: PmProject;
  milestones: PmMilestone[];
  expenses: PmExpense[];
  events: PmEvent[];
  can: { edit_project: boolean; edit_expense: boolean };
}

// ---------------------------------------------------------------------------
// 标签与色板（口径沿用台账模板：已验收绿 / 进行中黄 / 已暂停红 / 已取消红）
// ---------------------------------------------------------------------------

export const PM_STATUS: Record<PmStatus, { label: string; color: string }> = {
  not_started: { label: "未启动", color: "blue" },
  ongoing: { label: "进行中", color: "gold" },
  paused: { label: "已暂停", color: "red" },
  accepted: { label: "已验收", color: "green" },
  cancelled: { label: "已取消", color: "default" }
};

export const PM_PRIORITY: Record<string, { label: string; color: string }> = {
  high: { label: "高", color: "red" },
  medium: { label: "中", color: "gold" },
  low: { label: "低", color: "blue" }
};

export const PM_RISK: Record<string, { label: string; color: string }> = {
  high: { label: "高", color: "red" },
  medium: { label: "中", color: "gold" },
  low: { label: "低", color: "blue" },
  none: { label: "无", color: "default" }
};

export const PM_MS_STATUS: Record<PmMsStatus, { label: string; color: string }> = {
  todo: { label: "未开始", color: "default" },
  doing: { label: "进行中", color: "gold" },
  done: { label: "已完成", color: "green" },
  delayed: { label: "已延期", color: "red" }
};

export const PM_INVOICE: Record<string, { label: string; color: string }> = {
  not_invoiced: { label: "未开票", color: "gold" },
  invoiced: { label: "已开票", color: "green" },
  not_needed: { label: "无需发票", color: "default" }
};

export const PM_PAY: Record<string, string> = {
  transfer: "转账", reimburse: "报销", cash: "现金", other: "其他"
};

export const PM_ROLE: Record<PmRole, { label: string; color: string }> = {
  admin: { label: "管理员", color: "geekblue" },
  owner: { label: "负责人", color: "cyan" },
  finance: { label: "财务", color: "purple" },
  viewer: { label: "只读", color: "default" }
};

export const PM_ENTITY: Record<string, string> = {
  project: "项目", milestone: "里程碑", expense: "费用"
};

export const PM_ACTION: Record<string, { label: string; color: string }> = {
  create: { label: "新建", color: "green" },
  update: { label: "修改", color: "blue" },
  void: { label: "作废", color: "red" }
};

export const PM_ALERT_TYPE: Record<string, string> = {
  overdue: "项目逾期", overspend: "预算超支", high_risk: "高风险",
  milestone_overdue: "里程碑逾期", budget_near: "预算临界", medium_risk: "中风险",
  milestone_due_soon: "里程碑临期", uninvoiced: "费用未开票", stale: "长期未更新"
};

// 履历字段名 → 中文（金额字段自动转元显示）
export const PM_FIELD: Record<string, string> = {
  name: "名称", dept: "所属部门", ptype: "项目类型", owner: "负责人",
  priority: "优先级", approve_date: "立项日期", plan_start: "计划开始", plan_end: "计划完成",
  actual_end: "实际完成", status: "状态", stage: "当前阶段", progress: "进度",
  budget_cents: "总预算", risk_level: "风险等级", risks: "风险说明", next_action: "下一步动作",
  remark: "备注", plan_days: "计划工期", responsible: "负责人", deliverable: "交付物",
  delay_reason: "延期原因", sort: "排序", spent_date: "支出日期", category: "费用科目",
  description: "说明", vendor: "供应商", voucher_no: "凭证号", amount_cents: "金额",
  pay_method: "支付方式", invoice_status: "发票状态", handler: "经办人"
};

const MONEY_FIELDS = new Set(["budget_cents", "amount_cents", "uninvoiced_cents"]);
const RATIO_FIELD = "progress";

/** 分 → 元字符串（千分位 + 两位小数）。 */
export function fmtMoney(cents: number | null | undefined): string {
  if (cents == null) return "-";
  return (cents / 100).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

/** 执行率（0.xx 小数）→ 百分比字符串；null/undefined → "-"。 */
export function fmtRate(rate: number | null | undefined): string {
  if (rate == null) return "-";
  return `${(rate * 100).toFixed(1)}%`;
}

/** 履历 changes 里单个值的显示（金额转元、枚举带标签、字典字段查映射、其余原样）。 */
export function fmtChangeValue(
  field: string, value: unknown, dictMap?: Record<string, string>
): string {
  if (value == null || value === "") return "（空）";
  if (MONEY_FIELDS.has(field)) return `¥${fmtMoney(Number(value))}`;
  if (field === RATIO_FIELD) return `${value}%`;
  if (field === "status") return PM_STATUS[value as PmStatus]?.label ?? String(value);
  if (field === "priority") return PM_PRIORITY[String(value)]?.label ?? String(value);
  if (field === "risk_level") return PM_RISK[String(value)]?.label ?? String(value);
  if (field === "invoice_status") return PM_INVOICE[String(value)]?.label ?? String(value);
  if (field === "pay_method") return PM_PAY[String(value)] ?? String(value);
  if (dictMap && DICT_FIELDS.has(field)) return dictMap[String(value)] ?? String(value);
  return String(value);
}

/** 走字典翻译的履历字段（dept / ptype / category / pay_method 缺字典映射时原样显示码值）。 */
const DICT_FIELDS = new Set(["dept", "ptype", "category", "pay_method"]);

/** 由字典列表构造 {取值: 显示名}。 */
export function dictLabelMap(dicts: PmDict[] | undefined): Record<string, string> | undefined {
  if (!dicts?.length) return undefined;
  const m: Record<string, string> = {};
  for (const d of dicts) m[d.value] = d.label;
  return m;
}

/** 履历字段名 → 中文。 */
export function fmtFieldName(field: string): string {
  return PM_FIELD[field] ?? field;
}

// ---------------------------------------------------------------------------
// 腾讯文档同步（讨论稿 §14）：预览六类明细与确认结果
// ---------------------------------------------------------------------------

export interface PmSyncStatus {
  enabled: boolean;
  mode: string;
}

/** 一个可同步字段的差异（old/new 为码值或元数据；owner 的 old/new 是显示名）。 */
export interface PmSyncFieldDiff {
  key: string;
  label: string;
  old: unknown;
  new: unknown;
  owner_admin_id?: number;
}

export interface PmSyncUpdateProject {
  code: string;
  project_id: number;
  fields: PmSyncFieldDiff[];
}

export interface PmSyncMsUpdate {
  code: string;
  project_id: number;
  milestone_id: number;
  name: string;
  fields: PmSyncFieldDiff[];
}

export interface PmSyncMsSkipVoided {
  code: string;
  name: string;
  row: number;
  msg: string;
}

/** 新建项目行（解码后的系统值；budget_cents 单位分）。 */
export interface PmSyncCreateProject {
  code?: string;
  name: string;
  dept?: string;
  ptype?: string;
  priority?: string;
  approve_date?: string;
  plan_start?: string;
  plan_end?: string;
  status?: PmStatus;
  stage?: string;
  progress?: number;
  budget_cents?: number;
  risk_level?: string;
  risks?: string;
  next_action?: string;
  remark?: string;
}

/** 新增里程碑 / 费用明细行（宽松形态，按需展示）。 */
export interface PmSyncRow {
  project_code?: string;
  name?: string;
  plan_start?: string;
  plan_end?: string;
  actual_end?: string;
  status?: string;
  progress?: number;
  responsible?: string;
  deliverable?: string;
  spent_date?: string;
  category?: string;
  description?: string;
  vendor?: string;
  voucher_no?: string;
  amount_cents?: number;
  pay_method?: string;
  invoice_status?: string;
  handler?: string;
  remark?: string;
}

export interface PmSyncError {
  sheet: string;
  row: number;
  field?: string;
  message: string;
}

export interface PmSyncPreview {
  batch_id: string;
  mode: string;
  doc: { title: string; url: string; last_modified: string };
  create_projects: PmSyncCreateProject[];
  update_projects: PmSyncUpdateProject[];
  milestones: { add: PmSyncRow[]; update: PmSyncMsUpdate[]; skip_voided: PmSyncMsSkipVoided[] };
  expenses: { add: PmSyncRow[] };
  errors: PmSyncError[];
  skipped: PmSyncError[];
  counts: Record<string, number>;
}

export interface PmSyncConfirmResult {
  ok: boolean;
  applied_fields: number;
  stale_fields: number;
  skipped_projects: number;
  created_projects: number;
  ms_added: number;
  ms_updated: number;
  exp_added: number;
}
