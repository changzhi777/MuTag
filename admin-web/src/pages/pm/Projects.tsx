// 项目台账（/pm/projects）：两层筛选 + 派生列红黄绿 + 新建（管理员）+ 编辑抽屉 +
// 字典设置（管理员）。权限前端只做隐藏，后端逐接口校验。
import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import {
  App, Badge, Button, Card, DatePicker, Dropdown, Drawer, Form, Input, InputNumber, Modal, Select,
  Space, Table, Tabs, Tag, Typography
} from "antd";
import { DownloadOutlined, LinkOutlined, PlusOutlined, SettingOutlined, UploadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, post, put } from "../../api/client";
import { useMe } from "../../api/me";
import { downloadPmExport } from "./io";
import { PmBatchHistory, PmImportModal } from "./ImportPanel";
import { PmSyncModal } from "./SyncModal";
import dayjs from "dayjs";
import {
  fmtMoney, fmtRate, PM_PRIORITY, PM_RISK, PM_STATUS,
  type PmDict, type PmProject, type PmStatus, type PmSyncStatus
} from "../../types/pm";

const PAGE_SIZE = 20;

interface ListResp {
  total: number;
  items: PmProject[];
}

// 项目表单值（日期为 dayjs，金额为「元」）
interface ProjectFormValues {
  name: string;
  dept: string;
  ptype: string;
  owner_admin_id?: number;
  priority: string;
  approve_date: dayjs.Dayjs;
  plan_start: dayjs.Dayjs;
  plan_end: dayjs.Dayjs;
  actual_end?: dayjs.Dayjs | null;
  status: PmStatus;
  stage?: string;
  progress: number;
  budget_yuan?: number | null;
  risk_level: string;
  risks?: string;
  next_action?: string;
  remark?: string;
  budget_note?: string;
}

const day = (d: dayjs.Dayjs | undefined | null) => (d ? d.format("YYYY-MM-DD") : "");

