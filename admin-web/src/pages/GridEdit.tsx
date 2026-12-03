import { useCallback, useEffect, useRef, useState } from "react";
import { Grid } from "antd";
import { App, Alert, Button, Card, Modal, Space, Spin, Table, Tag, Typography } from "antd";
import { CheckCircleOutlined, ReloadOutlined } from "@ant-design/icons";
import type { FUniver } from "@univerjs/presets";
import UniverSheet from "../components/UniverSheet";
import { api, post } from "../api/client";
import { excelSerialToDateText } from "../utils/date";
import { STATUS_TEXT, type Asset, type AssetStatus, type PreviewResult } from "../types";

// 表格编辑页（Univer 版·事件驱动）：台账全量 Excel 级编辑 → 命令流实时捕获改动 → 差异预览 → 确认入库。
//
// 集成铁律（踩坑实录，勿回退）：
//   1. 数据填充 = 空工作簿 + Facade setValues；改动捕获 = onCommandExecuted 监听
//      sheet.mutation.set-range-values 实时采集（事后读网格 getValues/save 有崩溃风险，勿回退）
//   2. 手造 workbookData 缺默认 styles → 渲染 worker 读 null 白屏；必须空簿 + setValues
//   3. 差异确认浮窗勿改内联 Alert：推挤容器会触发 Univer resize 重算链崩溃（Modal/confirm 浮层安全）
//   4. 日期列：Univer 把日期字面量存成 Excel 序列号 → excelSerialToDateText 换算回 YYYY-MM-DD（46174 坑）
//   5. Enter 提交编辑后微任务 blur：清 Univer 编辑器残留状态，防后续点击触发白屏
//   6. 后端预览响应在零错误时 errors/updates/creates 为 null（Go nil slice），使用前必须 ?? [] 兜底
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
const STATUS_OPTIONS_LIST = Object.values(STATUS_TEXT);
const STATUS_LABEL_TO_ENUM: Record<string, AssetStatus> = Object.fromEntries(
  Object.entries(STATUS_TEXT).map(([enumVal, label]) => [label, enumVal as AssetStatus])
);

// Univer set-range-values mutation 的局部结构（避免为类型引入整个 @univerjs/sheets 包）
interface SetRangeValuesParams {
  subUnitId?: string;
  cellValue?: Record<string, Record<string, { v?: unknown; p?: { body?: { dataStream?: string } } | null } | null>>;
}

const cellText = (v: string | number | null | undefined): string => (v == null ? "" : String(v));

