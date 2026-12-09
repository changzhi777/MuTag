// 项目导入面板（Phase 5）：选文件 → SheetJS 按表头名解析 → 后端预览（新建/跳过/错误行三态）
// → 确认入库 → 结果；附批次历史与回滚（回滚 = 取消新增项目 + 删其新增明细；挂已有项目的明细保留）。
import { useCallback, useEffect, useState } from "react";
import {
  Alert, App, Button, Modal, Space, Statistic, Table, Tag, Typography, Upload
} from "antd";
import { FileExcelOutlined, ReloadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, post } from "../../api/client";
import { parsePmWorkbook } from "./io";

interface ImportError {
  sheet: string;
  row: number;
  field?: string;
  message: string;
}

interface PreviewResp {
  batch_id: string;
  errors: ImportError[];
  skipped: ImportError[];
  projects_create: number;
  milestones_create: number;
  expenses_create: number;
}

interface BatchItem {
  batch_id: string;
  kind?: "full" | "tdoc_sync";
  file_name: string;
  status: string;
  actor: string;
  created_at: string;
  summary?: {
    source?: string;
    doc?: { title?: string };
    projects_create?: number;
    milestones_create?: number;
    expenses_create?: number;
    counts?: Record<string, number>;
  };
}

const errCols: ColumnsType<ImportError> = [
  { title: "表", dataIndex: "sheet", width: 80 },
  { title: "行", dataIndex: "row", width: 60 },
  { title: "字段", dataIndex: "field", width: 100, render: (v: string | undefined) => v || "-" },
  { title: "原因", dataIndex: "message" }
];

