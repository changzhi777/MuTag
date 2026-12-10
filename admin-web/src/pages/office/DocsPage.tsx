// 文档中心（Collabora WOPI）：上传 docx/pptx/xlsx → 列表 → 在线编辑（iframe 内嵌 Collabora）
// / 下载 / 重命名 / 删除。开关（config.office_docs=false）时本页不挂菜单（App.tsx 控制）。
// 编辑器 URL 来自后端 discovery 代理（扩展名 → urlsrc），WOPISrc 与 access_token 由后端签发。
import { useCallback, useEffect, useState } from "react";
import {
  Alert, App, Button, Empty, Form, Input, Modal, Space, Spin, Table, Tag, Typography, Upload
} from "antd";
import { CloudUploadOutlined, DeleteOutlined, DownloadOutlined, EditOutlined, FileWordOutlined, ReloadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, apiForm, del, post, put } from "../../api/client";
import type { OfficeDoc, OfficeDiscoveryResp, OfficeTokenResp } from "../../types/office";

const EXT_COLOR: Record<string, string> = { docx: "blue", pptx: "orange", xlsx: "green" };
const EXT_ICON = (ext: string) =>
  ext === "docx" ? <FileWordOutlined /> : ext === "pptx" ? <FilePptOutlined /> : <FileExcelOutlined />;
import { FileExcelOutlined, FilePptOutlined } from "@ant-design/icons";

// CollabEditor 编辑弹层：取 token + discovery → iframe 加载 Collabora。
// 关闭时刷新列表（size / updated_at 可能已变）。
function CollabEditor(props: {
  doc: OfficeDoc;
  onClose: () => void;
}) {
  const [src, setSrc] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [token, discovery] = await Promise.all([
          post<OfficeTokenResp>(`/office/docs/${props.doc.id}/token`, {}),
          api<OfficeDiscoveryResp>("/office/discovery")
        ]);
        const urlsrc = discovery.urls[props.doc.ext];
        if (!urlsrc || !alive) {
          setError(`Collabora 未提供 .${props.doc.ext} 的编辑能力`);
          return;
        }
        const sep = urlsrc.includes("?") ? "&" : "?";
        setSrc(
          `${urlsrc}${sep}WOPISrc=${encodeURIComponent(token.wopi_src)}` +
          `&access_token=${encodeURIComponent(token.access_token)}`
        );
      } catch (e) {
        if (alive) setError((e as Error).message);
      }
    })();
    return () => { alive = false; };
  }, [props.doc]);

  return (
    <Modal
      title={`编辑 · ${props.doc.name}`}
      open
      onCancel={props.onClose}
      footer={null}
      width="90vw"
      style={{ top: 24 }}
      destroyOnHidden
    >
      {error ? <Alert type="error" showIcon message={error} /> : null}
      {!src && !error ? <div style={{ textAlign: "center", padding: 60 }}><Spin tip="正在加载 Collabora 编辑器…" /></div> : null}
      {src ? (
        <iframe
          src={src}
          title={`编辑 ${props.doc.name}`}
          style={{ width: "100%", height: "78vh", border: "none" }}
          allow="fullscreen"
        />
      ) : null}
    </Modal>
  );
}