// 资产 → 行数组（字符串矩阵形态；日期列规整为 YYYY-MM-DD，状态列写中文标签供下拉匹配）
function assetRow(a: Asset): (string | number)[] {
  const row: (string | number)[] = [a.tag_id];
  for (const c of EDITOR_COLS) {
    if (c.key === "status") {
      row.push(STATUS_TEXT[a.status]);
      continue;
    }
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

// 快照：tag_id → 17 字段文本（与网格展示同构：日期 YYYY-MM-DD、状态中文标签）
function toSnapshot(rows: Asset[]): Map<string, Record<string, string>> {
  const m = new Map<string, Record<string, string>>();
  for (const a of rows) {
    const values: Record<string, string> = {};
    EDITOR_COLS.forEach((c) => {
      const s = cellText((a as unknown as Record<string, string | number | null>)[c.key]);
      values[c.key] = DATE_KEYS.has(c.key) ? s.slice(0, 10) : s;
    });
    values.status = STATUS_TEXT[a.status];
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
  const fillGuardRef = useRef(false); // bulk 填充期间屏蔽采集，防止初始数据被当成编辑

  // 空簿 + Facade 填数据：表头行 + 资产行；冻结首行 + A 列；状态列下拉
  const fillData = (api: FUniver, rows: Asset[]) => {
    const wb = api.getActiveWorkbook();
    const sheet = wb?.getSheets()[0];
    if (!sheet) return;
    fillGuardRef.current = true;
    const headers = ["资产码", ...EDITOR_COLS.map((c) => c.name)];
    const matrix: (string | number)[][] = [headers, ...rows.map(assetRow)];
    sheet.getRange(0, 0, matrix.length, headers.length).setValues(matrix);
    sheet.setFrozenRows(1);
    sheet.setFrozenColumns(1);
    sheet.setName("资产");
    const statusCol = EDITOR_COLS.findIndex((c) => c.key === "status") + 1;
    if (rows.length > 0) {
      const rule = api
        .newDataValidation()
        .requireValueInList(STATUS_OPTIONS_LIST)
        .setOptions({ showDropDown: true, showErrorMessage: true, error: "请从下拉列表选择状态", errorTitle: "无效的状态" })
        .build();
      sheet.getRange(1, statusCol, rows.length, 1).setDataValidation(rule);
    }
    setTimeout(() => {
      fillGuardRef.current = false;
    }, 0);
  };

  const reload = useCallback(async () => {
    setLoading(true);
    try {
      apiRef.current = null; // 旧实例随 loading gate 卸载销毁，新挂载经 handleReady 重建
      const res = await api<{ items: Asset[] }>("/assets?size=0");
      assetsRef.current = res.items;
      snapshotRef.current = toSnapshot(res.items);
      editsRef.current = new Map();
      setDirtyCount(0);
      setPreview(null);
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
    // debug：命令流全量记录（临时）
    api.addEvent(api.Event.CommandExecuted, (event: { id?: string; params?: SetRangeValuesParams }) => {
      if (event.id !== "sheet.mutation.set-range-values") return;
      if (fillGuardRef.current) return; // bulk 填充不是编辑
      const cellValue = event.params?.cellValue;
      if (!cellValue) return;
      for (const rowKey of Object.keys(cellValue)) {
        const ri = Number(rowKey);
        if (ri === 0) continue; // 表头行
        const asset = assetsRef.current[ri - 1];
        if (!asset) continue; // 越界（插入行等）不采
        const rowData = cellValue[rowKey] || {};
        for (const colKey of Object.keys(rowData)) {
          const colIdx = Number(colKey);
          const col = EDITOR_COLS[colIdx - 1]; // -1 跳过 A 列资产码
          if (!col) continue;
          const cell = rowData[colKey];
          let text: string;
          if (!cell) {
            text = ""; // cell=null = 清空单元格（Univer 清除语义），值记空串
          } else {
            text = cell.v == null ? "" : String(cell.v);
            if (text === "" && cell.p?.body?.dataStream) {
              text = cell.p.body.dataStream.replace(/\r\n$/, ""); // 富文本单元格（v=null，文本在 body.dataStream）
            }
          }
          if (DATE_KEYS.has(col.key)) {
            const asNum = Number(text);
            text = Number.isFinite(asNum) && text !== "" ? excelSerialToDateText(asNum) ?? text : text;
          }
          const prev = editsRef.current.get(asset.tag_id) || {};
          prev[col.key] = text;
          editsRef.current.set(asset.tag_id, prev);
        }
      }
      setDirtyCount(editsRef.current.size);
      // 注意：此处不可发 setBackgroundColor 之类样式命令——样式变更会触发 Univer 渲染 worker
      // 崩溃（MessagePort 链读 null），致事件系统瘫痪+后续操作连环白屏（fx8 实验实证）
    });
  };

  // onPreview：命令流捕获的编辑 vs 快照 diff → 差异 payload（状态标签→枚举；空值=后端忽略）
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
          payload[k] = k === "status" ? STATUS_LABEL_TO_ENUM[v] ?? v : v;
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
      // 后端 Go nil slice 在零错误/零新增时序列化为 null，统一兜底成数组（否则渲染期 .length 直接崩树）
      payloadRowsRef.current = payloadRows;
      setPreview({
        ...res,
        creates: res.creates ?? [],
        updates: res.updates ?? [],
        errors: res.errors ?? []
      });
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const payloadRowsRef = useRef<Record<string, string>[]>([]);

  const onConfirm = async () => {
    if (!preview) return;
    setConfirming(true);
    try {
      const res = await post<{ created: number; updated: number }>(
        `/fin/import/batches/${preview.batch_id}/confirm`, {}
      );
      message.success(`已入库：更新 ${res.updated} 条（履历已留痕）`);
      setPreview(null);
      void reload();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setConfirming(false);
    }
  };

  const hasErrors = (preview?.summary.errors ?? 0) > 0;
  const errorRows = (preview?.errors ?? []).map((e) => ({
    ...e,
    tag_id: payloadRowsRef.current[e.row - 1]?._tag_id ?? "-"
  }));
  const updateDetail = (preview?.updates ?? []).flatMap((u) =>
    Object.keys(u.new).map((k) => ({
      tag_id: u.tag_id,
      field: EDITOR_COLS.find((c) => c.key === k)?.name ?? k,
      old: u.old[k] ?? "",
      new: u.new[k] ?? ""
    }))
  );

  const detailCols: ColumnsTypeOf<{ tag_id: string; field: string; old: string; new: string }> = [
    { title: "码号", dataIndex: "tag_id", width: 140, render: (v: string) => <Typography.Text code style={{ fontSize: 12 }}>{v}</Typography.Text> },
    { title: "字段", dataIndex: "field", width: 100 },
    { title: "旧值", dataIndex: "old", ellipsis: true, render: (v: string) => <Typography.Text type="secondary">{v || "-"}</Typography.Text> },
    { title: "新值", dataIndex: "new", ellipsis: true, render: (v: string) => <Typography.Text strong>{v || "-"}</Typography.Text> }
  ];
  const errCols: ColumnsTypeOf<{ row: number; reason: string; tag_id: string }> = [
    { title: "提交行", dataIndex: "row", width: 80 },
    { title: "码号", dataIndex: "tag_id", width: 150, render: (v: string) => <Typography.Text code style={{ fontSize: 12 }}>{v}</Typography.Text> },
    { title: "原因", dataIndex: "reason", render: (r: string) => <Typography.Text type="danger">{r}</Typography.Text> }
  ];

  // Enter 提交编辑后，Univer 内部编辑器状态残留——后续任何 document 级点击会被其全局事件
  // 分发器处理并读残留状态，有崩溃风险。提交后微任务 blur 清焦点。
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
      <Space wrap align="center" style={{ marginBottom: 16 }}>
        <Typography.Title level={4} style={{ margin: 0 }}>表格编辑</Typography.Title>
        {dirtyCount > 0 && <Tag color="orange" style={{ fontSize: 13 }}>改动行 {dirtyCount}</Tag>}
        <Button icon={<ReloadOutlined />} onClick={() => void reload()}>重载</Button>
        <Button type="primary" icon={<CheckCircleOutlined />} onClick={() => void onPreview()}>
          生成预览
        </Button>
      </Space>

      {!screens.md && (
        <Alert style={{ marginBottom: 16 }} type="warning" showIcon message="表格编辑建议在桌面端使用（网格宽度大，窄屏体验受限）" />
      )}

      {preview && (
        // Modal 浮层（fixed 不改变文档流）——内联 Alert 推挤容器会触发 Univer resize 重算链崩溃白屏
        <Modal
          open
          onCancel={() => setPreview(null)}
          title={`差异预览：更新 ${preview.summary.updates} 行${preview.summary.errors > 0 ? `，错误 ${preview.summary.errors} 行（不入库）` : ""}`}
          width={680}
          footer={
            hasErrors
              ? [<Button key="close" onClick={() => setPreview(null)}>关闭（请先在网格中修正错误行）</Button>]
              : [
                  <Button key="cancel" onClick={() => setPreview(null)}>取消</Button>,
                  <Button key="ok" type="primary" danger loading={confirming} onClick={() => void onConfirm()}>确认入库</Button>
                ]
          }
        >
          {hasErrors && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 12 }}
              message="存在错误行：错误行不会入库，其余行照常提交。请关闭本弹窗在网格中修正后重新生成预览。"
            />
          )}
          {updateDetail.length > 0 && (
            <Table
              rowKey={(r) => `${r.tag_id}-${r.field}`}
              size="small"
              columns={detailCols}
              dataSource={updateDetail}
              pagination={false}
              scroll={{ y: 240 }}
            />
          )}
          {errorRows.length > 0 && (
            <Table
              rowKey={(r) => `${r.row}-${r.reason}`}
              size="small"
              columns={errCols}
              dataSource={errorRows}
              pagination={false}
              style={{ marginTop: 12 }}
              title={() => "错误行（不入库）"}
            />
          )}
        </Modal>
      )}

      <Card size="small" onKeyDownCapture={onCardKeyDown}>
        <Typography.Text type="secondary" style={{ display: "block", marginBottom: 8 }}>
          <Tag>说明</Tag> Excel 级编辑（公式/快捷键/筛选/冻结）；首行与 A 列冻结；状态列下拉可选；资产码列只读（tagId 永不 recycle）；提交走差异预览→确认链路，全部留审计可回滚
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
