// 里程碑甘特（/pm/timeline）：vis-timeline，每项目一行，里程碑画计划条（按状态着色）
// + 实际完成点 + 今日线；只读不做拖拽改期；点击条目打开编辑抽屉（权限后端逐接口裁决）。
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { App, Button, Card, Drawer, Select, Space, Tag, Typography } from "antd";
import { Timeline } from "vis-timeline/peer";
import moment from "moment";
import "moment/locale/zh-cn";
import "vis-timeline/styles/vis-timeline-graph2d.css";
import "./gantt.css";
import { MilestoneForm } from "./MilestoneForm";
import { api, put } from "../../api/client";
import { useMe } from "../../api/me";
import { PM_MS_STATUS, PM_STATUS, type PmDict, type PmMilestone, type PmRole } from "../../types/pm";

moment.locale("zh-cn");

interface TimelineGroup {
  id: number;
  code: string;
  name: string;
  dept: string;
  owner_admin_id: number;
  owner_name: string;
  status: string;
  milestone_count: number;
}

interface TimelineItem {
  id: number;
  project_id: number;
  name: string;
  plan_start: string;
  plan_end: string;
  actual_end: string;
  status: string;
  progress: number;
  responsible: string;
  deliverable: string;
}

interface TimelineResp {
  groups: TimelineGroup[];
  items: TimelineItem[];
}

interface VisItem {
  id: string;
  group: number;
  content: string;
  title: string;
  start: Date;
  end?: Date;
  type?: string;
  className?: string;
}

// 里程碑状态 → 条目样式类（gantt.css）
const MS_CLASS: Record<string, string> = {
  todo: "pm-ms-todo", doing: "pm-ms-doing", done: "pm-ms-done", delayed: "pm-ms-delayed"
};

