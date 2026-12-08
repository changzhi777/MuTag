// 费用登记/编辑表单（共享）：项目详情 Tab 与全公司费用明细页共用同一表单与载荷构造。
import { useState } from "react";
import { App, Button, DatePicker, Form, Input, InputNumber, Select, Space, Typography } from "antd";
import dayjs from "dayjs";
import { PM_INVOICE, type PmDict, type PmExpense } from "../../types/pm";

const day = (d: dayjs.Dayjs | null | undefined) => (d ? d.format("YYYY-MM-DD") : "");

export function expenseFormInitial(initial?: PmExpense | null): Record<string, unknown> {
  return initial
    ? {
        spent_date: dayjs(initial.spent_date), category: initial.category,
        amount_yuan: initial.amount_cents / 100, description: initial.description ?? undefined,
        vendor: initial.vendor ?? undefined, voucher_no: initial.voucher_no ?? undefined,
        pay_method: initial.pay_method, invoice_status: initial.invoice_status,
        handler: initial.handler ?? undefined, remark: initial.remark ?? undefined
      }
    : { spent_date: dayjs(), invoice_status: "not_invoiced" };
}

export function toExpensePayload(v: Record<string, unknown>): Record<string, unknown> {
  return {
    spent_date: day(v.spent_date as dayjs.Dayjs),
    category: v.category,
    amount_cents: Math.round(Number(v.amount_yuan ?? 0) * 100),
    description: v.description,
    vendor: v.vendor,
    voucher_no: v.voucher_no,
    pay_method: v.pay_method,
    invoice_status: v.invoice_status,
    handler: v.handler,
    remark: v.remark
  };
}

export function ExpenseFormFields(props: {
  dicts: Record<string, PmDict[]>;
  projects?: { value: number; label: string }[];
  initial?: PmExpense | null;
}) {
  const isEdit = props.initial != null;
  return (
    <>
      {props.projects && (
        <Form.Item name="project_id" label="所属项目" rules={[{ required: true, message: "请选择项目" }]}>
          <Select showSearch optionFilterProp="label" options={props.projects} placeholder="选择项目" />
        </Form.Item>
      )}
      <Form.Item name="spent_date" label="支出日期" rules={[{ required: true }]}>
        <DatePicker style={{ width: "100%" }} />
      </Form.Item>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="category" label="费用科目" rules={[{ required: true }]} style={{ minWidth: 150 }}>
          <Select
            options={(props.dicts.expense_category ?? [])
              .filter((d) => d.active !== 0)
              .map((d) => ({ value: d.value, label: d.label }))}
          />
        </Form.Item>
        <Form.Item name="amount_yuan" label="金额（元）" rules={[{ required: true, message: "请输入金额" }]} style={{ minWidth: 150 }}>
          <InputNumber min={0.01} precision={2} style={{ width: "100%" }} />
        </Form.Item>
      </Space>
      <Form.Item name="description" label="说明">
        <Input placeholder="如 服务器采购" />
      </Form.Item>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="vendor" label="供应商" style={{ minWidth: 150 }}>
          <Input />
        </Form.Item>
        <Form.Item name="voucher_no" label="凭证号" style={{ minWidth: 150 }}>
          <Input />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="pay_method" label="支付方式" style={{ minWidth: 130 }}>
          <Select
            options={(props.dicts.pay_method ?? [])
              .filter((d) => d.active !== 0)
              .map((d) => ({ value: d.value, label: d.label }))}
          />
        </Form.Item>
        <Form.Item name="invoice_status" label="发票状态" style={{ minWidth: 130 }}>
          <Select options={Object.entries(PM_INVOICE).map(([value, o]) => ({ value, label: o.label }))} />
        </Form.Item>
        <Form.Item name="handler" label="经办人" style={{ minWidth: 120 }}>
          <Input />
        </Form.Item>
      </Space>
      <Form.Item name="remark" label="备注">
        <Input.TextArea rows={2} />
      </Form.Item>
      <Typography.Text type="secondary" style={{ fontSize: 12, display: "block", marginBottom: 8 }}>
        {isEdit ? "费用所属项目不可变更；金额改动会记入变更履历。" : ""}
      </Typography.Text>
    </>
  );
}

export function ExpenseForm(props: {
  dicts: Record<string, PmDict[]>;
  projects?: { value: number; label: string }[];
  initial?: PmExpense | null;
  submitText?: string;
  onSubmit: (payload: Record<string, unknown>, raw: Record<string, unknown>) => Promise<void>;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const isEdit = props.initial != null;

  const onFinish = async (v: Record<string, unknown>) => {
    setLoading(true);
    try {
      await props.onSubmit(toExpensePayload(v), v);
      form.resetFields();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  return (
    <Form form={form} layout="vertical" onFinish={onFinish} initialValues={expenseFormInitial(props.initial)}>
      <ExpenseFormFields dicts={props.dicts} projects={props.projects} initial={props.initial} />
      <Button type="primary" htmlType="submit" block loading={loading}>
        {props.submitText ?? (isEdit ? "保存" : "登记")}
      </Button>
    </Form>
  );
}