export function PmImportModal(props: { open: boolean; onClose: () => void }) {
  const { message } = App.useApp();
  const [stage, setStage] = useState<"idle" | "preview" | "done">("idle");
  const [preview, setPreview] = useState<PreviewResp | null>(null);
  const [fileName, setFileName] = useState("");
  const [busy, setBusy] = useState(false);

  const reset = () => {
    setStage("idle");
    setPreview(null);
    setFileName("");
  };

  const onFile = async (file: File) => {
    setBusy(true);
    try {
      const buf = await file.arrayBuffer();
      const rows = parsePmWorkbook(buf);
      const body = {
        file_name: file.name,
        projects: rows.projects,
        milestones: rows.milestones,
        expenses: rows.expenses
      };
      setFileName(file.name);
      const resp = await post<PreviewResp>("/pm/import/preview", body);
      setPreview(resp);
      setStage("preview");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setBusy(false);
    }
    return false; // antd Upload beforeUpload
  };

  const onConfirm = async () => {
    if (!preview) return;
    setBusy(true);
    try {
      await post(`/pm/import/batches/${preview.batch_id}/confirm`, {});
      message.success("导入完成");
      setStage("done");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="导入项目台账（xlsx）"
      open={props.open}
      onCancel={() => {
        reset();
        props.onClose();
      }}
      footer={null}
      width={760}
      destroyOnHidden
    >
      <Alert
        style={{ marginBottom: 16 }}
        type="info"
        showIcon
        message="支持《公司项目梳理台账》模板：项目总台账 / 进度跟踪 / 费用明细三张表按表头名读取。备注含【示例】的行自动跳过；编号已存在的项目自动跳过；负责人须为系统账号的显示名。"
      />
      {stage === "idle" && (
        <Upload.Dragger
          accept=".xlsx"
          maxCount={1}
          showUploadList={false}
          beforeUpload={(file) => void onFile(file) as unknown as boolean}
          disabled={busy}
        >
          <p className="ant-upload-drag-icon"><FileExcelOutlined /></p>
          <p className="ant-upload-text">点击或拖入 xlsx 文件</p>
          <p className="ant-upload-hint">解析在本页完成后先出预览，确认后才入库</p>
        </Upload.Dragger>
      )}
      {stage === "preview" && preview && (
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <div>
            <Tag color="blue">{fileName}</Tag>
            {(preview.skipped ?? []).length > 0 && (
              <Tag color="default">跳过 {(preview.skipped ?? []).length} 行</Tag>
            )}
          </div>
          <Space size="large">
            <Statistic title="将新建项目" value={preview.projects_create} />
            <Statistic title="将新建里程碑" value={preview.milestones_create} />
            <Statistic title="将新建费用" value={preview.expenses_create} />
          </Space>
          {(preview.errors ?? []).length > 0 && (
            <Alert
              type="error"
              showIcon
              message={`有 ${preview.errors.length} 行错误，修正后重新导入（确认已拦截）`}
            />
          )}
          <Table
            rowKey={(_, i) => String(i)}
            columns={errCols}
            dataSource={(preview.errors ?? []) as ImportError[]}
            size="small"
            pagination={false}
            locale={{ emptyText: "无错误行" }}
          />
          {(preview.skipped ?? []).length > 0 && (
            <Table
              rowKey={(_, i) => String(i)}
              columns={errCols}
              dataSource={preview.skipped as ImportError[]}
              size="small"
              pagination={false}
              locale={{ emptyText: "" }}
            />
          )}
          <Space>
            <Button
              type="primary"
              loading={busy}
              disabled={(preview.errors ?? []).length > 0}
              onClick={() => void onConfirm()}
            >
              确认导入
            </Button>
            <Button onClick={reset}>重选文件</Button>
          </Space>
        </Space>
      )}
      {stage === "done" && (
        <Alert
          type="success"
          showIcon
          message={`「${fileName}」已导入（可在批次历史回滚）`}
          action={
            <Button size="small" onClick={() => {
              reset();
              props.onClose();
            }}>
              完成
            </Button>
          }
        />
      )}
    </Modal>
  );
}

// 批次历史（嵌入台账页下方的卡片；仅管理员可见——导入本身即管理员功能）
export function PmBatchHistory(props: { reloadKey: number }) {
  const { message } = App.useApp();
  const [items, setItems] = useState<BatchItem[]>([]);

  const load = useCallback(async () => {
    try {
      const r = await api<{ items: BatchItem[] }>("/pm/import/batches");
      setItems(r.items);
    } catch {
      setItems([]); // 非管理员 403 → 静默不展示
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, props.reloadKey]);

  const rollback = (batch: BatchItem) => {
    const isSync = batch.kind === "tdoc_sync";
    Modal.confirm({
      title: `回滚批次 ${batch.batch_id.slice(0, 10)}…？`,
      content: isSync
        ? "本次同步新建的项目将取消归档（编号保留不回池），新增里程碑/费用删除；同步更新的字段若此后未被改动，将恢复为同步前的旧值（每项恢复都记入履历）。"
        : "本次导入的新增项目将取消归档（编号保留不回池），其新增里程碑/费用删除；挂到已有项目的明细保留。",
      okText: "回滚",
      okType: "danger",
      onOk: async () => {
        try {
          await post(`/pm/import/batches/${batch.batch_id}/rollback`, {});
          message.success("已回滚");
          void load();
        } catch (e) {
          message.error((e as Error).message);
        }
      }
    });
  };

  const isSync = (r: BatchItem) => r.kind === "tdoc_sync" || r.summary?.source === "tdoc";

  const cols: ColumnsType<BatchItem> = [
    {
      title: "来源", dataIndex: "kind", width: 110,
      render: (_, r) =>
        isSync(r) ? <Tag color="geekblue">腾讯文档</Tag> : <Tag>上传 xlsx</Tag>
    },
    { title: "名称", dataIndex: "file_name", ellipsis: true },
    {
      title: "状态", dataIndex: "status", width: 90,
      render: (v: string) =>
        v === "confirmed" ? <Tag color="green">已确认</Tag>
          : v === "rolled_back" ? <Tag color="red">已回滚</Tag>
          : <Tag color="gold">待确认</Tag>
    },
    {
      title: "内容", key: "n", width: 220,
      render: (_, r) => {
        const c = r.summary?.counts;
        if (isSync(r) && c) {
          return `项目 ${c.create ?? 0} 新建 / ${c.update ?? 0} 更新 · 里程碑 ${c.ms_add ?? 0}/${c.ms_update ?? 0} · 费用 ${c.exp_add ?? 0}`;
        }
        return `项目 ${r.summary?.projects_create ?? 0} · 里程碑 ${r.summary?.milestones_create ?? 0} · 费用 ${r.summary?.expenses_create ?? 0}`;
      }
    },
    { title: "操作人", dataIndex: "actor", width: 100 },
    { title: "时间", dataIndex: "created_at", width: 150, render: (v: string) => v?.slice(0, 19).replace("T", " ") },
    {
      title: "操作", key: "op", width: 80,
      render: (_, r) =>
        r.status === "confirmed" ? <a onClick={() => rollback(r)}>回滚</a> : "-"
    }
  ];

  if (items.length === 0) return null;
  return (
    <div>
      <Space style={{ marginBottom: 8 }}>
        <Typography.Text type="secondary">导入批次历史</Typography.Text>
        <Button size="small" icon={<ReloadOutlined />} onClick={() => void load()} />
      </Space>
      <Table rowKey="batch_id" columns={cols} dataSource={items} size="small" pagination={false} />
    </div>
  );
}
