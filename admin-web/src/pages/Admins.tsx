// 管理员管理页（0007 多管理员 + 0009 首登强制设密）：账号列表 / 新增 / 改密码与显示名 / 删除（不能删自己）。
import { useCallback, useEffect, useState } from "react";
import { App, Button, Checkbox, Form, Input, Modal, Select, Space, Table, Tag } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, del, post, put } from "../api/client";
import { PM_ROLE, type PmRole } from "../types/pm";

interface AdminItem {
  id: number;
  username: string;
  display_name: string;
  created_at: string;
  must_set_password?: boolean;
  pm_role?: string;
}

export default function Admins() {
  const { message } = App.useApp();
  const [items, setItems] = useState<AdminItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<AdminItem | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api<{ items: AdminItem[] }>("/admins");
      setItems(res.items);
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  const remove = async (id: number, username: string) => {
    Modal.confirm({
      title: `删除管理员 ${username}？`,
      content: "删除后该账号无法登录（可重新创建）",
      okText: "删除",
      okType: "danger",
      onOk: async () => {
        try {
          await del(`/admins/${id}`);
          message.success("已删除");
          void load();
        } catch (e) {
          message.error((e as Error).message);
        }
      }
    });
  };

  const columns: ColumnsType<AdminItem> = [
    { title: "账号", dataIndex: "username", width: 140, render: (v: string) => <code>{v}</code> },
    { title: "姓名/显示名", dataIndex: "display_name" },
    {
      title: "项目角色", dataIndex: "pm_role", width: 100,
      render: (v: string | undefined) => {
        const role = (PM_ROLE as Record<string, { label: string; color: string }>)[v ?? ""] ?? {
          label: v || "-", color: "default"
        };
        return <Tag color={role.color}>{role.label}</Tag>;
      }
    },
    {
      title: "状态", dataIndex: "must_set_password", width: 120,
      render: (v: boolean | undefined) => v
        ? <Tag color="orange">首登须设密</Tag>
        : <Tag color="green">正常</Tag>
    },
    { title: "创建时间", dataIndex: "created_at", width: 180, render: (v: string) => v?.slice(0, 19).replace("T", " ") || "-" },
    {
      title: "操作", width: 160,
      render: (_, record) => (
        <Space>
          <a onClick={() => setEditing(record)}>改密码/显示名</a>
          <a style={{ color: "#ff4d4f" }} onClick={() => remove(record.id, record.username)}>删除</a>
        </Space>
      )
    }
  ];

  return (
    <div>
      <Space style={{ marginBottom: 16 }}>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
          新增管理员
        </Button>
      </Space>
      <Table
        rowKey="id"
        columns={columns}
        dataSource={items}
        loading={loading}
        size="middle"
        pagination={false}
      />

      <Modal
        title="新增管理员"
        open={creating}
        onCancel={() => setCreating(false)}
        destroyOnHidden
        footer={null}
      >
        <AdminForm
          onSubmit={async (draft) => {
            const payload = { ...draft };
            if (!payload.pm_role) delete payload.pm_role;
            await post("/admins", payload);
            message.success(draft.must_set_password ? "已创建（临时密码，首次登录须自设密码）" : "管理员已创建");
            setCreating(false);
            void load();
          }}
        />
      </Modal>

      <Modal
        title={`编辑账号 · ${editing?.username ?? ""}`}
        open={editing !== null}
        onCancel={() => setEditing(null)}
        destroyOnHidden
        footer={null}
      >
        {editing && (
          <AdminForm
            initial={editing}
            submitText="保存"
            onSubmit={async (draft) => {
              const payload = { ...draft };
              if (!payload.pm_role) delete payload.pm_role;
              await put(`/admins/${editing.id}`, payload);
              message.success("已保存");
              setEditing(null);
              void load();
            }}
          />
        )}
      </Modal>
    </div>
  );
}

function AdminForm(props: {
  initial?: AdminItem;
  submitText?: string;
  onSubmit: (draft: {
    username: string; password: string; display_name: string;
    must_set_password?: boolean; pm_role?: string;
  }) => Promise<void>;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const [mustSet, setMustSet] = useState(false);
  const isEdit = props.initial != null;

  const onFinish = async (values: {
    username: string; password: string; display_name: string;
    must_set_password?: boolean; pm_role?: string;
  }) => {
    setLoading(true);
    try {
      const payload = isEdit
        ? { username: values.username, password: values.password, display_name: values.display_name, pm_role: values.pm_role }
        : { ...values, must_set_password: mustSet };
      await props.onSubmit(payload);
      form.resetFields();
      setMustSet(false);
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
        props.initial
          ? {
              username: props.initial.username, display_name: props.initial.display_name,
              pm_role: props.initial.pm_role || "admin"
            }
          : { pm_role: "admin" }
      }
    >
      <Form.Item name="username" label="账号">
        <Input disabled={isEdit} placeholder="登录账号（如 zc）" />
      </Form.Item>
      <Form.Item
        name="password"
        label={isEdit ? "新密码（留空=不改）" : mustSet ? "临时密码（对方首登须自设新密码）" : "密码"}
        rules={isEdit ? [] : [{ required: true, message: "请输入密码" }]}
      >
        <Input.Password placeholder="至少 6 位" />
      </Form.Item>
      <Form.Item name="display_name" label="姓名/显示名">
        <Input placeholder="如 张晨（履历入库显示用）" />
      </Form.Item>
      <Form.Item
        name="pm_role"
        label="项目角色"
        extra="管理员=项目全权 · 负责人=只改自己负责的项目 · 财务=管全部费用 · 只读=仅查看"
      >
        <Select
          options={Object.entries(PM_ROLE).map(([value, o]) => ({ value: value as PmRole, label: o.label }))}
        />
      </Form.Item>
      {!isEdit && (
        <Form.Item style={{ marginBottom: 16 }}>
          <Checkbox checked={mustSet} onChange={(e) => setMustSet(e.target.checked)}>
            首次登录须自设密码（临时密码仅用于首登验证）
          </Checkbox>
        </Form.Item>
      )}
      <Button type="primary" htmlType="submit" block loading={loading}>
        {props.submitText || "创建"}
      </Button>
    </Form>
  );
}
