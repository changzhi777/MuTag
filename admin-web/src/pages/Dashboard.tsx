import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { App, Button, Card, Col, Progress, Row, Space, Statistic, Typography } from "antd";
import {
  ClearOutlined, DownloadOutlined, EditOutlined, MoneyCollectOutlined,
  PrinterOutlined, QrcodeOutlined, TableOutlined, UploadOutlined
} from "@ant-design/icons";
import { api, getToken } from "../api/client";
import { STATUS_TEXT, type AssetStatus } from "../types";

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
];

// 工作台（Dashboard）：资产全景状态卡（点击带预置筛选跳台账）+ 快捷入口 + 统计报表导出。
// 槽位预留：最近导入批次 / 最近扫码动态 / 维保临期提醒（二期）。
export default function Dashboard() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const [data, setData] = useState<StatsData | null>(null);
  const [exporting, setExporting] = useState(false);

  useEffect(() => {
    api<StatsData>("/stats")
      .then(setData)
      .catch((e) => message.error((e as Error).message));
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