export default function OfficeDocsPage() {
  const { message } = App.useApp();
  const [items, setItems] = useState<OfficeDoc[]>([]);
  const [loading, setLoading] = useState(false);
  const [editing, setEditing] = useState<OfficeDoc | null>(null);
  const [renaming, setRenaming] = useState<OfficeDoc | null>(null);
  const [renameForm] = Form.useForm();

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const r = await api<{ items: OfficeDoc[] }>("/office/docs");
      setItems(r.items);
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [message]);

  useEffect(() => { void load(); }, [load]);

  const uploadFile = (file: File) => {
    const ext = file.name.split(".").pop()?.toLowerCase();
    if (!ext || !["docx", "pptx", "xlsx"].includes(ext)) {
      message.error("仅支持 docx / pptx / xlsx");
      return;
    }
    if (file.size > 50 * 1024 * 1024) {
      message.error("文件超过 50MB 上限");
      return;
    }
    const body = new FormData();
    body.append("file", file);
    apiForm("/office/docs", body)
      .then(() => {
        message.success(`已上传 ${file.name}`);
        void load();
      })
      .catch((e) => message.error((e as Error).message));
  };

  const download = async (doc: OfficeDoc) => {
    try {
      const token = localStorage.getItem("mutag_admin_token") ?? "";
      const resp = await fetch(`/api/admin/office/docs/${doc.id}/download`, {
        headers: { Authorization: `Bearer ${token}` }
      });
      if (!resp.ok) throw new Error(`下载失败（${resp.status}）`);
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = doc.name;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const remove = (doc: OfficeDoc) => {
    Modal.confirm({
      title: `删除「${doc.name}」？`,
      content: "文档文件将被删除，不可恢复。",
      okText: "删除",
      okType: "danger",
      onOk: async () => {
        try {
          await del(`/office/docs/${doc.id}`);
          message.success("已删除");
          void load();
        } catch (e) {
          message.error((e as Error).message);
        }
      }
    });
  };

  const rename = async (doc: OfficeDoc, name: string) => {
    try {
      await put(`/office/docs/${doc.id}`, { name });
      message.success("已重命名");
      setRenaming(null);
      void load();
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const cols: ColumnsType<OfficeDoc> = [
    {
      title: "名称", dataIndex: "name",
      render: (v: string, r) => (
        <Space>
          <span style={{ color: EXT_COLOR[r.ext] === "blue" ? "#2b7cd9" : EXT_COLOR[r.ext] === "orange" ? "#d24726" : "#107c41" }}>
            {EXT_ICON(r.ext)}
          </span>
          <Typography.Text>{v}</Typography.Text>
        </Space>
      )
    },
    { title: "类型", dataIndex: "ext", width: 90, render: (v: string) => <Tag color={EXT_COLOR[v] ?? "default"}>{v.toUpperCase()}</Tag> },
    {
      title: "大小", dataIndex: "size_bytes", width: 110,
      render: (v: number) => (v >= 1 << 20 ? `${(v / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(v / 1024))} KB`)
    },
    { title: "更新时间", dataIndex: "updated_at", width: 170, render: (v: string) => v?.slice(0, 19).replace("T", " ") },
    {
      title: "操作", key: "op", width: 220,
      render: (_, r) => (
        <Space>
          <Button size="small" type="primary" icon={<EditOutlined />} onClick={() => setEditing(r)}>编辑</Button>
          <Button size="small" icon={<DownloadOutlined />} onClick={() => void download(r)}>下载</Button>
          <Button size="small" onClick={() => { setRenaming(r); renameForm.setFieldsValue({ name: r.name }); }}>重命名</Button>
          <Button size="small" danger icon={<DeleteOutlined />} onClick={() => remove(r)} />
        </Space>
      )
    }
  ];

  return (
    <div>
      <Space style={{ marginBottom: 12 }}>
        <Upload
          accept=".docx,.pptx,.xlsx" showUploadList={false} maxCount={1}
          customRequest={({ file }) => uploadFile(file as unknown as File)}
        >
          <Button type="primary" icon={<CloudUploadOutlined />}>上传文档</Button>
        </Upload>
        <Button icon={<ReloadOutlined />} onClick={() => void load()}>刷新</Button>
        <Typography.Text type="secondary">支持 docx / pptx / xlsx，单文件 50MB 以内；点击「编辑」在 Collabora（LibreOffice 网络版）中打开</Typography.Text>
      </Space>
      <Table
        rowKey="id"
        columns={cols}
        dataSource={items}
        loading={loading}
        size="middle"
        pagination={false}
        locale={{ emptyText: <Empty description="还没有文档，上传第一个开始" /> }}
      />
      {editing ? <CollabEditor doc={editing} onClose={() => { setEditing(null); void load(); }} /> : null}
      <Modal
        title="重命名"
        open={renaming !== null}
        onCancel={() => setRenaming(null)}
        onOk={() => {
          if (renaming) void rename(renaming, renameForm.getFieldValue("name"));
        }}
        destroyOnHidden
      >
        <Form form={renameForm} layout="vertical">
          <Form.Item name="name" label="文档名称" rules={[{ required: true, message: "名称必填" }]}>
            <Input />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}
