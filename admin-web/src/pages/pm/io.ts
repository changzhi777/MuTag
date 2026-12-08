// 项目台账 xlsx 解析（Phase 5 导入）：按表头名读三 sheet（不依赖列顺序），
// 日期走 excelSerialToDateText 的序列号 UTC 数学（cellDates 本地时区会差一天——纪律），
// 金额/进度原样透传（后端统一校验与转码：中文显示名或码值都可）。
import * as XLSX from "xlsx";
import { excelSerialToDateText } from "../../utils/date";

export interface PmParsedWorkbook {
  projects: Record<string, unknown>[];
  milestones: Record<string, unknown>[];
  expenses: Record<string, unknown>[];
}

const PROJ_SHEET = "项目总台账";
const MS_SHEET = "进度跟踪";
const EXP_SHEET = "费用明细";

// 表头行固定在第 3 行（index 2），数据自第 4 行起
const HEADER_ROW = 2;
const DATE_FIELDS = new Set([
  "立项日期", "计划开始", "计划完成", "实际完成日", "支出日期", "实际完成"
]);

export function parsePmWorkbook(buf: ArrayBuffer): PmParsedWorkbook {
  const wb = XLSX.read(buf, { cellDates: false });
  const pick = (sheet: string, fieldMap: Record<string, string>) => {
    const ws = wb.Sheets[sheet];
    if (!ws) throw new Error(`模板缺少「${sheet}」表`);
    const rows = XLSX.utils.sheet_to_json<unknown[]>(ws, { header: 1, defval: "" });
    if (rows.length <= HEADER_ROW) return [];
    const headers = (rows[HEADER_ROW] as unknown[]).map((h) => String(h ?? "").trim());
    // 表头列一次定位（避免逐行 findIndex）；日期字段集合按标签判断
    const cols = Object.entries(fieldMap)
      .map(([label, key]) => ({ key, col: headers.indexOf(label), isDate: DATE_FIELDS.has(label) }))
      .filter((c) => c.col >= 0);
    const out: Record<string, unknown>[] = [];
    for (let i = HEADER_ROW + 1; i < rows.length; i++) {
      const raw = rows[i] as unknown[];
      // 全空行跳过
      if (!raw.some((c) => c !== "" && c != null)) continue;
      const obj: Record<string, unknown> = {};
      for (const { key, col, isDate } of cols) {
        const v = raw[col];
        obj[key] = isDate ? (excelSerialToDateText(v) ?? "") : (v ?? "");
      }
      out.push(obj);
    }
    return out;
  };

  return {
    projects: pick(PROJ_SHEET, {
      "项目编号": "编号", "项目名称": "名称", "所属部门": "所属部门", "项目类型": "项目类型",
      "负责人": "负责人", "优先级": "优先级", "立项日期": "立项日期", "计划开始": "计划开始",
      "计划完成": "计划完成", "实际完成日": "实际完成日", "项目状态": "项目状态",
      "当前阶段": "当前阶段", "进度(%)": "进度", "总预算(¥)": "总预算", "风险等级": "风险等级",
      "主要风险与问题": "主要风险与问题", "下一步行动": "下一步行动", "备注": "备注"
    }),
    milestones: pick(MS_SHEET, {
      "项目编号": "项目编号", "里程碑/阶段": "里程碑", "计划开始": "计划开始", "计划完成": "计划完成",
      "实际完成": "实际完成", "责任人": "责任人", "完成状态": "完成状态", "完成率": "完成率",
      "交付物/成果": "交付物", "延期原因与说明": "延期原因", "备注": "备注"
    }),
    expenses: pick(EXP_SHEET, {
      "支出日期": "支出日期", "项目编号": "项目编号", "费用科目": "费用科目", "费用说明": "费用说明",
      "供应商/收款方": "供应商", "合同/凭证号": "凭证号", "金额(¥)": "金额",
      "支付方式": "支付方式", "发票状态": "发票状态", "经办人": "经办人", "备注": "备注"
    })
  };
}

/** 下载导出 xlsx（带 Bearer 的 fetch → blob）。 */
export async function downloadPmExport(mode: "plain" | "template"): Promise<string> {
  const token = localStorage.getItem("mutag_admin_token") || "";
  const res = await fetch(`/api/admin/pm/export.xlsx?mode=${mode}`, {
    headers: { Authorization: `Bearer ${token}` }
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `导出失败（${res.status}）`);
  }
  const blob = await res.blob();
  const suffix = mode === "template" ? "_母版保真" : "";
  const name = `MuTag项目台账_${new Date().toISOString().slice(0, 10)}${suffix}.xlsx`;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
  return name;
}
