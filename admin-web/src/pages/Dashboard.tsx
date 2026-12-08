import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { App, Button, Card, Col, Progress, Row, Space, Statistic, Table, Tag, Typography } from "antd";
import {
  ClearOutlined, DownloadOutlined, EditOutlined, MoneyCollectOutlined,
  PrinterOutlined, QrcodeOutlined, TableOutlined, UploadOutlined
} from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, getToken } from "../api/client";
import { STATUS_TEXT, type AssetStatus } from "../types";
import { fmtMoney, fmtRate, PM_ALERT_TYPE, type PmAlert, type PmAlerts, type PmDashboard } from "../types/pm";

interface StatsData {
  total: number;
  by_status: { status: string; count: number }[];
}

// 快捷入口（工作台卡片 → 各功能页）
const SHORTCUTS = [
  { path: "/print", icon: <PrinterOutlined />, label: "打印工场", desc: "批量出码图" },
  { path: "/import", icon: <UploadOutlined />, label: "批量导入", desc: "xlsx 入库去重" },
  { path: "/finance", icon: <MoneyCollectOutlined />, label: "财务对接", desc: "导入导出对账" },
  { path: "/grid", icon: <EditOutlined />, label: "表格编辑", desc: "全量行内改" },
  { path: "/codes", icon: <QrcodeOutlined />, label: "码管理", desc: "作废/扫码统计" },
  { path: "/cleanup", icon: <ClearOutlined />, label: "重复清洗", desc: "快照可恢复" },
  { path: "/assets", icon: <TableOutlined />, label: "资产台账", desc: "查询与编辑" },
  { path: "/pm/dashboard", icon: <TableOutlined />, label: "项目看板", desc: "预算与预警" },
];

const alertCols: ColumnsType<PmAlert> = [
  {
    title: "级别", dataIndex: "level", width: 70,
    render: (v: string) => (v === "red" ? <Tag color="red">红</Tag> : <Tag color="gold">黄</Tag>)
  },
  { title: "类型", dataIndex: "type", width: 110, render: (v: string) => PM_ALERT_TYPE[v] ?? v },
  {
    title: "项目", key: "p", width: 200, ellipsis: true,
    render: (_, r) => `${r.project_code} ${r.project_name}`
  },
  { title: "说明", dataIndex: "message", ellipsis: true }
];