export default function PmProjectsPage() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const me = useMe();
  const isAdmin = me.pm_role === "admin";

  const [items, setItems] = useState<PmProject[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(false);
  const [common, setCommon] = useState<{ keyword?: string; status?: string; dept?: string }>({});
  const [more, setMore] = useState<{
    ptype?: string; risk?: string; show_cancelled?: boolean; owner_admin_id?: number;
  }>({});
  const [dicts, setDicts] = useState<Record<string, PmDict[]>>({});
  const [dictOpen, setDictOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [syncStatus, setSyncStatus] = useState<PmSyncStatus | null>(null);
  const [batchKey, setBatchKey] = useState(0);
  const [exporting, setExporting] = useState(false);
  const [editing, setEditing] = useState<PmProject | null>(null);
  const [admins, setAdmins] = useState<{ id: number; display_name: string; username: string }[]>([]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const q = new URLSearchParams();
      if (common.keyword) q.set("keyword", common.keyword);
      if (common.status) q.set("status", common.status);
      if (common.dept) q.set("dept", common.dept);
      if (more.ptype) q.set("ptype", more.ptype);
      if (more.risk) q.set("risk", more.risk);
      if (more.show_cancelled) q.set("show_cancelled", "1");
      if (more.owner_admin_id) q.set("owner", String(more.owner_admin_id));
      q.set("page", String(page));
      q.set("size", String(PAGE_SIZE));
      const r = await api<ListResp>(`/pm/projects?${q.toString()}`);
      setItems(r.items);
      setTotal(r.total);
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [common, more, page]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    api<Record<string, PmDict[]>>("/pm/dicts").then(setDicts).catch(() => undefined);
    if (isAdmin) {
      api<{ items: typeof admins }>("/admins").then((r) => setAdmins(r.items)).catch(() => undefined);
      api<PmSyncStatus>("/pm/sync/status").then(setSyncStatus).catch(() => undefined);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 行级编辑入口按角色隐藏：管理员可直接编辑；负责人从详情页进（详情接口返回精确 can 标记，
  // 后端逐接口校验——前端只做展示层）。
  const rowEditable = isAdmin;

  const columns: ColumnsType<PmProject> = [
    {
      title: "编号", dataIndex: "code", width: 110, fixed: "left",
      render: (v: string, r) => <a onClick={() => nav(`/pm/projects/${r.id}`)}>{v}</a>
    },
    {
      title: "项目名称", dataIndex: "name", width: 160, ellipsis: true,
      render: (v: string, r) => <a onClick={() => nav(`/pm/projects/${r.id}`)}>{v}</a>
    },
    { title: "部门", dataIndex: "dept", width: 90, render: (v: string) => dictText("dept", v) },
    { title: "类型", dataIndex: "ptype", width: 90, render: (v: string) => dictText("ptype", v) },
    { title: "负责人", dataIndex: "owner_name", width: 90, ellipsis: true },
    {
      title: "状态", dataIndex: "status", width: 86,
      render: (v: PmStatus) => <Tag color={PM_STATUS[v]?.color}>{PM_STATUS[v]?.label ?? v}</Tag>
    },
    { title: "阶段", dataIndex: "stage", width: 90, ellipsis: true, render: (v: string | null) => v || "-" },
    {
      title: "进度", dataIndex: "progress", width: 120,
      render: (v: number) => (
        <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
          <div style={{ flex: 1, height: 6, background: "#f0f0f0", borderRadius: 3, overflow: "hidden" }}>
            <div style={{ width: `${v}%`, height: "100%", background: "#0D9488" }} />
          </div>
          <span style={{ fontSize: 12 }}>{v}%</span>
        </div>
      )
    },
    { title: "计划完成", dataIndex: "plan_end", width: 100 },
    {
      title: "逾期", key: "overdue", width: 70,
      render: (_, r) => {
        const active = r.status !== "accepted" && r.status !== "cancelled";
        if (!active || r.plan_end >= todayStr()) return <span style={{ color: "#bbb" }}>-</span>;
        const days = diffDays(r.plan_end, todayStr());
        return <Badge count={`逾期${days}天`} color="#ff4d4f" />;
      }
    },
    {
      title: "总预算", dataIndex: "budget_cents", width: 110, align: "right",
      render: (v: number) => fmtMoney(v)
    },
    {
      title: "累计支出", dataIndex: "spent_cents", width: 110, align: "right",
      render: (v: number) => fmtMoney(v)
    },
    {
      title: "执行率", key: "rate", width: 90, align: "right",
      render: (_, r) => {
        if (!r.budget_cents) return "-";
        const rate = r.spent_cents / r.budget_cents;
        const color = rate > 1 ? "#ff4d4f" : rate >= 0.9 ? "#faad14" : undefined;
        return <span style={{ color }}>{fmtRate(rate)}</span>;
      }
    },
    {
      title: "风险", dataIndex: "risk_level", width: 70,
      render: (v: string) => <Tag color={PM_RISK[v]?.color}>{PM_RISK[v]?.label ?? v}</Tag>
    },
    {
      title: "操作", key: "op", width: 110, fixed: "right",
      render: (_, r) => (
        <Space size={4}>
          <a onClick={() => nav(`/pm/projects/${r.id}`)}>详情</a>
          {rowEditable && <a onClick={() => setEditing(r)}>编辑</a>}
        </Space>
      )
    }
  ];

  function dictText(type: string, value: string): string {
    return dicts[type]?.find((d) => d.value === value)?.label ?? value;
  }

  return (
    <div>
      {/* 两层筛选：常用一行收纳，更多折叠 */}
      <Card size="small" style={{ marginBottom: 16 }}>
        <Space wrap size={[8, 8]}>
          <Input.Search
            allowClear
            placeholder="编号 / 名称"
            style={{ width: 220 }}
            onSearch={(v) => {
              setPage(1);
              setCommon((c) => ({ ...c, keyword: v || undefined }));
            }}
          />
          <Select
            allowClear
            placeholder="状态"
            style={{ width: 110 }}
            value={common.status}
            onChange={(v) => {
              setPage(1);
              setCommon((c) => ({ ...c, status: v }));
            }}
            options={Object.entries(PM_STATUS).map(([value, o]) => ({ value, label: o.label }))}
          />
          <Select
            allowClear
            placeholder="部门"
            style={{ width: 110 }}
            value={common.dept}
            onChange={(v) => {
              setPage(1);
              setCommon((c) => ({ ...c, dept: v }));
            }}
            options={(dicts.dept ?? []).filter((d) => d.active !== 0).map((d) => ({ value: d.value, label: d.label }))}
          />
          <Select
            allowClear
            placeholder="类型"
            style={{ width: 110 }}
            value={more.ptype}
            onChange={(v) => {
              setPage(1);
              setMore((m) => ({ ...m, ptype: v }));
            }}
            options={(dicts.ptype ?? []).filter((d) => d.active !== 0).map((d) => ({ value: d.value, label: d.label }))}
          />
          <Select
            allowClear
            placeholder="风险"
            style={{ width: 90 }}
            value={more.risk}
            onChange={(v) => {
              setPage(1);
              setMore((m) => ({ ...m, risk: v }));
            }}
            options={Object.entries(PM_RISK).map(([value, o]) => ({ value, label: o.label }))}
          />
          <Select
            allowClear
            placeholder="负责人"
            style={{ width: 130 }}
            onChange={(v) => {
              setPage(1);
              setMore((m) => ({ ...m, owner_admin_id: v ?? undefined }));
            }}
            options={admins.map((a) => ({ value: a.id, label: a.display_name || a.username }))}
            disabled={!isAdmin}
          />
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            负责人筛选仅管理员可用（含已取消另在「更多」）
          </Typography.Text>
        </Space>
        <div style={{ marginTop: 8 }}>
          <Space>
            <Button
              size="small"
              type={more.show_cancelled ? "primary" : "default"}
              onClick={() => {
                setPage(1);
                setMore((m) => ({ ...m, show_cancelled: !m.show_cancelled }));
              }}
            >
              含已取消项目
            </Button>
            {isAdmin && (
              <Button size="small" icon={<SettingOutlined />} onClick={() => setDictOpen(true)}>
                字典设置
              </Button>
            )}
          </Space>
        </div>
      </Card>

      <Space style={{ marginBottom: 12 }} wrap>
        {isAdmin && (
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
            新建项目
          </Button>
        )}
        <Dropdown
          menu={{
            items: [
              { key: "plain", label: "排版版（三表 · 可编辑）" },
              { key: "template", label: "母版保真（含看板与图表）" }
            ],
            onClick: async ({ key }) => {
              setExporting(true);
              try {
                await downloadPmExport(key as "plain" | "template");
                message.success("已下载");
              } catch (err) {
                message.error((err as Error).message);
              } finally {
                setExporting(false);
              }
            }
          }}
        >
          <Button icon={<DownloadOutlined />} loading={exporting}>
            导出
          </Button>
        </Dropdown>
        {isAdmin && (
          <Dropdown
            menu={{
              items: [
                { key: "xlsx", icon: <UploadOutlined />, label: "上传 xlsx 文件" },
                {
                  key: "tdoc", icon: <LinkOutlined />,
                  label: syncStatus?.enabled ? "从腾讯文档同步" : "从腾讯文档同步（未配置凭证）",
                  disabled: !syncStatus?.enabled
                }
              ],
              onClick: ({ key }) => {
                if (key === "xlsx") setImportOpen(true);
                else setSyncOpen(true);
              }
            }}
          >
            <Button icon={<UploadOutlined />}>导入</Button>
          </Dropdown>
        )}
      </Space>

      <Table
        rowKey="id"
        columns={columns}
        dataSource={items}
        loading={loading}
        size="middle"
        scroll={{ x: 1500 }}
        pagination={{
          current: page,
          pageSize: PAGE_SIZE,
          total,
          showTotal: (t) => `共 ${t} 条`,
          onChange: setPage
        }}
      />

      {/* 新建 / 编辑抽屉 */}
      <Drawer
        title={creating ? "新建项目" : `编辑项目 · ${editing?.code ?? ""}`}
        width={560}
        open={creating || editing !== null}
        onClose={() => {
          setCreating(false);
          setEditing(null);
        }}
        destroyOnHidden
        footer={null}
      >
        {(creating || editing) && (
          <ProjectForm
            dicts={dicts}
            admins={admins}
            initial={editing}
            onSubmit={async (payload) => {
              if (creating) {
                const r = await post<{ id: number; code: string }>("/pm/projects", payload);
                message.success(`已创建 ${r.code}`);
                setCreating(false);
                void load();
              } else if (editing) {
                const r = await put<{ changed: number }>(`/pm/projects/${editing.id}`, payload);
                message.success(r.changed > 0 ? `已保存（${r.changed} 项变更入履历）` : "无变化");
                setEditing(null);
                void load();
              }
            }}
          />
        )}
      </Drawer>

      {/* 导入批次历史（管理员）：确认后的批次可回滚 */}
      {isAdmin && (
        <Card size="small" style={{ marginTop: 16 }}>
          <PmBatchHistory reloadKey={batchKey} />
        </Card>
      )}

      {/* 导入弹窗 */}
      <PmImportModal
        open={importOpen}
        onClose={() => {
          setImportOpen(false);
          setBatchKey((k) => k + 1);
          void load();
        }}
      />

      {/* 腾讯文档同步弹窗 */}
      <PmSyncModal
        open={syncOpen}
        dicts={Object.values(dicts).flat()}
        onClose={() => {
          setSyncOpen(false);
          setBatchKey((k) => k + 1);
          void load();
        }}
      />

      {/* 字典设置（管理员）：整类保存，缺省即停用 */}
      <Modal
        title="字典设置（部门 / 项目类型 / 费用科目 / 支付方式）"
        open={dictOpen}
        onCancel={() => setDictOpen(false)}
        footer={null}
        width={680}
        destroyOnHidden
      >
        <DictSettings
          dicts={dicts}
          onSaved={() => {
            api<Record<string, PmDict[]>>("/pm/dicts").then(setDicts).catch(() => undefined);
          }}
        />
      </Modal>
    </div>
  );
}

function todayStr(): string {
  return dayjs().format("YYYY-MM-DD");
}

function diffDays(from: string, to: string): number {
  return Math.round((dayjs(to).startOf("day").diff(dayjs(from).startOf("day"), "day")));
}

// ---------------------------------------------------------------------------
// 项目表单
// ---------------------------------------------------------------------------

function ProjectForm(props: {
  dicts: Record<string, PmDict[]>;
  admins: { id: number; display_name: string; username: string }[];
  initial?: PmProject | null;
  onSubmit: (payload: Record<string, unknown>) => Promise<void>;
}) {
  const { message } = App.useApp();
  const me = useMe();
  const isAdmin = me.pm_role === "admin";
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const isEdit = props.initial != null;

  // 金额改动追踪：编辑时预算有变 → 必须填调整依据
  const budgetChanged = Form.useWatch("budget_yuan", form);
  const initialBudgetYuan = isEdit ? props.initial!.budget_cents / 100 : undefined;

  const onFinish = async (v: ProjectFormValues) => {
    if (isEdit && isAdmin && v.budget_yuan != null && v.budget_yuan * 100 !== props.initial!.budget_cents) {
      if (!v.budget_note?.trim()) {
        message.error("调整了总预算，必须填写调整依据（可含审批编号）");
        return;
      }
    }
    setLoading(true);
    try {
      const payload: Record<string, unknown> = {
        name: v.name,
        dept: v.dept,
        ptype: v.ptype,
        priority: v.priority,
        approve_date: day(v.approve_date),
        plan_start: day(v.plan_start),
        plan_end: day(v.plan_end),
        status: v.status,
        progress: v.progress ?? 0,
        risk_level: v.risk_level,
        stage: v.stage,
        risks: v.risks,
        next_action: v.next_action,
        remark: v.remark
      };
      if (isEdit) {
        payload.actual_end = day(v.actual_end); // 后端随状态自动维护
        if (isAdmin) {
          payload.owner_admin_id = v.owner_admin_id;
          payload.budget_cents = v.budget_yuan != null ? Math.round(v.budget_yuan * 100) : 0;
          payload.budget_note = v.budget_note;
        }
        // 非管理员不送 owner/budget（后端按缺省=不变更处理）
      } else {
        payload.owner_admin_id = v.owner_admin_id;
        payload.budget_cents = v.budget_yuan != null ? Math.round(v.budget_yuan * 100) : 0;
      }
      await props.onSubmit(payload);
      form.resetFields();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const status = Form.useWatch("status", form);
  const options = (type: string) =>
    (props.dicts[type] ?? []).filter((d) => d.active !== 0).map((d) => ({ value: d.value, label: d.label }));

  return (
    <Form
      form={form}
      layout="vertical"
      onFinish={onFinish}
      initialValues={
        isEdit
          ? {
              name: props.initial!.name, dept: props.initial!.dept, ptype: props.initial!.ptype,
              owner_admin_id: props.initial!.owner_admin_id, priority: props.initial!.priority,
              approve_date: dayjs(props.initial!.approve_date), plan_start: dayjs(props.initial!.plan_start),
              plan_end: dayjs(props.initial!.plan_end),
              actual_end: props.initial!.actual_end ? dayjs(props.initial!.actual_end) : null,
              status: props.initial!.status, stage: props.initial!.stage ?? undefined,
              progress: props.initial!.progress, budget_yuan: initialBudgetYuan,
              risk_level: props.initial!.risk_level, risks: props.initial!.risks ?? undefined,
              next_action: props.initial!.next_action ?? undefined, remark: props.initial!.remark ?? undefined
            }
          : {
              status: "not_started" as PmStatus, priority: "medium", progress: 0, risk_level: "none",
              approve_date: dayjs(), plan_start: dayjs()
            }
      }
    >
      <Form.Item name="name" label="项目名称" rules={[{ required: true, message: "请输入项目名称" }]}>
        <Input placeholder="如 官网改版" />
      </Form.Item>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="dept" label="所属部门" rules={[{ required: true }]} style={{ minWidth: 150 }}>
          <Select options={options("dept")} placeholder="选择部门" />
        </Form.Item>
        <Form.Item name="ptype" label="项目类型" rules={[{ required: true }]} style={{ minWidth: 150 }}>
          <Select options={options("ptype")} placeholder="选择类型" />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item
          name="owner_admin_id"
          label="项目负责人"
          rules={isAdmin || !isEdit ? [{ required: true, message: "请选择负责人" }] : []}
          style={{ minWidth: 150 }}
        >
          <Select
            showSearch
            optionFilterProp="label"
            disabled={isEdit && !isAdmin}
            options={props.admins.map((a) => ({ value: a.id, label: a.display_name || a.username }))}
            placeholder="选择负责人"
          />
        </Form.Item>
        <Form.Item name="priority" label="优先级" style={{ minWidth: 130 }}>
          <Select options={Object.entries(PM_PRIORITY).map(([value, o]) => ({ value, label: o.label }))} />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="approve_date" label="立项日期" rules={[{ required: true }]}>
          <DatePicker />
        </Form.Item>
        <Form.Item name="plan_start" label="计划开始" rules={[{ required: true }]}>
          <DatePicker />
        </Form.Item>
        <Form.Item name="plan_end" label="计划完成" rules={[{ required: true }]}>
          <DatePicker />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="status" label="状态" style={{ minWidth: 130 }}>
          <Select options={Object.entries(PM_STATUS).map(([value, o]) => ({ value, label: o.label }))} />
        </Form.Item>
        <Form.Item name="progress" label="进度 %">
          <InputNumber min={0} max={100} style={{ width: 100 }} />
        </Form.Item>
        <Form.Item name="stage" label="当前阶段">
          <Input placeholder="如 设计 / 开发" style={{ width: 160 }} />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item
          name="budget_yuan"
          label="总预算（元）"
          extra={isEdit && !isAdmin ? "仅项目管理员可调整总预算" : undefined}
        >
          <InputNumber
            min={0}
            precision={2}
            style={{ width: 160 }}
            disabled={isEdit && !isAdmin}
            formatter={(v) => `${v}`.replace(/\B(?=(\d{3})+(?!\d))/g, ",")}
            parser={(v: string | undefined): number => Number((v ?? "").replace(/[¥,]/g, ""))}
          />
        </Form.Item>
        <Form.Item name="actual_end" label="实际完成日" extra={status !== "accepted" ? "（仅已验收状态生效）" : undefined}>
          <DatePicker disabled={status !== "accepted"} />
        </Form.Item>
        <Form.Item name="risk_level" label="风险等级" style={{ minWidth: 110 }}>
          <Select options={Object.entries(PM_RISK).map(([value, o]) => ({ value, label: o.label }))} />
        </Form.Item>
      </Space>
      <Form.Item name="risks" label="风险说明">
        <Input.TextArea rows={2} placeholder="主要风险点" />
      </Form.Item>
      <Form.Item name="next_action" label="下一步动作">
        <Input.TextArea rows={2} placeholder="本周 / 下阶段要做的事" />
      </Form.Item>
      <Form.Item name="remark" label="备注">
        <Input.TextArea rows={2} />
      </Form.Item>
      {isEdit && isAdmin && budgetChanged != null && Math.round(budgetChanged * 100) !== props.initial!.budget_cents && (
        <Form.Item
          name="budget_note"
          label="调整依据（必填）"
          rules={[{ required: true, message: "调整总预算必须填写依据（可含审批编号）" }]}
        >
          <Input.TextArea rows={2} placeholder="如 董事会决议 2026-08 / 审批单 OA-2026-031" />
        </Form.Item>
      )}
      <Button type="primary" htmlType="submit" block loading={loading}>
        {isEdit ? "保存" : "创建"}
      </Button>
    </Form>
  );
}

// ---------------------------------------------------------------------------
// 字典设置
// ---------------------------------------------------------------------------

const DICT_TABS = [
  { key: "dept", label: "所属部门" },
  { key: "ptype", label: "项目类型" },
  { key: "expense_category", label: "费用科目" },
  { key: "pay_method", label: "支付方式" }
];

function DictSettings(props: { dicts: Record<string, PmDict[]>; onSaved: () => void }) {
  const { message } = App.useApp();
  const [drafts, setDrafts] = useState<Record<string, PmDict[]>>({});
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setDrafts({ ...props.dicts });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const draftOf = (type: string) => drafts[type] ?? [];

  const patch = (type: string, i: number, field: "label" | "value" | "active", v: unknown) => {
    setDrafts((d) => {
      const list = [...(d[type] ?? [])];
      list[i] = { ...list[i], [field]: v } as PmDict;
      return { ...d, [type]: list };
    });
  };

  const save = async (type: string) => {
    setSaving(true);
    try {
      const items = draftOf(type).map((d, i) => ({
        value: d.value, label: d.label, sort: i + 1, active: d.active === 0 ? 0 : undefined
      }));
      await put(`/pm/dicts/${type}`, { items });
      message.success("已保存（未列入的既有项自动停用，不删除）");
      props.onSaved();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Tabs
      items={DICT_TABS.map((t) => ({
        key: t.key,
        label: t.label,
        children: (
          <div>
            {draftOf(t.key).map((d, i) => (
              <Space key={d.id ?? i} style={{ display: "flex", marginBottom: 8 }}>
                <Input
                  style={{ width: 220 }}
                  value={d.label}
                  onChange={(e) => patch(t.key, i, "label", e.target.value)}
                  placeholder="显示名"
                />
                <Input
                  style={{ width: 140 }}
                  value={d.value}
                  onChange={(e) => patch(t.key, i, "value", e.target.value)}
                  placeholder="取值（新项可留空自动生成）"
                  disabled={false}
                />
                <Button
                  size="small"
                  type={d.active === 0 ? "default" : "primary"}
                  danger={d.active !== 0}
                  onClick={() => patch(t.key, i, "active", d.active === 0 ? 1 : 0)}
                >
                  {d.active === 0 ? "已停用（点击启用）" : "启用中（点击停用）"}
                </Button>
              </Space>
            ))}
            <Space style={{ marginTop: 12 }}>
              <Button
                onClick={() =>
                  setDrafts((d) => ({ ...d, [t.key]: [...(d[t.key] ?? []), { id: -Date.now(), dict_type: t.key, value: "", label: "", sort: 0, active: 1 }] }))
                }
              >
                加一项
              </Button>
              <Button type="primary" loading={saving} onClick={() => void save(t.key)}>
                保存{t.label}
              </Button>
            </Space>
            <Typography.Paragraph type="secondary" style={{ marginTop: 12, marginBottom: 0, fontSize: 12 }}>
              字典项只能停用不能删除：停用后新数据不可再选，存量记录不受影响。保存以整类覆盖——没出现在列表里的既有项会被停用。
            </Typography.Paragraph>
          </div>
        )
      }))}
    />
  );
}
