import { useCallback, useEffect, useRef, useState } from "react";
import { Grid } from "antd";
import { App, Alert, Button, Card, Modal, Popconfirm, Space, Spin, Statistic, Table, Tag, Typography } from "antd";
import { CheckCircleOutlined, ReloadOutlined } from "@ant-design/icons";
import type { FUniver } from "@univerjs/presets";
import UniverSheet from "../components/UniverSheet";
import { api, post } from "../api/client";
import { excelSerialToDateText } from "../utils/date";
import type { Asset, PreviewResult } from "../types";

// 表格编辑页（Univer 版·事件驱动）：台账全量 Excel 级编辑 → 命令流实时捕获改动 → 差异预览 → 确认入库。
// 集成铁律（踩坑实录，勿回退）：
//   1. 数据填充 = 空工作簿 + Facade setValues（手造 workbookData 缺默认 styles → 渲染 worker 读 null 白屏）
//   2. 改动捕获 = onCommandExecuted 监听 sheet.mutation.set-range-values（事后读网格——getValues/save 在
//      编辑生效后会走内部命令链读 null 崩 React 树，1.5.2/1.6.2 双版本复现）
//   3. 预览结果 = Modal 浮层（内联 Alert 推挤容器触发 Univer resize 重算链，同样白屏）
//   4. 日期列：Univer 把日期字面量存成 Excel 序列号 → excelSerialToDateText 换算回 YYYY-MM-DD（46174 坑）
// A 列资产码只读 = 命令流只采 EDITOR_COLS 列（纪律 1：tagId 永不 recycle）。

// 可编辑列（tag_id 只读——纪律 1）
const EDITOR_COLS: { key: string; name: string }[] = [
  { key: "name", name: "名称" },
  { key: "category", name: "类别" },
  { key: "model", name: "规格型号" },
  { key: "sn", name: "序列号" },
  { key: "buy_date", name: "购置日期" },
  { key: "price", name: "金额" },
  { key: "dept_id", name: "部门" },
  { key: "keeper", name: "保管人" },
  { key: "location", name: "存放地点" },
  { key: "status", name: "状态" },
  { key: "unit", name: "单位" },
  { key: "remark", name: "备注" },
  { key: "brand", name: "品牌" },
  { key: "keeper_phone", name: "保管人电话" },
  { key: "warranty_until", name: "维保到期" },
  { key: "qty", name: "数量" },
  { key: "seq", name: "序号" }
];

const NUMERIC_KEYS = new Set(["qty", "seq"]);
const DATE_KEYS = new Set(["buy_date", "warranty_until"]);

// Univer set-range-values mutation 的局部结构（避免为类型引入整个 @univerjs/sheets 包）
interface SetRangeValuesParams {
  subUnitId?: string;
  cellValue?: Record<string, Record<string, { v?: unknown; p?: { body?: { dataStream?: string } } | null } | null>>;
}

const cellText = (v: string | number | null | undefined): string => (v == null ? "" : String(v));

// 资产 → 行数组（字符串矩阵形态；日期列规整为 YYYY-MM-DD）
function assetRow(a: Asset): (string | number)[] {
  const row: (string | number)[] = [a.tag_id];
  for (const c of EDITOR_COLS) {
    const raw = (a as unknown as Record<string, string | number | null>)[c.key];
    if (NUMERIC_KEYS.has(c.key) && raw != null && raw !== "") {
      const n = Number(raw);
      row.push(Number.isNaN(n) ? String(raw) : n);
    } else {
      const s = raw == null ? "" : String(raw);
      row.push(DATE_KEYS.has(c.key) ? s.slice(0, 10) : s);
    }
  }
  return row;
}

// 快照：tag_id → 17 字段文本（diff 基准）
function toSnapshot(rows: Asset[]): Map<string, Record<string, string>> {
  const m = new Map<string, Record<string, string>>();
  for (const a of rows) {
    const values: Record<string, string> = {};
    EDITOR_COLS.forEach((c) => {
      const s = cellText((a as unknown as Record<string, string | number | null>)[c.key]);
      values[c.key] = DATE_KEYS.has(c.key) ? s.slice(0, 10) : s;
    });
    m.set(a.tag_id, values);
  }
  return m;
}

