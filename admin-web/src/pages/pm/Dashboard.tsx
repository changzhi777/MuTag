// 项目看板（/pm/dashboard）：KPI ×8 + 状态分布饼图 + 部门预算 vs 支出柱状图 +
// 月度支出趋势 + 预警清单 + 历史月份回看（读快照）。全部口径来自后端同一计算核心。
import { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";
import { App, Card, Col, Row, Segmented, Select, Space, Statistic, Table, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  Bar, BarChart, CartesianGrid, Cell, Legend, Pie, PieChart, ResponsiveContainer, Tooltip as RTooltip, XAxis, YAxis
} from "recharts";
import { api } from "../../api/client";
import {
  fmtMoney, fmtRate, PM_ALERT_TYPE,
  type PmAlert, PmAlerts, PmDashboard, PmDeptRow, PmSnapshot, PmSnapshotMeta, PmStatusRow
} from "../../types/pm";

const TEAL = "#0D9488";
const PIE_COLORS = ["#3b82f6", "#0D9488", "#f59e0b", "#22c55e", "#94a3b8"];

// 状态分布表
const statusCols: ColumnsType<PmStatusRow> = [
  { title: "状态", dataIndex: "label", width: 90 },
  { title: "项目数", dataIndex: "count", width: 80, align: "right" },
  { title: "总预算", dataIndex: "budget_cents", align: "right", render: (v: number) => fmtMoney(v) },
  { title: "累计支出", dataIndex: "spent_cents", align: "right", render: (v: number) => fmtMoney(v) }
];

export default function PmDashboardPage() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const [live, setLive] = useState<PmDashboard | null>(null);
  const [alerts, setAlerts] = useState<PmAlerts | null>(null);
  const [alertFilter, setAlertFilter] = useState<"all" | "red" | "yellow">("all");
  const [snaps, setSnaps] = useState<PmSnapshotMeta[]>([]);
  const [period, setPeriod] = useState<string>(""); // 空 = 当月实况
  const [snap, setSnap] = useState<PmSnapshot | null>(null);

  const loadLive = useCallback(async () => {
    try {
      const [d, a] = await Promise.all([
        api<PmDashboard>("/pm/dashboard"),
        api<PmAlerts>("/pm/alerts")
      ]);
      setLive(d);
      setAlerts(a);
    } catch (e) {
      message.error((e as Error).message);
    }
  }, []);

  useEffect(() => {
    void loadLive();
    api<{ items: PmSnapshotMeta[] }>("/pm/snapshots")
      .then((r) => setSnaps(r.items))
      .catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 历史月份：读快照；切回当月清空
  useEffect(() => {
    if (!period) {
      setSnap(null);
      return;
    }
    api<PmSnapshot>(`/pm/snapshots/${period}`)
      .then(setSnap)
      .catch((e) => {
        message.error((e as Error).message);
        setPeriod("");
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [period]);

  const kpis = snap?.data.kpis ?? live?.kpis;
  const byStatus = snap?.data.by_status ?? live?.by_status ?? [];
  const byDept = snap?.data.by_dept ?? live?.by_dept ?? [];
  const trend = live?.trend ?? [];

  const pieData = useMemo(
    () => byStatus.filter((s) => s.count > 0).map((s) => ({ name: s.label, value: s.count })),
    [byStatus]
  );
  const barData = useMemo(
    () =>
      byDept
        .filter((d) => d.count > 0)
        .map((d) => ({ dept: d.label, 预算: d.budget_cents / 100, 支出: d.spent_cents / 100 })),
    [byDept]
  );
  const trendData = useMemo(() => trend.map((t) => ({ month: t.month.slice(2), 支出: t.spent_cents / 100 })), [trend]);

  const alertItems = (alerts?.items ?? []).filter((a) => alertFilter === "all" || a.level === alertFilter);

  const alertCols: ColumnsType<PmAlert> = [
    {
      title: "级别", dataIndex: "level", width: 80,
      render: (v: string) =>
        v === "red" ? <Tag color="red">红</Tag> : <Tag color="gold">黄</Tag>
    },
    { title: "类型", dataIndex: "type", width: 120, render: (v: string) => PM_ALERT_TYPE[v] ?? v },
    {
      title: "项目", dataIndex: "project_code", width: 190,
      render: (_, r) => (
        <a onClick={() => nav(`/pm/projects/${r.project_id}`)}>
          {r.project_code} {r.project_name}
        </a>
      )
    },
    {
      title: "对象", key: "target", width: 140,
      render: (_, r) =>
        r.milestone_name ? <Typography.Text type="secondary">里程碑「{r.milestone_name}」</Typography.Text> : "-"
    },
    { title: "说明", dataIndex: "message" }
  ];

  const deptCols: ColumnsType<PmDeptRow> = [
    { title: "部门", dataIndex: "label", width: 90 },
    { title: "项目数", dataIndex: "count", width: 70, align: "right" },
    { title: "总预算", dataIndex: "budget_cents", align: "right", render: (v: number) => fmtMoney(v) },
    { title: "累计支出", dataIndex: "spent_cents", align: "right", render: (v: number) => fmtMoney(v) },
    {
      title: "执行率", key: "rate", width: 100, align: "right",
      render: (_, r) => {
        if (r.exec_rate == null) return "-";
        const color = r.exec_rate > 1 ? "#ff4d4f" : r.exec_rate >= 0.9 ? "#faad14" : undefined;
        return <span style={{ color }}>{fmtRate(r.exec_rate)}</span>;
      }
    },
    {
      title: "超支", dataIndex: "overspend_count", width: 70, align: "right",
      render: (v: number) => (v > 0 ? <span style={{ color: "#ff4d4f" }}>{v}</span> : v)
    }
  ];

  const yuan = (cents: number | null | undefined) => `¥${fmtMoney(cents)}`;

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      <Row justify="space-between" align="middle">
        <Space align="center">
          <Typography.Title level={4} style={{ margin: 0 }}>项目看板</Typography.Title>
          {period ? <Tag color="purple">历史 · {period}</Tag> : <Tag color="teal">实况 · {live?.as_of ?? "…"}</Tag>}
        </Space>
        <Space>
          <Typography.Text type="secondary">历史月份</Typography.Text>
          <Select
            allowClear
            placeholder="当月实况"
            style={{ width: 140 }}
            value={period || undefined}
            onChange={(v) => setPeriod(v || "")}
            options={snaps.map((s) => ({ value: s.period, label: s.period }))}
          />
        </Space>
      </Row>

      {/* KPI ×8 */}
      <Row gutter={[12, 12]}>
        {[
          { title: "项目总数", value: kpis?.total ?? "…", tip: "含已取消项目" },
          { title: "进行中", value: kpis?.ongoing ?? "…" },
          { title: "已验收", value: kpis?.accepted ?? "…" },
          { title: "平均进度", value: kpis ? `${kpis.avg_progress.toFixed(1)}%` : "…", tip: "含已取消项目（模板口径）" },
          { title: "总预算", value: yuan(kpis?.budget_cents) },
          { title: "累计支出", value: yuan(kpis?.spent_cents) },
          {
            title: "预算执行率",
            value: kpis ? fmtRate(kpis.exec_rate) : "…",
            tip: "累计支出 ÷ 总预算",
            color: kpis?.exec_rate != null && kpis.exec_rate > 1 ? "#ff4d4f" : undefined
          },
          {
            title: "超支项目",
            value: kpis?.overspend_count ?? "…",
            color: (kpis?.overspend_count ?? 0) > 0 ? "#ff4d4f" : undefined
          }
        ].map((k) => (
          <Col xs={12} sm={8} md={6} xl={3} key={k.title}>
            <Card size="small">
              <Statistic
                title={<Tooltip title={k.tip}>{k.title}</Tooltip>}
                value={k.value}
                valueStyle={{ color: k.color, fontSize: 20 }}
              />
            </Card>
          </Col>
        ))}
      </Row>

      {/* 图表两联 */}
      <Row gutter={[16, 16]}>
        <Col xs={24} lg={10}>
          <Card size="small" title="项目状态分布">
            <ResponsiveContainer width="100%" height={240}>
              <PieChart>
                <Pie data={pieData} dataKey="value" nameKey="name" innerRadius={55} outerRadius={90} paddingAngle={2}>
                  {pieData.map((_, i) => (
                    <Cell key={i} fill={PIE_COLORS[i % PIE_COLORS.length]} />
                  ))}
                </Pie>
                <RTooltip />
                <Legend />
              </PieChart>
            </ResponsiveContainer>
          </Card>
        </Col>
        <Col xs={24} lg={14}>
          <Card size="small" title="各部门预算 vs 支出（元）">
            <ResponsiveContainer width="100%" height={240}>
              <BarChart data={barData} margin={{ top: 8, right: 8, left: 8, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="dept" fontSize={12} />
                <YAxis fontSize={12} tickFormatter={(v: number) => `${Math.round(v / 10000)}万`} />
                <RTooltip formatter={(v) => `¥${Number(v).toLocaleString("zh-CN")}`} />
                <Legend />
                <Bar dataKey="预算" fill="#93c5fd" radius={[3, 3, 0, 0]} />
                <Bar dataKey="支出" fill={TEAL} radius={[3, 3, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </Card>
        </Col>
      </Row>

      {/* 趋势 + 两张分布表 */}
      <Row gutter={[16, 16]}>
        <Col xs={24} xl={14}>
          <Card size="small" title="月度支出趋势（近 12 个月，元）">
            <ResponsiveContainer width="100%" height={220}>
              <BarChart data={trendData} margin={{ top: 8, right: 8, left: 8, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="month" fontSize={12} />
                <YAxis fontSize={12} tickFormatter={(v: number) => `${Math.round(v / 10000)}万`} />
                <RTooltip formatter={(v) => `¥${Number(v).toLocaleString("zh-CN")}`} />
                <Bar dataKey="支出" fill={TEAL} radius={[3, 3, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </Card>
        </Col>
        <Col xs={24} xl={10}>
          <Card size="small" title="状态分布" style={{ marginBottom: 16 }}>
            <Table
              rowKey="status"
              columns={statusCols}
              dataSource={byStatus}
              size="small"
              pagination={false}
              scroll={{ y: 150 }}
            />
          </Card>
          <Card size="small" title="部门汇总">
            <Table
              rowKey="dept"
              columns={deptCols}
              dataSource={byDept.filter((d) => d.count > 0)}
              size="small"
              pagination={false}
              scroll={{ y: 150 }}
            />
          </Card>
        </Col>
      </Row>

      {/* 预警清单（历史月份不展示实时预警） */}
      {!period && (
        <Card
          size="small"
          title={
            <Space>
              预警清单
              <Tag color="red">红 {alerts?.red ?? 0}</Tag>
              <Tag color="gold">黄 {alerts?.yellow ?? 0}</Tag>
            </Space>
          }
          extra={
            <Segmented
              size="small"
              value={alertFilter}
              onChange={(v) => setAlertFilter(v as typeof alertFilter)}
              options={[
                { label: "全部", value: "all" },
                { label: "红", value: "red" },
                { label: "黄", value: "yellow" }
              ]}
            />
          }
        >
          <Table
            rowKey={(r) => `${r.type}-${r.project_id}-${r.milestone_id ?? 0}`}
            columns={alertCols}
            dataSource={alertItems}
            size="small"
            pagination={{ pageSize: 8, showSizeChanger: false }}
            locale={{ emptyText: "暂无预警 🎉" }}
          />
        </Card>
      )}
    </Space>
  );
}
