// 全公司费用明细（/pm/expenses）：筛选 + 登记/编辑抽屉（含项目选择）+ 作废。
// 登记权：管理员 / 财务 / 项目负责人——前端按角色隐藏入口，后端逐接口校验。
import { useCallback, useEffect, useState } from "react";
import { App, Button, Card, DatePicker, Drawer, Input, Modal, Select, Space, Table, Tag, Typography } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, del, post, put } from "../../api/client";
import { useMe } from "../../api/me";
import { ExpenseForm } from "./ExpenseForm";
import { fmtMoney, PM_INVOICE, PM_PAY, type PmDict, type PmExpense, type PmProject } from "../../types/pm";

interface ListResp {
  total: number;
  items: PmExpense[];
}

export default function PmExpensesPage() {
  const { message } = App.useApp();
  const me = useMe();
  const [items, setItems] = useState<PmExpense[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [sum, setSum] = useState<number | null>(null);
  const [loading, setLoading] = useState(false);
  const [filters, setFilters] = useState<{
    project_id?: number; category?: string; invoice_status?: string;
    from?: string; to?: string; keyword?: string;
  }>({});
  const [dicts, setDicts] = useState<Record<string, PmDict[]>>({});
  const [projects, setProjects] = useState<{ value: number; label: string }[]>([]);
  const [drawer, setDrawer] = useState<{ open: boolean; editing?: PmExpense | null }>({ open: false });
  const canRegister = me.pm_role !== "viewer";

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const q = new URLSearchParams();
      if (filters.project_id) q.set("project_id", String(filters.project_id));
      if (filters.category) q.set("category", filters.category);
      if (filters.invoice_status) q.set("invoice_status", filters.invoice_status);
      if (filters.from) q.set("from", filters.from);
      if (filters.to) q.set("to", filters.to);
      if (filters.keyword) q.set("keyword", filters.keyword);
      q.set("page", String(page));
      q.set("size", "20");
      const r = await api<ListResp>(`/pm/expenses?${q.toString()}`);
      setItems(r.items);
      setTotal(r.total);
      setSum(r.items.reduce((s, e) => s + e.amount_cents, 0));
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [filters, page]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    api<Record<string, PmDict[]>>("/pm/dicts").then(setDicts).catch(() => undefined);
    api<{ items: PmProject[] }>("/pm/projects?show_cancelled=1&size=0")
      .then((r) =>
        setProjects(r.items.map((p) => ({ value: p.id, label: `${p.code} ${p.name}` })))
      )
      .catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const remove = (e: PmExpense) => {
    Modal.confirm({
      title: `作废这笔费用（¥${fmtMoney(e.amount_cents)}）？`,
      content: "作废后不再计入项目累计支出，记录保留（不物理删除）",
      okText: "作废",
      okType: "danger",
      onOk: async () => {
        try {
          await del(`/pm/expenses/${e.id}`);
          message.success("已作废");
          void load();
        } catch (err) {
          message.error((err as Error).message);
        }
      }
    });
  };

  const cols: ColumnsType<PmExpense> = [
    { title: "支出日期", dataIndex: "spent_date", width: 100 },
    {
      title: "项目", key: "project", width: 200, ellipsis: true,
      render: (_, r) => `${r.project_code ?? ""} ${r.project_name ?? ""}`
    },
    { title: "费用科目", dataIndex: "category", width: 100, render: (v: string) => dicts.expense_category?.find((d) => d.value === v)?.label ?? v },
    { title: "说明", dataIndex: "description", ellipsis: true, render: (v: string | null) => v || "-" },
    { title: "供应商", dataIndex: "vendor", width: 110, ellipsis: true, render: (v: string | null) => v || "-" },
    { title: "凭证号", dataIndex: "voucher_no", width: 100, render: (v: string | null) => v || "-" },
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
    ...(canRegister
      ? [
          {
            title: "操作",
            key: "op",
            width: 100,
            render: (_: unknown, r: PmExpense) => (
              <Space size={4}>
                <a onClick={() => setDrawer({ open: true, editing: r })}>编辑</a>
                <a style={{ color: "#ff4d4f" }} onClick={() => remove(r)}>作废</a>
              </Space>
            )
          } as const
        ]
      : [])
  ];

  return (
    <div>
      <Card size="small" style={{ marginBottom: 16 }}>
        <Space wrap size={[8, 8]}>
          <Select
            showSearch
            allowClear
            optionFilterProp="label"
            placeholder="项目"
            style={{ width: 220 }}
            value={filters.project_id}
            onChange={(v) => {
              setPage(1);
              setFilters((f) => ({ ...f, project_id: v ?? undefined }));
            }}
            options={projects}
          />
          <Select
            allowClear
            placeholder="费用科目"
            style={{ width: 120 }}
            value={filters.category}
            onChange={(v) => {
              setPage(1);
              setFilters((f) => ({ ...f, category: v ?? undefined }));
            }}
            options={(dicts.expense_category ?? []).filter((d) => d.active !== 0).map((d) => ({ value: d.value, label: d.label }))}
          />
          <Select
            allowClear
            placeholder="发票状态"
            style={{ width: 110 }}
            value={filters.invoice_status}
            onChange={(v) => {
              setPage(1);
              setFilters((f) => ({ ...f, invoice_status: v ?? undefined }));
            }}
            options={Object.entries(PM_INVOICE).map(([value, o]) => ({ value, label: o.label }))}
          />
          <DatePicker.RangePicker
            onChange={(dates) => {
              setPage(1);
              setFilters((f) => ({
                ...f,
                from: dates?.[0] ? dates[0].format("YYYY-MM-DD") : undefined,
                to: dates?.[1] ? dates[1].format("YYYY-MM-DD") : undefined
              }));
            }}
          />
          <Input.Search
            allowClear
            placeholder="说明 / 供应商 / 凭证号 / 项目"
            style={{ width: 240 }}
            onSearch={(v) => {
              setPage(1);
              setFilters((f) => ({ ...f, keyword: v || undefined }));
            }}
          />
        </Space>
      </Card>

      <div style={{ marginBottom: 12, display: "flex", justifyContent: "space-between" }}>
        {canRegister ? (
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setDrawer({ open: true, editing: null })}>
            登记费用
          </Button>
        ) : (
          <Typography.Text type="secondary">只读角色：费用登记请找管理员或财务</Typography.Text>
        )}
        <Typography.Text>本页小计：¥{fmtMoney(sum)}</Typography.Text>
      </div>

      <Table
        rowKey="id"
        columns={cols}
        dataSource={items}
        loading={loading}
        size="middle"
        pagination={{ current: page, pageSize: 20, total, showTotal: (t) => `共 ${t} 条`, onChange: setPage }}
      />

      <Drawer
        title={drawer.editing ? "编辑费用" : "登记费用"}
        width={480}
        open={drawer.open}
        onClose={() => setDrawer({ open: false })}
        destroyOnHidden
        footer={null}
      >
        <ExpenseForm
          dicts={dicts}
          projects={drawer.editing ? undefined : projects}
          initial={drawer.editing}
          onSubmit={async (payload, raw) => {
            if (drawer.editing) {
              const r = await put<{ changed: number }>(`/pm/expenses/${drawer.editing.id}`, payload);
              message.success(r.changed > 0 ? `已保存（${r.changed} 项变更入履历）` : "无变化");
            } else {
              await post(`/pm/expenses/${raw.project_id}`, payload);
              message.success("费用已登记");
            }
            setDrawer({ open: false });
            void load();
          }}
        />
      </Drawer>
    </div>
  );
}