export default function GridEdit() {
  const { message } = App.useApp();
  const screens = Grid.useBreakpoint();
  const [loading, setLoading] = useState(true);
  const [preview, setPreview] = useState<PreviewResult | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [dirtyCount, setDirtyCount] = useState(0);
  const apiRef = useRef<FUniver | null>(null);
  const snapshotRef = useRef<Map<string, Record<string, string>>>(new Map());
  const assetsRef = useRef<Asset[]>([]);
  const editsRef = useRef<Map<string, Record<string, string>>>(new Map()); // 命令流捕获的编辑（tag_id → 字段新值）

  // 空簿 + Facade 填数据：表头行 + 资产行（冻结首行）
  const fillData = (api: FUniver, rows: Asset[]) => {
    const wb = api.getActiveWorkbook();
    const sheet = wb?.getSheets()[0];
    if (!sheet) return;
    const headers = ["资产码", ...EDITOR_COLS.map((c) => c.name)];
    const matrix: (string | number)[][] = [headers, ...rows.map(assetRow)];
    sheet.getRange(0, 0, matrix.length, headers.length).setValues(matrix);
    sheet.setFrozenRows(1);
  };

  const reload = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api<{ items: Asset[] }>("/assets?size=0");
      assetsRef.current = res.items;
      snapshotRef.current = toSnapshot(res.items);
      editsRef.current = new Map();
      setDirtyCount(0);
      setPreview(null);
      if (apiRef.current) fillData(apiRef.current, res.items);
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  // onReady：空簿填数 + 注册命令流监听（编辑捕获的唯一通道）
  const handleReady = (api: FUniver) => {
    apiRef.current = api;
    fillData(api, assetsRef.current);
    api.addEvent(api.Event.CommandExecuted, (event: { id?: string; params?: SetRangeValuesParams }) => {
      if (event.id !== "sheet.mutation.set-range-values") return;
      const cellValue = event.params?.cellValue;
      if (!cellValue) return;
      for (const rowKey of Object.keys(cellValue)) {
        const ri = Number(rowKey);
        if (ri === 0) continue; // 表头行
        const asset = assetsRef.current[ri - 1];
        if (!asset) continue; // 越界（插入行等）不采
        const rowData = cellValue[rowKey] || {};
        for (const colKey of Object.keys(rowData)) {
          const col = EDITOR_COLS[Number(colKey) - 1]; // -1 跳过 A 列资产码
          if (!col) continue;
          const cell = rowData[colKey];
          if (!cell) continue;
          let text = cell.v == null ? "" : String(cell.v);
          if (text === "" && cell.p?.body?.dataStream) {
            text = cell.p.body.dataStream.replace(/\r\n$/, ""); // 富文本单元格（v=null，文本在 body.dataStream）
          }
          if (DATE_KEYS.has(col.key)) {
            text = excelSerialToDateText(Number(text)) ?? (DATE_KEYS.has(col.key) ? text : "");
          }
          const prev = editsRef.current.get(asset.tag_id) || {};
          prev[col.key] = text;
          editsRef.current.set(asset.tag_id, prev);
        }
      }
      setDirtyCount(editsRef.current.size);
    });
  };

  // onPreview：命令流捕获的编辑 vs 快照 diff → 差异 payload（空值=后端忽略）
  const onPreview = async () => {
    if (!apiRef.current) return;
    const payloadRows: Record<string, string>[] = [];
    for (const [tagID, fields] of editsRef.current) {
      const orig = snapshotRef.current.get(tagID);
      if (!orig) continue;
      const payload: Record<string, string> = { _tag_id: tagID };
      let changed = false;
      for (const [k, v] of Object.entries(fields)) {
        if (v !== orig[k]) {
          payload[k] = v;
          changed = true;
        }
      }
      if (changed) payloadRows.push(payload);
    }
    if (payloadRows.length === 0) {
      message.info("没有改动");
      return;
    }
    try {
      const res = await post<PreviewResult>("/fin/import/preview", {
        mapping_id: "generic",
        file_name: "表格编辑",
        rows: payloadRows
      });
      // debug：window.confirm 原生对话框（零 React 渲染）——区分「React 渲染冲突」vs 其他根因
      const okToConfirm = window.confirm(
        `差异预览：更新 ${res.summary.updates} 行${res.summary.errors > 0 ? `，错误 ${res.summary.errors} 行（将被跳过）` : ""}。\n确认入库？（履历已留痕，可按批次回滚）`
      );
      if (!okToConfirm) return;
      const r2 = await post<{ created: number; updated: number }>(
        `/fin/import/batches/${res.batch_id}/confirm`, {}
      );
      window.alert(`已入库：更新 ${r2.updated} 条`);
      void reload();
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const onConfirm = async () => {
    if (!preview) return;
    setConfirming(true);
    try {
      const res = await post<{ created: number; updated: number }>(
        `/fin/import/batches/${preview.batch_id}/confirm`, {}
      );
      message.success(`已入库：更新 ${res.updated} 条（履历已留痕）`);
      void reload();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setConfirming(false);
    }
  };

  const errCols: ColumnsTypeOf<{ row: number; reason: string }> = [
    { title: "行", dataIndex: "row", width: 60 },
    { title: "原因", dataIndex: "reason", render: (r: string) => <Typography.Text type="danger">{r}</Typography.Text> }
  ];

  // Enter 提交编辑后，Univer 内部编辑器状态残留——后续任何 document 级点击会被其全局事件
  // 分发器处理并读残留状态 null，崩掉整棵 React 树（白屏根因）。提交后微任务 blur 清焦点。
  const onCardKeyDown = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter") return;
    const target = e.target as HTMLElement | null;
    if (!target?.closest?.("[data-u-comp], .univer-")) return; // 仅 Univer 编辑器内的 Enter
    setTimeout(() => {
      const el = document.activeElement as HTMLElement | null;
      if (el && el.tagName === "INPUT" && el.closest(".univer-")) el.blur();
    }, 0);
  };

  return (
    <div>
      <Space wrap style={{ marginBottom: 16 }}>
        <Typography.Title level={4} style={{ margin: 0 }}>表格编辑</Typography.Title>
        <Statistic
          title="改动行"
          value={dirtyCount}
          valueStyle={{ color: dirtyCount > 0 ? "#fa8c16" : undefined }}
        />
        <Button icon={<ReloadOutlined />} onClick={() => void reload()}>重载</Button>
        <Popconfirm
          title="改动集将生成差异预览，确认？"
          onConfirm={() => void onPreview()}
        >
          <Button type="primary" icon={<CheckCircleOutlined />}>
            生成预览
          </Button>
        </Popconfirm>
        {preview && (
          <Popconfirm title={`按预览入库（更新 ${preview.summary.updates} / 错误 ${preview.summary.errors}），确认？`} onConfirm={() => void onConfirm()}>
            <Button type="primary" danger loading={confirming}>确认入库</Button>
          </Popconfirm>
        )}
      </Space>

      {!screens.md && (
        <Alert style={{ marginBottom: 16 }} type="warning" showIcon message="表格编辑建议在桌面端使用（网格宽度大，窄屏体验受限）" />
      )}

      {preview && (
        // Modal 浮层（fixed 不改变文档流）——内联 Alert 推挤容器会触发 Univer resize 重算链崩溃白屏
        <Modal
          open
          onCancel={() => setPreview(null)}
          title={`差异预览：更新 ${preview.summary.updates} 行${preview.summary.errors > 0 ? `，错误 ${preview.summary.errors} 行（将被跳过）` : ""}`}
          footer={
            preview.summary.errors > 0 ? (
              <Button onClick={() => setPreview(null)}>关闭（请先修正错误行）</Button>
            ) : (
              <Popconfirm title="按预览入库，确认？" onConfirm={() => void onConfirm()}>
                <Button type="primary" danger loading={confirming}>确认入库</Button>
              </Popconfirm>
            )
          }
          width={preview.errors.length > 0 ? 560 : 420}
        >
          {preview.summary.errors > 0 && (
            <Table rowKey="row" size="small" columns={errCols} dataSource={preview.errors} pagination={false} />
          )}
          {preview.summary.errors === 0 && (
            <Typography.Text>更新 {preview.summary.updates} 行（履历已留痕，入库后可按批次回滚）。确认入库？</Typography.Text>
          )}
        </Modal>
      )}

      <Card size="small" onKeyDownCapture={onCardKeyDown}>
        <Typography.Text type="secondary" style={{ display: "block", marginBottom: 8 }}>
          <Tag>说明</Tag> Excel 级编辑（公式/快捷键/筛选/冻结）；首行与 A 列冻结；资产码列只读（tagId 永不 recycle）；提交走差异预览→确认链路，全部留审计可回滚
        </Typography.Text>
        {loading ? (
          <div style={{ textAlign: "center", padding: 40 }}><Spin /></div>
        ) : (
          <UniverSheet
            height="calc(100vh - 300px)"
            onReady={handleReady}
          />
        )}
      </Card>
    </div>
  );
}

// antd Table 列类型别称（局部使用）
type ColumnsTypeOf<T> = import("antd/es/table").ColumnsType<T>;