export default function PmTimelinePage() {
  const { message } = App.useApp();
  const nav = useNavigate();
  const me = useMe();
  const [dicts, setDicts] = useState<Record<string, PmDict[]>>({});
  const [admins, setAdmins] = useState<{ id: number; display_name: string; username: string }[]>([]);
  const [filters, setFilters] = useState<{ dept?: string; owner?: number; status?: string; show_cancelled?: boolean }>({});
  const [data, setData] = useState<TimelineResp | null>(null);
  const [editing, setEditing] = useState<{ item: TimelineItem; ms: PmMilestone } | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const tlRef = useRef<Timeline | null>(null);
  const isAdmin = me.pm_role === ("admin" as PmRole);

  const load = useCallback(async () => {
    try {
      const q = new URLSearchParams();
      if (filters.dept) q.set("dept", filters.dept);
      if (filters.owner) q.set("owner", String(filters.owner));
      if (filters.status) q.set("status", filters.status);
      if (filters.show_cancelled) q.set("show_cancelled", "1");
      setData(await api<TimelineResp>(`/pm/timeline?${q.toString()}`));
    } catch (e) {
      message.error((e as Error).message);
    }
  }, [filters]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    api<Record<string, PmDict[]>>("/pm/dicts").then(setDicts).catch(() => undefined);
    if (isAdmin) {
      api<{ items: typeof admins }>("/admins").then((r) => setAdmins(r.items)).catch(() => undefined);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 条目集合（含实际完成点）
  const visItems = useMemo<VisItem[]>(() => {
    if (!data) return [];
    const out: VisItem[] = [];
    for (const it of data.items) {
      const ms = PM_MS_STATUS[it.status as keyof typeof PM_MS_STATUS];
      const end = new Date(it.plan_end + "T00:00:00");
      end.setDate(end.getDate() + 1); // vis 的 end 为排他边界，+1 天让完成日当天入条
      out.push({
        id: `m${it.id}`,
        group: it.project_id,
        content: `${it.name} ${it.progress}%`,
        title: [
          `<b>${it.name}</b>（${ms?.label ?? it.status}，${it.progress}%）`,
          `计划：${it.plan_start} ~ ${it.plan_end}`,
          it.actual_end ? `实际完成：${it.actual_end}` : "",
          it.responsible ? `负责人：${it.responsible}` : "",
          it.deliverable ? `交付物：${it.deliverable}` : ""
        ].filter(Boolean).join("<br>"),
        start: new Date(it.plan_start + "T00:00:00"),
        end,
        className: MS_CLASS[it.status] ?? "pm-ms-todo"
      });
      if (it.actual_end) {
        out.push({
          id: `a${it.id}`,
          group: it.project_id,
          content: "✓",
          title: `「${it.name}」实际完成 ${it.actual_end}`,
          start: new Date(it.actual_end + "T00:00:00"),
          type: "point",
          className: "pm-ms-actual"
        });
      }
    }
    return out;
  }, [data]);

  // 今日线 + 可视窗口（数据范围外各留 30 天）
  const [minDate, maxDate] = useMemo(() => {
    const days: string[] = [];
    for (const it of data?.items ?? []) {
      days.push(it.plan_start, it.plan_end, it.actual_end);
    }
    if (!days.filter(Boolean).length) {
      const now = new Date();
      return [new Date(now.getFullYear(), 0, 1), new Date(now.getFullYear(), 11, 31)];
    }
    const min = days.filter(Boolean).reduce((a, b) => (a < b ? a : b));
    const max = days.filter(Boolean).reduce((a, b) => (a > b ? a : b));
    const lo = new Date(min + "T00:00:00");
    const hi = new Date(max + "T00:00:00");
    lo.setDate(lo.getDate() - 30);
    hi.setDate(hi.getDate() + 30);
    return [lo, hi];
  }, [data]);

  // 建 Timeline（筛选/数据变化即重建——数据量小，重建开销可忽略）
  useEffect(() => {
    if (!containerRef.current || !data) return;
    const groups = data.groups.map((g) => {
        const st = PM_STATUS[g.status as keyof typeof PM_STATUS];
        return {
          id: g.id,
          content:
            `<div class="pm-gantt-group"><b>${g.code}</b> ${g.name}` +
            `<br><small>${st?.label ?? g.status} · ${g.owner_name || "-"} · ${g.milestone_count} 个里程碑</small></div>`
        };
      });
    const items: VisItem[] = visItems;
    const options = {
      moment,
      locales: {
        "zh-cn": {
          current: "当前", time: "时间", Dollar: "元", Week: "周", Month: "月",
          create: "新建", remove: "删除"
        }
      },
      locale: "zh-cn",
      stack: true,
      margin: { item: { horizontal: -2, vertical: 4 } },
      min: minDate,
      max: maxDate,
      zoomable: true,
      editable: false, // 只读：不做拖拽改期（编辑走抽屉）
      orientation: { item: "top" },
      tooltip: { followMouse: true },
      format: { minorLabels: { month: "M月", week: "M月D日", day: "D日" } }
    };
    const tl = new Timeline(containerRef.current, items, groups, options);
    tl.on("click", (props: { item?: string | number }) => {
      const raw = String(props.item ?? "");
      if (!raw.startsWith("m")) return;
      const id = Number(raw.slice(1));
      const it = data.items.find((x) => x.id === id);
      if (!it) return;
      // 编辑权与后端同口径：管理员全权；负责人只改自己负责的项目（viewer 点击给提示）
      const group = data.groups.find((g) => g.id === it.project_id);
      const editable = isAdmin || (me.id > 0 && group?.owner_admin_id === me.id);
      if (!editable) {
        message.info("仅项目管理员或该项目负责人可编辑该里程碑");
        return;
      }
      const ms: PmMilestone = {
        id: it.id, project_id: it.project_id, name: it.name,
        plan_start: it.plan_start, plan_end: it.plan_end,
        actual_end: it.actual_end || null, responsible: it.responsible || null,
        status: it.status as PmMilestone["status"], progress: it.progress,
        deliverable: it.deliverable || null, delay_reason: null, remark: null, sort: 0
      };
      setEditing({ item: it, ms });
    });
    tlRef.current = tl;
    return () => {
      tl.destroy();
      tlRef.current = null;
    };
  }, [data, visItems, minDate, maxDate]);

  const dictOptions = (type: string) =>
    (dicts[type] ?? []).filter((d) => d.active !== 0).map((d) => ({ value: d.value, label: d.label }));

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      <Card
        size="small"
        title="里程碑甘特"
        extra={
          <Space size={[6, 6]} wrap>
            <Tag color="blue">未开始</Tag>
            <Tag color="gold">进行中</Tag>
            <Tag color="green">已完成</Tag>
            <Tag color="red">已延期</Tag>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>✓ 实际完成点 · 点击条目可编辑</Typography.Text>
          </Space>
        }
      >
        <Space wrap size={[8, 8]} style={{ marginBottom: 12 }}>
          <Select
            allowClear
            placeholder="部门"
            style={{ width: 120 }}
            value={filters.dept}
            onChange={(v) => setFilters((f) => ({ ...f, dept: v }))}
            options={dictOptions("dept")}
          />
          <Select
            allowClear
            placeholder="负责人"
            style={{ width: 130 }}
            disabled={!isAdmin}
            value={filters.owner}
            onChange={(v) => setFilters((f) => ({ ...f, owner: v }))}
            options={admins.map((a) => ({ value: a.id, label: a.display_name || a.username }))}
          />
          <Select
            allowClear
            placeholder="状态"
            style={{ width: 100 }}
            value={filters.status}
            onChange={(v) => setFilters((f) => ({ ...f, status: v }))}
            options={Object.entries(PM_STATUS).map(([value, o]) => ({ value, label: o.label }))}
          />
          <Button
            size="small"
            type={filters.show_cancelled ? "primary" : "default"}
            onClick={() => setFilters((f) => ({ ...f, show_cancelled: !f.show_cancelled }))}
          >
            含已取消项目
          </Button>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {data ? `${data.groups.length} 个项目 · ${data.items.length} 个里程碑` : "加载中…"}
          </Typography.Text>
        </Space>
        <div ref={containerRef} className="pm-gantt" />
        {data && data.items.length === 0 && (
          <Typography.Text type="secondary">
            所选范围还没有里程碑——去<a onClick={() => nav("/pm/projects")}>项目台账</a>或详情页添加。
          </Typography.Text>
        )}
      </Card>

      <Drawer
        title={`编辑里程碑 · ${editing?.ms.name ?? ""}`}
        width={460}
        open={editing !== null}
        onClose={() => setEditing(null)}
        destroyOnHidden
        footer={null}
      >
        {editing && (
          <MilestoneFormDrawer
            ms={editing.ms}
            onDone={() => {
              setEditing(null);
              void load();
            }}
          />
        )}
      </Drawer>
    </Space>
  );
}

function MilestoneFormDrawer(props: { ms: PmMilestone; onDone: () => void }) {
  const { message } = App.useApp();
  return (
    <MilestoneForm
      initial={props.ms}
      submitText="保存"
      onSubmit={async (payload) => {
        const r = await put<{ changed: number }>(`/pm/milestones/${props.ms.id}`, payload);
        message.success(r.changed > 0 ? `已保存（${r.changed} 项变更入履历）` : "无变化");
        props.onDone();
      }}
    />
  );
}

