// 项目详情（/pm/projects/:id）：头部概览（进度/预算/支出/剩余/执行率）+ 三 Tab
// 里程碑 / 费用明细 / 变更记录。编辑权以后端返回的 can 标记为准。
import { useCallback, useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { App, Button, Card, Col, Descriptions, Drawer, Modal, Progress, Row, Space, Table, Tabs, Tag, Timeline, Typography } from "antd";
import { ArrowLeftOutlined, PlusOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, del, post, put } from "../../api/client";
import dayjs from "dayjs";
import {
  dictLabelMap, fmtChangeValue, fmtFieldName, fmtMoney, fmtRate, PM_ACTION, PM_ENTITY, PM_INVOICE, PM_MS_STATUS,
  PM_PAY, PM_PRIORITY, PM_RISK, PM_STATUS,
  type PmDetail, type PmDict, type PmEvent, type PmExpense, type PmMilestone, type PmMsStatus
} from "../../types/pm";
import { ExpenseForm } from "./ExpenseForm";
import { MilestoneForm as SharedMilestoneForm } from "./MilestoneForm";

export default function PmProjectDetailPage() {
  const { id } = useParams();
  const { message } = App.useApp();
  const nav = useNavigate();
  const [detail, setDetail] = useState<PmDetail | null>(null);
  const [dicts, setDicts] = useState<Record<string, PmDict[]>>({});

  const load = useCallback(async () => {
    try {
      const d = await api<PmDetail>(`/pm/projects/${id}`);
      setDetail(d);
    } catch (e) {
      message.error((e as Error).message);
    }
  }, [id]);

  useEffect(() => {
    void load();
    api<Record<string, PmDict[]>>("/pm/dicts").then(setDicts).catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  if (!detail) return <Card loading />;
  const { project: p, can } = detail;

  const dictText = (type: string, v: string) => dicts[type]?.find((d) => d.value === v)?.label ?? v;
  const rate = p.budget_cents ? p.spent_cents / p.budget_cents : null;

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      <Space>
        <Button icon={<ArrowLeftOutlined />} onClick={() => nav("/pm/projects")}>
          返回台账
        </Button>
        <Typography.Title level={4} style={{ margin: 0 }}>
          {p.code} {p.name}
        </Typography.Title>
        <Tag color={PM_STATUS[p.status]?.color}>{PM_STATUS[p.status]?.label ?? p.status}</Tag>
        <Tag color={PM_PRIORITY[p.priority]?.color}>优先级 {PM_PRIORITY[p.priority]?.label ?? p.priority}</Tag>
        <Tag color={PM_RISK[p.risk_level]?.color}>风险 {PM_RISK[p.risk_level]?.label ?? p.risk_level}</Tag>
      </Space>

      <Card size="small">
        <Row gutter={[16, 12]}>
          <Col xs={24} md={10}>
            <Descriptions column={2} size="small">
              <Descriptions.Item label="部门">{dictText("dept", p.dept)}</Descriptions.Item>
              <Descriptions.Item label="类型">{dictText("ptype", p.ptype)}</Descriptions.Item>
              <Descriptions.Item label="负责人">{p.owner_name || "-"}</Descriptions.Item>
              <Descriptions.Item label="当前阶段">{p.stage || "-"}</Descriptions.Item>
              <Descriptions.Item label="立项日期">{p.approve_date}</Descriptions.Item>
              <Descriptions.Item label="计划周期">{p.plan_start} ~ {p.plan_end}</Descriptions.Item>
              <Descriptions.Item label="实际完成">{p.actual_end || "-"}</Descriptions.Item>
              <Descriptions.Item label="最近更新">{p.updated_at.slice(0, 19).replace("T", " ")}</Descriptions.Item>
            </Descriptions>
          </Col>
          <Col xs={24} md={7}>
            <Progress
              percent={p.progress}
              strokeColor={{ from: "#5eead4", to: "#0D9488" }}
              format={(v) => `${v}%`}
            />
            <div style={{ marginTop: 8, color: "#64748b", fontSize: 13 }}>{p.next_action ? `下一步：${p.next_action}` : ""}</div>
          </Col>
          <Col xs={24} md={7}>
            <Descriptions column={1} size="small">
              <Descriptions.Item label="总预算">¥{fmtMoney(p.budget_cents)}</Descriptions.Item>
              <Descriptions.Item label="累计支出">¥{fmtMoney(p.spent_cents)}</Descriptions.Item>
              <Descriptions.Item label="剩余预算">
                <span style={{ color: p.budget_cents - p.spent_cents < 0 ? "#ff4d4f" : undefined }}>
                  ¥{fmtMoney(p.budget_cents - p.spent_cents)}
                </span>
              </Descriptions.Item>
              <Descriptions.Item label="执行率">
                <span style={{ color: rate != null && rate > 1 ? "#ff4d4f" : rate != null && rate >= 0.9 ? "#faad14" : undefined }}>
                  {fmtRate(rate)}
                </span>
              </Descriptions.Item>
            </Descriptions>
          </Col>
        </Row>
        {p.risks && (
          <div style={{ marginTop: 8 }}>
            <Tag color="gold">风险说明</Tag>
            <Typography.Text type="secondary">{p.risks}</Typography.Text>
          </div>
        )}
      </Card>

      <Card size="small">
        <Tabs
          items={[
            {
              key: "ms",
              label: `里程碑（${detail.milestones.length}）`,
              children: <MilestoneTab detail={detail} reload={load} canEdit={can.edit_project} />
            },
            {
              key: "ex",
              label: `费用明细（${detail.expenses.length}）`,
              children: <ExpenseTab detail={detail} reload={load} canEdit={can.edit_expense} dicts={dicts} />
            },
            {
              key: "ev",
              label: "变更记录",
              children: (
                <EventTab
                  events={detail.events}
                  dictMap={{
                    dept: dictLabelMap(dicts.dept), ptype: dictLabelMap(dicts.ptype),
                    category: dictLabelMap(dicts.expense_category), pay_method: dictLabelMap(dicts.pay_method)
                  }}
                />
              )
            }
          ]}
        />
      </Card>
    </Space>
  );
}

// ---------------------------------------------------------------------------
// 里程碑 Tab
// ---------------------------------------------------------------------------

function MilestoneTab(props: { detail: PmDetail; reload: () => void; canEdit: boolean }) {
  const { message } = App.useApp();
  const [editing, setEditing] = useState<PmMilestone | null>(null);
  const [creating, setCreating] = useState(false);
  const pid = props.detail.project.id;

  const remove = (m: PmMilestone) => {
    Modal.confirm({
      title: `作废里程碑「${m.name}」？`,
      content: "作废后不再展示与统计，记录保留（不物理删除）",
      okText: "作废",
      okType: "danger",
      onOk: async () => {
        try {
          await del(`/pm/milestones/${m.id}`);
          message.success("已作废");
          props.reload();
        } catch (e) {
          message.error((e as Error).message);
        }
      }
    });
  };

  const cols: ColumnsType<PmMilestone> = [
    { title: "名称", dataIndex: "name", width: 150 },
    { title: "计划开始", dataIndex: "plan_start", width: 100 },
    {
      title: "计划完成", dataIndex: "plan_end", width: 100,
      render: (v: string, r) => {
        const active = r.status !== "done";
        const overdue = active && v < dayjs().format("YYYY-MM-DD");
        return <span style={{ color: overdue ? "#ff4d4f" : undefined }}>{v}</span>;
      }
    },
    { title: "实际完成", dataIndex: "actual_end", width: 100, render: (v: string | null) => v || "-" },
    { title: "负责人", dataIndex: "responsible", width: 90, render: (v: string | null) => v || "-" },
    {
      title: "状态", dataIndex: "status", width: 90,
      render: (v: PmMsStatus) => <Tag color={PM_MS_STATUS[v]?.color}>{PM_MS_STATUS[v]?.label ?? v}</Tag>
    },
    {
      title: "进度", dataIndex: "progress", width: 130,
      render: (v: number) => <Progress percent={v} size="small" showInfo={false} style={{ width: 90 }} />
    },
    { title: "交付物", dataIndex: "deliverable", ellipsis: true, render: (v: string | null) => v || "-" },
    { title: "延期原因", dataIndex: "delay_reason", ellipsis: true, render: (v: string | null) => v || "-" },
    ...(props.canEdit
      ? [
          {
            title: "操作",
            key: "op",
            width: 100,
            render: (_: unknown, r: PmMilestone) => (
              <Space size={4}>
                <a onClick={() => setEditing(r)}>编辑</a>
                <a style={{ color: "#ff4d4f" }} onClick={() => remove(r)}>作废</a>
              </Space>
            )
          } as const
        ]
      : [])
  ];

  return (
    <div>
      {props.canEdit && (
        <div style={{ marginBottom: 12 }}>
          <Button type="primary" size="small" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
            新建里程碑
          </Button>
        </div>
      )}
      <Table
        rowKey="id"
        columns={cols}
        dataSource={props.detail.milestones}
        size="small"
        pagination={false}
      />
      <Drawer
        title={creating ? "新建里程碑" : `编辑里程碑 · ${editing?.name ?? ""}`}
        width={460}
        open={creating || editing !== null}
        onClose={() => {
          setCreating(false);
          setEditing(null);
        }}
        destroyOnHidden
        footer={null}
      >
        {(creating || editing) && (
          <SharedMilestoneForm
            initial={editing}
            onSubmit={async (payload) => {
              if (creating) {
                await post(`/pm/projects/${pid}/milestones`, payload);
                message.success("里程碑已创建");
              } else {
                const r = await put<{ changed: number }>(`/pm/milestones/${editing!.id}`, payload);
                message.success(r.changed > 0 ? `已保存（${r.changed} 项变更入履历）` : "无变化");
              }
              setCreating(false);
              setEditing(null);
              props.reload();
            }}
          />
        )}
      </Drawer>
    </div>
  );
}

// ---------------------------------------------------------------------------
// 费用 Tab
// ---------------------------------------------------------------------------

function ExpenseTab(props: { detail: PmDetail; reload: () => void; canEdit: boolean; dicts: Record<string, PmDict[]> }) {
  const { message } = App.useApp();
  const [editing, setEditing] = useState<PmExpense | null>(null);
  const [creating, setCreating] = useState(false);
  const pid = props.detail.project.id;
  const list = props.detail.expenses;
  const total = list.reduce((s, e) => s + e.amount_cents, 0);

  const remove = (e: PmExpense) => {
    Modal.confirm({
      title: `作废这笔费用（¥${fmtMoney(e.amount_cents)}）？`,
      content: "作废后不再计入累计支出，记录保留（不物理删除）",
      okText: "作废",
      okType: "danger",
      onOk: async () => {
        try {
          await del(`/pm/expenses/${e.id}`);
          message.success("已作废");
          props.reload();
        } catch (e2) {
          message.error((e2 as Error).message);
        }
      }
    });
  };

  const cols: ColumnsType<PmExpense> = [
    { title: "支出日期", dataIndex: "spent_date", width: 100 },
    { title: "费用科目", dataIndex: "category", width: 100 },
    { title: "说明", dataIndex: "description", ellipsis: true, render: (v: string | null) => v || "-" },
    { title: "供应商", dataIndex: "vendor", width: 120, ellipsis: true, render: (v: string | null) => v || "-" },
    { title: "凭证号", dataIndex: "voucher_no", width: 110, render: (v: string | null) => v || "-" },
    {
      title: "金额", dataIndex: "amount_cents", width: 110, align: "right",
      render: (v: number) => fmtMoney(v)
    },
    { title: "支付方式", dataIndex: "pay_method", width: 90, render: (v: string) => PM_PAY[v] ?? v },
    {
      title: "发票", dataIndex: "invoice_status", width: 90,
      render: (v: string) => <Tag color={PM_INVOICE[v]?.color}>{PM_INVOICE[v]?.label ?? v}</Tag>
    },
    { title: "经办人", dataIndex: "handler", width: 90, render: (v: string | null) => v || "-" },
    ...(props.canEdit
      ? [
          {
            title: "操作",
            key: "op",
            width: 100,
            render: (_: unknown, r: PmExpense) => (
              <Space size={4}>
                <a onClick={() => setEditing(r)}>编辑</a>
                <a style={{ color: "#ff4d4f" }} onClick={() => remove(r)}>作废</a>
              </Space>
            )
          } as const
        ]
      : [])
  ];

  return (
    <div>
      <div style={{ marginBottom: 12, display: "flex", justifyContent: "space-between" }}>
        {props.canEdit ? (
          <Button type="primary" size="small" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
            登记费用
          </Button>
        ) : (
          <span />
        )}
        <Typography.Text>有效费用合计：¥{fmtMoney(total)}</Typography.Text>
      </div>
      <Table rowKey="id" columns={cols} dataSource={list} size="small" pagination={false} />
      <Drawer
        title={creating ? "登记费用" : "编辑费用"}
        width={460}
        open={creating || editing !== null}
        onClose={() => {
          setCreating(false);
          setEditing(null);
        }}
        destroyOnHidden
        footer={null}
      >
        {(creating || editing) && (
          <ExpenseForm
            dicts={props.dicts}
            initial={editing}
            onSubmit={async (payload) => {
              if (creating) {
                await post(`/pm/projects/${pid}/expenses`, payload);
                message.success("费用已登记");
              } else {
                const r = await put<{ changed: number }>(`/pm/expenses/${editing!.id}`, payload);
                message.success(r.changed > 0 ? `已保存（${r.changed} 项变更入履历）` : "无变化");
              }
              setCreating(false);
              setEditing(null);
              props.reload();
            }}
          />
        )}
      </Drawer>
    </div>
  );
}

// ---------------------------------------------------------------------------
// 变更记录 Tab
// ---------------------------------------------------------------------------

function EventTab(props: {
  events: PmEvent[];
  dictMap: { dept?: Record<string, string>; ptype?: Record<string, string>;
             category?: Record<string, string>; pay_method?: Record<string, string> };
}) {
  const items = props.events.map((e) => {
    const act = PM_ACTION[e.action] ?? { label: e.action, color: "default" };
    const changes = Object.entries(e.changes ?? {})
      .map(([k, v]) => {
        const dm = (props.dictMap as Record<string, Record<string, string> | undefined>)[k];
        return `${fmtFieldName(k)}：${fmtChangeValue(k, v.old, dm)} → ${fmtChangeValue(k, v.new, dm)}`;
      })
      .join("；");
    return {
      key: e.id,
      color: e.action === "void" ? "red" : e.action === "create" ? "green" : "blue",
      dot: <Tag color={act.color} style={{ marginInlineEnd: 0 }}>{act.label}</Tag>,
      children: (
        <>
          <Space size={6} wrap>
            <Tag>{PM_ENTITY[e.entity_type] ?? e.entity_type}</Tag>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {e.created_at.slice(0, 19).replace("T", " ")} · {e.actor}
            </Typography.Text>
          </Space>
          <div style={{ fontSize: 13, marginTop: 2 }}>{changes || (e.action === "create" ? "创建" : "")}</div>
          {e.note && (
            <div style={{ marginTop: 4 }}>
              <Tag color="gold">调整依据</Tag>
              <Typography.Text>{e.note}</Typography.Text>
            </div>
          )}
        </>
      )
    };
  });
  return props.events.length ? (
    <Timeline items={items} />
  ) : (
    <Typography.Text type="secondary">暂无变更记录</Typography.Text>
  );
}
