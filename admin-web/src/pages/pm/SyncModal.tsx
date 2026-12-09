// 腾讯文档同步弹窗（讨论稿 §14.5）：粘贴链接 → 只读预览（六类明细）→ 字段勾选与预算依据
// → 确认入库 → 结果。文档链接记 localStorage；提示一律走 App.useApp()。
// 预算行高亮且必须填依据（除非取消勾选该字段）——与手动编辑「调预算必填依据」同口径。
import { useEffect, useMemo, useState } from "react";
import {
  Alert, App, Button, Checkbox, Collapse, Input, Modal, Space, Statistic, Switch, Table, Tag, Typography
} from "antd";
import { CloudDownloadOutlined, ReloadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { post } from "../../api/client";
import {
  fmtChangeValue, fmtMoney, dictLabelMap, PM_MS_STATUS,
  type PmDict, type PmSyncConfirmResult, type PmSyncError, type PmSyncPreview,
  type PmSyncRow, type PmSyncUpdateProject
} from "../../types/pm";

const URL_KEY = "pm_sync_doc_url";

const errCols: ColumnsType<PmSyncError> = [
  { title: "表", dataIndex: "sheet", width: 80 },
  { title: "工作表行", dataIndex: "row", width: 90 },
  { title: "原因", dataIndex: "message" }
];

export function PmSyncModal(props: {
  open: boolean;
  dicts: PmDict[];
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const [stage, setStage] = useState<"idle" | "preview" | "done">("idle");
  const [url, setUrl] = useState("");
  const [preview, setPreview] = useState<PmSyncPreview | null>(null);
  const [result, setResult] = useState<PmSyncConfirmResult | null>(null);
  const [busy, setBusy] = useState(false);
  // 编号 → 字段key → 是否勾选（缺省全勾）
  const [fieldsSel, setFieldsSel] = useState<Record<string, Record<string, boolean>>>({});
  const [budgetNotes, setBudgetNotes] = useState<Record<string, string>>({});
  const [includeDetails, setIncludeDetails] = useState(true);

  const dictMap = useMemo(() => dictLabelMap(props.dicts), [props.dicts]);

  useEffect(() => {
    if (props.open) {
      setUrl(localStorage.getItem(URL_KEY) ?? "");
    }
  }, [props.open]);

  const reset = () => {
    setStage("idle");
    setPreview(null);
    setResult(null);
    setFieldsSel({});
    setBudgetNotes({});
    setIncludeDetails(true);
  };

  const onPreview = async () => {
    const link = url.trim();
    if (!link) {
      message.warning("请粘贴腾讯文档链接");
      return;
    }
    setBusy(true);
    try {
      const r = await post<PmSyncPreview>("/pm/sync/preview", { url: link });
      localStorage.setItem(URL_KEY, link);
      const sel: Record<string, Record<string, boolean>> = {};
      for (const up of r.update_projects ?? []) {
        sel[up.code] = Object.fromEntries((up.fields ?? []).map((f) => [f.key, true]));
      }
      setFieldsSel(sel);
      setPreview(r);
      setStage("preview");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const budgetMissing = useMemo(() => {
    if (!preview) return false;
    return (preview.update_projects ?? []).some(
      (up) => up.fields.some((f) => f.key === "budget_cents" && fieldsSel[up.code]?.budget_cents)
        && !(budgetNotes[up.code] ?? "").trim()
    );
  }, [preview, fieldsSel, budgetNotes]);

  const onConfirm = async () => {
    if (!preview) return;
    setBusy(true);
    try {
      const fields: Record<string, string[]> = {};
      for (const up of preview.update_projects ?? []) {
        const keys = (up.fields ?? []).filter((f) => fieldsSel[up.code]?.[f.key]).map((f) => f.key);
        if (keys.length > 0) fields[up.code] = keys;
      }
      const budget_notes: Record<string, string> = {};
      for (const [code, note] of Object.entries(budgetNotes)) {
        if (note.trim()) budget_notes[code] = note.trim();
      }
      const r = await post<PmSyncConfirmResult>(
        `/pm/sync/batches/${preview.batch_id}/confirm`,
        { fields, budget_notes, include_details: includeDetails }
      );
      setResult(r);
      setStage("done");
      message.success("同步完成");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const counts = preview?.counts ?? {};

  return (
    <SyncModalView
      {...props}
      {...{
        stage, url, setUrl, preview, result, busy, fieldsSel, setFieldsSel,
        budgetNotes, setBudgetNotes, includeDetails, setIncludeDetails,
        dictMap, budgetMissing, onPreview, onConfirm, reset, counts, errCols
      }}
    />
  );
}

// 视图层拆出以便内聚字段勾选表格（props 全透传——弹窗状态都在上层）。
function SyncModalView(props: {
  open: boolean;
  onClose: () => void;
  stage: "idle" | "preview" | "done";
  url: string;
  setUrl: (v: string) => void;
  preview: PmSyncPreview | null;
  result: PmSyncConfirmResult | null;
  busy: boolean;
  fieldsSel: Record<string, Record<string, boolean>>;
  setFieldsSel: (v: Record<string, Record<string, boolean>>) => void;
  budgetNotes: Record<string, string>;
  setBudgetNotes: (v: Record<string, string>) => void;
  includeDetails: boolean;
  setIncludeDetails: (v: boolean) => void;
  dictMap?: Record<string, string>;
  budgetMissing: boolean;
  onPreview: () => void;
  onConfirm: () => void;
  reset: () => void;
  counts: Record<string, number>;
  errCols: ColumnsType<PmSyncError>;
}) {
  const { stage, url, setUrl, preview, result, busy, fieldsSel, setFieldsSel,
    budgetNotes, setBudgetNotes, includeDetails, setIncludeDetails,
    dictMap, budgetMissing, onPreview, onConfirm, reset, counts, errCols } = props;
  const display = (key: string, v: unknown) => fmtChangeValue(key, v, dictMap);

  const createCols: ColumnsType<NonNullable<PmSyncPreview["create_projects"]>[number]> = [
    { title: "编号", dataIndex: "code", width: 110, render: (v: string | undefined) => v || "（确认时取号）" },
    { title: "名称", dataIndex: "name" },
    { title: "部门", dataIndex: "dept", width: 90, render: (v) => display("dept", v) },
    { title: "类型", dataIndex: "ptype", width: 100, render: (v) => display("ptype", v) },
    { title: "状态", dataIndex: "status", width: 80, render: (v) => display("status", v) },
    { title: "进度", dataIndex: "progress", width: 70, render: (v) => `${v ?? 0}%` },
    { title: "总预算", dataIndex: "budget_cents", width: 110, render: (v) => `¥${fmtMoney(v)}` }
  ];

  const msAddCols: ColumnsType<PmSyncRow> = [
    { title: "项目", dataIndex: "project_code", width: 110 },
    { title: "里程碑", dataIndex: "name" },
    { title: "计划", width: 190, render: (_, r) => `${r.plan_start ?? "-"} ~ ${r.plan_end ?? "-"}` },
    { title: "状态", dataIndex: "status", width: 80, render: (v) => PM_MS_STATUS[v as keyof typeof PM_MS_STATUS]?.label ?? v ?? "-" },
    { title: "完成率", dataIndex: "progress", width: 70, render: (v) => `${v ?? 0}%` }
  ];

  const expAddCols: ColumnsType<PmSyncRow> = [
    { title: "项目", dataIndex: "project_code", width: 110 },
    { title: "支出日期", dataIndex: "spent_date", width: 100 },
    { title: "说明", dataIndex: "description", ellipsis: true },
    { title: "供应商", dataIndex: "vendor", width: 110 },
    { title: "金额", dataIndex: "amount_cents", width: 110, render: (v) => `¥${fmtMoney(v)}` }
  ];

  return (
    <Modal
      open={props.open}
      onCancel={props.onClose}
      title="从腾讯文档同步项目台账"
      footer={null}
      width={860}
      destroyOnHidden
    >
      {stage === "idle" && (
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <Alert
            type="info" showIcon
            message="粘贴《公司项目梳理台账》的腾讯文档链接，系统只读比对后给出预览；确认前不会改动任何数据。"
          />
          <Space.Compact style={{ width: "100%" }}>
            <Input
              placeholder="https://docs.qq.com/sheet/…"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              onPressEnter={() => void onPreview()}
              disabled={busy}
            />
            <Button type="primary" icon={<CloudDownloadOutlined />} loading={busy} onClick={onPreview}>
              读取并比对
            </Button>
          </Space.Compact>
        </Space>
      )}

      {stage === "preview" && preview && (
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <div>
            <Typography.Text strong>{preview.doc.title}</Typography.Text>
            {preview.doc.last_modified && (
              <Typography.Text type="secondary" style={{ marginLeft: 12 }}>
                最后修改：{preview.doc.last_modified}
              </Typography.Text>
            )}
          </div>
          <Space size="large" wrap>
            <Statistic title="新建项目" value={counts.create ?? 0} />
            <Statistic title="更新项目" value={counts.update ?? 0} />
            <Statistic title="新增里程碑" value={counts.ms_add ?? 0} />
            <Statistic title="更新里程碑" value={counts.ms_update ?? 0} />
            <Statistic title="新增费用" value={counts.exp_add ?? 0} />
            <Statistic title="错误行" value={counts.errors ?? 0} />
          </Space>
          {(counts.ms_skip_voided ?? 0) > 0 && (
            <Alert
              type="warning" showIcon
              message={`${counts.ms_skip_voided} 个里程碑与已作废记录同名，已跳过不自动恢复`}
              description={(preview.milestones?.skip_voided ?? []).map((s) => `${s.code} · ${s.name}`).join("；")}
            />
          )}

          {(preview.create_projects ?? []).length > 0 && (
            <>
              <Typography.Text strong>新建项目（{preview.create_projects.length}）</Typography.Text>
              <Table
                rowKey={(r) => r.code || r.name}
                columns={createCols}
                dataSource={preview.create_projects}
                size="small"
                pagination={false}
              />
            </>
          )}

          {(preview.update_projects ?? []).length > 0 && (
            <>
              <Typography.Text strong>
                更新项目（{preview.update_projects.length}）——逐字段勾选，未勾选的字段不会改动
              </Typography.Text>
              {preview.update_projects.map((up) => (
                <UpdateProjectCard
                  key={up.code}
                  up={up}
                  sel={fieldsSel[up.code] ?? {}}
                  onChange={(sel) => setFieldsSel({ ...fieldsSel, [up.code]: sel })}
                  note={budgetNotes[up.code] ?? ""}
                  onNote={(v) => setBudgetNotes({ ...budgetNotes, [up.code]: v })}
                  display={display}
                />
              ))}
            </>
          )}

          <Space>
            <Typography.Text>同步新增明细（里程碑 / 费用）</Typography.Text>
            <Switch checked={includeDetails} onChange={setIncludeDetails} />
          </Space>
          {includeDetails && (
            <Collapse
              size="small"
              items={[
                {
                  key: "ms", label: `新增里程碑（${preview.milestones?.add?.length ?? 0}）`,
                  children: (
                    <Table
                      rowKey={(r, i) => `${r.project_code}-${r.name}-${i}`}
                      columns={msAddCols}
                      dataSource={preview.milestones?.add ?? []}
                      size="small"
                      pagination={false}
                      locale={{ emptyText: "无" }}
                    />
                  )
                },
                {
                  key: "msu", label: `更新里程碑（${preview.milestones?.update?.length ?? 0}）`,
                  children: (
                    <Table
                      rowKey="milestone_id"
                      columns={[
                        { title: "项目", dataIndex: "code", width: 110 },
                        { title: "里程碑", dataIndex: "name", width: 140 },
                        {
                          title: "变化", render: (_, r) =>
                            (r.fields ?? []).map((f) => `${f.label}：${display(f.key, f.old)} → ${display(f.key, f.new)}`).join("；")
                        }
                      ]}
                      dataSource={preview.milestones?.update ?? []}
                      size="small"
                      pagination={false}
                      locale={{ emptyText: "无" }}
                    />
                  )
                },
                {
                  key: "exp", label: `新增费用（${preview.expenses?.add?.length ?? 0}）`,
                  children: (
                    <Table
                      rowKey={(_, i) => String(i)}
                      columns={expAddCols}
                      dataSource={preview.expenses?.add ?? []}
                      size="small"
                      pagination={false}
                      locale={{ emptyText: "无" }}
                    />
                  )
                }
              ]}
            />
          )}

          {(preview.errors ?? []).length > 0 && (
            <>
              <Alert type="error" showIcon message={`有 ${preview.errors.length} 行无法解析（这些行不会同步，修正文档后下次同步生效）`} />
              <Table rowKey={(_, i) => String(i)} columns={errCols} dataSource={preview.errors} size="small" pagination={false} />
            </>
          )}
          {(preview.skipped ?? []).length > 0 && (
            <Table rowKey={(_, i) => String(i)} columns={errCols} dataSource={preview.skipped} size="small" pagination={false} locale={{ emptyText: "" }} />
          )}

          {budgetMissing && (
            <Alert type="warning" showIcon message="勾选了总预算变动的项目还必须填写调整依据（在预算行的输入框里），或取消勾选总预算" />
          )}
          <Space>
            <Button
              type="primary"
              loading={busy}
              disabled={budgetMissing}
              onClick={onConfirm}
            >
              确认同步
            </Button>
            <Button icon={<ReloadOutlined />} onClick={() => void onPreview()} disabled={busy}>重新读取</Button>
            <Button onClick={reset}>重选文档</Button>
          </Space>
        </Space>
      )}

      {stage === "done" && result && (
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <Alert
            type="success" showIcon
            message="同步完成（每个改动都记录在变更履历里，可在批次历史回滚）"
            action={<Button size="small" onClick={() => { reset(); props.onClose(); }}>完成</Button>}
          />
          <Space size="large" wrap>
            <Statistic title="更新字段" value={result.applied_fields} />
            <Statistic title="跳过（已被改动）" value={result.stale_fields} />
            <Statistic title="新建项目" value={result.created_projects} />
            <Statistic title="新增里程碑" value={result.ms_added} />
            <Statistic title="更新里程碑" value={result.ms_updated} />
            <Statistic title="新增费用" value={result.exp_added} />
          </Space>
          {result.stale_fields > 0 && (
            <Alert
              type="warning" showIcon
              message={`${result.stale_fields} 个字段在预览之后被别人改过，已跳过不覆盖；需要覆盖请重新读取比对`}
            />
          )}
        </Space>
      )}
    </Modal>
  );
}

// UpdateProjectCard 一个项目的字段差异与勾选（预算行高亮 + 依据输入框）。
function UpdateProjectCard(props: {
  up: PmSyncUpdateProject;
  sel: Record<string, boolean>;
  onChange: (sel: Record<string, boolean>) => void;
  note: string;
  onNote: (v: string) => void;
  display: (key: string, v: unknown) => string;
}) {
  const { up, sel, onChange, note, onNote, display } = props;
  const toggle = (key: string, checked: boolean) => onChange({ ...sel, [key]: checked });
  return (
    <div style={{ border: "1px solid #f0f0f0", borderRadius: 8, padding: "8px 12px", marginBottom: 8 }}>
      <Typography.Text strong>{up.code}</Typography.Text>
      <Table
        rowKey="key"
        size="small"
        style={{ marginTop: 4 }}
        pagination={false}
        dataSource={up.fields}
        columns={[
          {
            title: "同步", width: 60,
            render: (_, f) => (
              <Checkbox
                checked={sel[f.key] ?? true}
                onChange={(e) => toggle(f.key, e.target.checked)}
              />
            )
          },
          { title: "字段", dataIndex: "label", width: 140 },
          {
            title: "当前值 → 文档值",
            render: (_, f) => (
              <span>
                <Typography.Text type="secondary">{display(f.key, f.old)}</Typography.Text>
                <span style={{ margin: "0 8px" }}>→</span>
                <Typography.Text strong>{display(f.key, f.new)}</Typography.Text>
              </span>
            )
          }
        ]}
        onRow={(f) => (f.key === "budget_cents" ? { style: { background: "#fffbe6" as const } } : {})}
      />
      {sel.budget_cents && (
        <Space.Compact style={{ marginTop: 8, width: "100%" }}>
          <Input
            placeholder="调整依据（必填，可含审批编号）"
            value={note}
            onChange={(e) => onNote(e.target.value)}
            status={note.trim() ? undefined : "warning"}
          />
          <Tag color="gold" style={{ lineHeight: "30px" }}>预算变动</Tag>
        </Space.Compact>
      )}
    </div>
  );
}
