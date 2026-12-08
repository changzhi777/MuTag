// 里程碑新建/编辑表单（共享）：项目详情 Tab 与甘特页条目点击编辑共用。
import { useState } from "react";
import { App, Button, DatePicker, Form, Input, InputNumber, Select, Space } from "antd";
import dayjs from "dayjs";
import { PM_MS_STATUS, type PmMilestone, type PmMsStatus } from "../../types/pm";

const day = (d: dayjs.Dayjs | null | undefined) => (d ? d.format("YYYY-MM-DD") : "");

export function MilestoneForm(props: {
  initial?: PmMilestone | null;
  submitText?: string;
  onSubmit: (payload: Record<string, unknown>) => Promise<void>;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const isEdit = props.initial != null;
  const status = Form.useWatch("status", form);

  const onFinish = async (v: {
    name: string; plan_start: dayjs.Dayjs; plan_end: dayjs.Dayjs; actual_end?: dayjs.Dayjs | null;
    responsible?: string; status: PmMsStatus; progress: number; deliverable?: string;
    delay_reason?: string; remark?: string; sort?: number;
  }) => {
    setLoading(true);
    try {
      await props.onSubmit({
        name: v.name,
        plan_start: day(v.plan_start),
        plan_end: day(v.plan_end),
        actual_end: day(v.actual_end),
        responsible: v.responsible,
        status: v.status,
        progress: v.progress ?? 0,
        deliverable: v.deliverable,
        delay_reason: v.delay_reason,
        remark: v.remark,
        sort: v.sort ?? 0
      });
      form.resetFields();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  return (
    <Form
      form={form}
      layout="vertical"
      onFinish={onFinish}
      initialValues={
        isEdit
          ? {
              name: props.initial!.name, plan_start: dayjs(props.initial!.plan_start),
              plan_end: dayjs(props.initial!.plan_end),
              actual_end: props.initial!.actual_end ? dayjs(props.initial!.actual_end) : null,
              responsible: props.initial!.responsible ?? undefined, status: props.initial!.status,
              progress: props.initial!.progress, deliverable: props.initial!.deliverable ?? undefined,
              delay_reason: props.initial!.delay_reason ?? undefined, remark: props.initial!.remark ?? undefined,
              sort: props.initial!.sort
            }
          : { status: "todo" as PmMsStatus, progress: 0, plan_start: dayjs(), sort: 0 }
      }
    >
      <Form.Item name="name" label="名称" rules={[{ required: true, message: "请输入里程碑名称" }]}>
        <Input placeholder="如 需求确认 / 上线验收" />
      </Form.Item>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="plan_start" label="计划开始" rules={[{ required: true }]}>
          <DatePicker />
        </Form.Item>
        <Form.Item name="plan_end" label="计划完成" rules={[{ required: true }]}>
          <DatePicker />
        </Form.Item>
        <Form.Item name="actual_end" label="实际完成" extra={status !== "done" ? "（仅已完成状态生效）" : undefined}>
          <DatePicker disabled={status !== "done"} />
        </Form.Item>
      </Space>
      <Space size="middle" style={{ display: "flex" }}>
        <Form.Item name="status" label="状态" style={{ minWidth: 120 }}>
          <Select options={Object.entries(PM_MS_STATUS).map(([value, o]) => ({ value, label: o.label }))} />
        </Form.Item>
        <Form.Item name="progress" label="进度 %">
          <InputNumber min={0} max={100} style={{ width: 100 }} />
        </Form.Item>
        <Form.Item name="responsible" label="负责人">
          <Input style={{ width: 120 }} />
        </Form.Item>
        <Form.Item name="sort" label="排序">
          <InputNumber style={{ width: 80 }} />
        </Form.Item>
      </Space>
      <Form.Item name="deliverable" label="交付物">
        <Input placeholder="如 需求说明书" />
      </Form.Item>
      <Form.Item name="delay_reason" label="延期原因">
        <Input />
      </Form.Item>
      <Form.Item name="remark" label="备注">
        <Input.TextArea rows={2} />
      </Form.Item>
      <Button type="primary" htmlType="submit" block loading={loading}>
        {props.submitText ?? (isEdit ? "保存" : "创建")}
      </Button>
    </Form>
  );
}