// 工作台（Dashboard）：资产全景状态卡 + 项目全景区块（0010，不放图表——主包体量控制）+ 快捷入口。
export default function Dashboard() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const [data, setData] = useState<StatsData | null>(null);
  const [exporting, setExporting] = useState(false);
  const [pm, setPm] = useState<PmDashboard | null>(null);
  const [pmAlerts, setPmAlerts] = useState<PmAlert[]>([]);

  useEffect(() => {
    api<StatsData>("/stats")
      .then(setData)
      .catch((e) => message.error((e as Error).message));
    // 0010 项目全景：接口失败静默（模块尚未建项目时不打扰工作台）
    api<PmDashboard>("/pm/dashboard")
      .then(setPm)
      .catch(() => undefined);
    api<PmAlerts>("/pm/alerts?level=red")
      .then((r) => setPmAlerts(r.items.slice(0, 5)))
      .catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const statuses = (data?.by_status ?? []).filter(
    (s) => s.status in STATUS_TEXT
  ) as { status: AssetStatus; count: number }[];

  const onExport = async () => {
    setExporting(true);
    try {
      const res = await fetch("/api/admin/stats/report.xlsx", {
        headers: { Authorization: `Bearer ${getToken()}` }
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        throw new Error(body.error || `导出失败（${res.status}）`);
      }
      const blob = await res.blob();
      const fname = `MuTag统计报表_${new Date().toISOString().slice(0, 10)}.xlsx`;
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = fname;
      a.click();
      URL.revokeObjectURL(url);
      message.success("统计报表已下载（状态/分类/部门三分布 + 图表）");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setExporting(false);
    }
  };

  const colProps = { xs: 12, sm: 8, md: 6, xl: 4 } as const;

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      <Row justify="space-between" align="middle">
        <Typography.Title level={4} style={{ margin: 0 }}>资产全景</Typography.Title>
        <Button icon={<DownloadOutlined />} loading={exporting} onClick={onExport}>
          导出统计报表
        </Button>
      </Row>

      <Row gutter={[16, 16]}>
        <Col {...colProps}>
          <Card hoverable onClick={() => nav("/assets")}>
            <Statistic title="资产总数" value={data?.total ?? "…"} />
          </Card>
        </Col>
        {statuses.map((s) => (
          <Col {...colProps} key={s.status}>
            <Card hoverable onClick={() => nav(`/assets?status=${s.status}`)}>
              <Statistic
                title={STATUS_TEXT[s.status]}
                value={s.count}
                valueStyle={{ color: s.status === "scrapped" ? "#999" : undefined }}
              />
              <Progress
                percent={data?.total ? Math.round((s.count / data.total) * 100) : 0}
                strokeColor={s.status === "scrapped" ? "#d9d9d9" : undefined}
                showInfo={false}
                size="small"
              />
            </Card>
          </Col>
        ))}
      </Row>

      {/* 项目全景（0010）：4 个数字 + 最新 5 条红色预警，点击进项目详情；不放图表（工作台在主包内） */}
      <Card
        size="small"
        title="项目全景"
        extra={
          <a onClick={() => nav("/pm/dashboard")}>进入项目看板 →</a>
        }
      >
        <Row gutter={[16, 12]}>
          <Col xs={12} md={6}>
            <div style={{ cursor: "pointer" }} onClick={() => nav("/pm/projects")}>
              <Statistic title="进行中项目" value={pm?.kpis.ongoing ?? "…"} />
            </div>
          </Col>
          <Col xs={12} md={6}>
            <Statistic
              title="平均进度"
              value={pm ? `${pm.kpis.avg_progress.toFixed(1)}%` : "…"}
            />
          </Col>
          <Col xs={12} md={6}>
            <Statistic
              title="预算执行率"
              value={pm ? fmtRate(pm.kpis.exec_rate) : "…"}
              valueStyle={{
                color: pm?.kpis.exec_rate != null && pm.kpis.exec_rate > 1 ? "#ff4d4f" : undefined
              }}
            />
          </Col>
          <Col xs={12} md={6}>
            <Statistic
              title="红色预警"
              value={pm?.alerts.red ?? "…"}
              valueStyle={{ color: (pm?.alerts.red ?? 0) > 0 ? "#ff4d4f" : undefined }}
            />
          </Col>
        </Row>
        <div style={{ marginTop: 8 }}>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            累计支出 ¥{fmtMoney(pm?.kpis.spent_cents)} / 总预算 ¥{fmtMoney(pm?.kpis.budget_cents)}
          </Typography.Text>
        </div>
        <Table
          rowKey={(r) => `${r.type}-${r.project_id}-${r.milestone_id ?? 0}`}
          columns={alertCols}
          dataSource={pmAlerts}
          size="small"
          pagination={false}
          style={{ marginTop: 12 }}
          locale={{ emptyText: "暂无红色预警 🎉" }}
        />
      </Card>

      <Card size="small" title="快捷入口">
        <Row gutter={[12, 12]}>
          {SHORTCUTS.map((s) => (
            <Col xs={12} sm={8} md={4} key={s.path}>
              <Card
                hoverable
                size="small"
                onClick={() => nav(s.path)}
                style={{ textAlign: "center" }}
              >
                <div style={{ fontSize: 22, color: "#0D9488" }}>{s.icon}</div>
                <div style={{ fontWeight: 600, marginTop: 4 }}>{s.label}</div>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>{s.desc}</Typography.Text>
              </Card>
            </Col>
          ))}
        </Row>
      </Card>

      <Typography.Text type="secondary">
        规划中：最近导入批次 · 最近扫码动态 · 维保临期提醒
      </Typography.Text>
    </Space>
  );
}
