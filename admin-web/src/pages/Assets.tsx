import { useCallback, useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { App, Badge, Button, Cascader, Checkbox, Col, Divider, Drawer, Form, Grid, Input, InputNumber, Modal, Row, Select, Space, Table, Tag, Tree, Typography } from "antd";
import { DownOutlined, DownloadOutlined, PlusOutlined, ScanOutlined, UpOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { api, getToken, post, put, del } from "../api/client";
import { STATUS_COLOR, STATUS_TEXT, type Asset, type AssetDraft, type AssetStatus, type Location } from "../types";
import ScanCamera from "./ScanCamera";

const STATUS_OPTIONS = Object.entries(STATUS_TEXT).map(([value, label]) => ({ value, label }));

function fmtDate(v: string | null): string {
  return v ? v.slice(0, 10) : "";
}

export default function Assets() {
  const { message } = App.useApp();
  const screens = Grid.useBreakpoint();
  const [searchParams] = useSearchParams();
  const [items, setItems] = useState<Asset[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [keyword, setKeyword] = useState("");
  // 支持工作台状态卡带 ?status= 预置筛选跳转（如 /assets?status=repair）
  const [statusFilter, setStatusFilter] = useState<string>(searchParams.get("status") || "");
  const [seqFilter, setSeqFilter] = useState("");
  const [seqFrom, setSeqFrom] = useState("");
  const [seqTo, setSeqTo] = useState("");
  const [sortSeq, setSortSeq] = useState<"" | "seq_asc" | "seq_desc">("");
  const [showScrap, setShowScrap] = useState(false);
  const [advOpen, setAdvOpen] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [loading, setLoading] = useState(false);
  const [scanOpen, setScanOpen] = useState(false);
  const [editing, setEditing] = useState<Asset | null>(null);
  const [creating, setCreating] = useState(false);
  const [locations, setLocations] = useState<Location[]>([]);
  const [locMgrOpen, setLocMgrOpen] = useState(false);

  // 高级筛选生效计数（Badge 提示收起时仍有筛选在跑）
  const advCount = [seqFilter, seqFrom, seqTo, sortSeq, showScrap ? "1" : ""].filter(Boolean).length;

  const onExport = async () => {
    setExporting(true);
    try {
      const qs = new URLSearchParams({ keyword, status: statusFilter });
      const res = await fetch(`/api/admin/assets/export.xlsx?${qs}`, {
        headers: { Authorization: `Bearer ${getToken()}` }
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        throw new Error(body.error || `导出失败（${res.status}）`);
      }
      const blob = await res.blob();
      const fname = `MuTag资产台账_${new Date().toISOString().slice(0, 10)}.xlsx`;
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = fname;
      a.click();
      URL.revokeObjectURL(url);
      message.success("台账已导出（全字段，含当前筛选）");
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setExporting(false);
    }
  };

  const loadLocations = useCallback(async () => {
    try {
      const res = await api<{ items: Location[] }>("/locations");
      setLocations(res.items);
    } catch { /* 位置加载失败不阻断台账 */ }
  }, []);

  useEffect(() => { void loadLocations(); }, [loadLocations]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const qs = new URLSearchParams({
        page: String(page), size: String(size),
        keyword, status: statusFilter,
        seq: seqFilter, seq_from: seqFrom, seq_to: seqTo, sort_seq: sortSeq,
        show_scrap: showScrap ? "1" : ""
      });
      const res = await api<{ total: number; items: Asset[] }>(`/assets?${qs}`);
      setItems(res.items);
      setTotal(res.total);
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [page, size, keyword, statusFilter, seqFilter, seqFrom, seqTo, sortSeq, showScrap]);

  useEffect(() => { void load(); }, [load]);

  const onCreate = async (draft: AssetDraft) => {
    const res = await post<{ tag_id: string }>("/assets", draft);
    message.success(`已创建 ${res.tag_id}`);
    setCreating(false);
    void load();
  };

  const onUpdate = async (tagID: string, draft: AssetDraft) => {
    await put(`/assets/${tagID}`, draft);
    message.success("已保存（变更已写履历）");
    setEditing(null);
    void load();
  };

  // 位置 id → "区域 → 点位"路径（locations 已在本组件加载）
  const locPathOf = (id: number | null): string => {
    if (id == null) return "";
    const leaf = locations.find((l) => l.id === id);
    if (!leaf) return "";
    if (leaf.parent_id != null) {
      const zone = locations.find((l) => l.id === leaf.parent_id);
      return zone ? `${zone.name} → ${leaf.name}` : leaf.name;
    }
    return leaf.name;
  };

  const columns: ColumnsType<Asset> = [
    { title: "序号", dataIndex: "seq", width: 70 },
    { title: "码号", dataIndex: "tag_id", width: 150, render: (v: string) => <code>{v}</code> },
    { title: "名称", dataIndex: "name", ellipsis: true },
    { title: "保管人", dataIndex: "keeper", width: 100, render: (v) => v || "-" },
    {
      title: "安装位置", dataIndex: "location_id", width: 170, ellipsis: true,
      render: (v: number | null, record) => locPathOf(v) || record.location || "-"
    },
    { title: "品牌", dataIndex: "brand", width: 110, render: (v) => v || "-" },
    { title: "数量", dataIndex: "qty", width: 70, render: (v: number) => String(v ?? 1) },
    {
      title: "所属设备", dataIndex: "parent_tag_id", width: 150, ellipsis: true,
      render: (v: string | null) => {
        if (!v) return "-";
        const p = items.find((a) => a.tag_id === v);
        return p ? `${p.name}` : <code>{v}</code>;
      }
    },
    { title: "采购日期", dataIndex: "buy_date", width: 110, render: fmtDate },
    { title: "单位", dataIndex: "unit", width: 70, render: (v) => v || "-" },
    {
      title: "状态", dataIndex: "status", width: 90,
      render: (s: AssetStatus) => <Tag color={STATUS_COLOR[s]}>{STATUS_TEXT[s]}</Tag>
    },
    {
      title: "操作", width: 90,
      render: (_, record) => (
        <a onClick={() => setEditing(record)}>编辑</a>
      )
    }
  ];

  return (
    <div>
      {/* 操作行：导出 / 扫码 / 新建 右置 */}
      <Row justify="end" style={{ marginBottom: 12 }}>
        <Space>
          <Button icon={<DownloadOutlined />} loading={exporting} onClick={onExport}>导出 Excel</Button>
          <Button icon={<ScanOutlined style={{ fontSize: 15 }} />} onClick={() => setScanOpen(true)}>扫码识别</Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
            新建资产
          </Button>
        </Space>
      </Row>

      {/* 常用筛选行：关键词 + 状态 + 更多筛选入口 */}
      <Row gutter={8} style={{ marginBottom: advOpen ? 8 : 12 }}>
        <Col flex="auto">
          <Input.Search
            placeholder="搜名称/码号/保管人/SN"
            allowClear
            onSearch={(v) => { setPage(1); setKeyword(v); }}
          />
        </Col>
        <Col>
          <Select
            placeholder="状态筛选"
            allowClear
            options={STATUS_OPTIONS}
            onChange={(v) => { setPage(1); setStatusFilter(v || ""); }}
            value={statusFilter || undefined}
            style={{ width: 120 }}
          />
        </Col>
        <Col>
          <Badge count={advCount} size="small" offset={[-4, 0]}>
            <Typography.Link onClick={() => setAdvOpen(!advOpen)}>
              {advOpen ? "收起筛选" : "更多筛选"} {advOpen ? <UpOutlined /> : <DownOutlined />}
            </Typography.Link>
          </Badge>
        </Col>
        <Col>
          <Button type="text" size="small" onClick={() => setLocMgrOpen(true)}>位置管理</Button>
        </Col>
      </Row>

      {/* 高级筛选行（条件渲染）：序号 / 序号区间 / 排序 / 已报废 */}
      {advOpen && (
        <Row gutter={8} align="middle" style={{ marginBottom: 12 }}>
          <Col>
            <InputNumber
              placeholder="序号"
              min={1}
              precision={0}
              onChange={(v) => { setPage(1); setSeqFilter(v ? String(v) : ""); }}
              style={{ width: 90 }}
            />
          </Col>
          <Col>
            <Space.Compact>
              <InputNumber
                placeholder="序号从"
                min={1}
                precision={0}
                onChange={(v) => { setPage(1); setSeqFrom(v ? String(v) : ""); }}
                style={{ width: 90 }}
              />
              <Input
                disabled
                style={{ width: 28, textAlign: "center", padding: 0, backgroundColor: "transparent" }}
                placeholder="~"
              />
              <InputNumber
                placeholder="序号至"
                min={1}
                precision={0}
                onChange={(v) => { setPage(1); setSeqTo(v ? String(v) : ""); }}
                style={{ width: 90 }}
              />
            </Space.Compact>
          </Col>
          <Col>
            <Select
              placeholder="按序号排序"
              allowClear
              options={[
                { value: "seq_asc", label: "序号升序" },
                { value: "seq_desc", label: "序号降序" }
              ]}
              onChange={(v) => { setPage(1); setSortSeq((v as "") || ""); }}
              style={{ width: 120 }}
            />
          </Col>
          <Col>
            <Checkbox
              checked={showScrap}
              onChange={(e) => { setPage(1); setShowScrap(e.target.checked); }}
            >
              显示已报废
            </Checkbox>
          </Col>
        </Row>
      )}

      <Table
        rowKey="tag_id"
        columns={screens.md ? columns : columns.filter((c) => !["品牌", "单位", "所属设备", "采购日期"].includes(String(c.title)))}
        dataSource={items}
        loading={loading}
        size="middle"
        scroll={{ x: "max-content" }}
        pagination={{
          current: page, pageSize: size, total, showSizeChanger: true,
          showTotal: (t) => `共 ${t} 条`,
          onChange: (p, s) => { setPage(p); setSize(s); }
        }}
      />

      <AssetFormModal
        open={creating}
        onCancel={() => setCreating(false)}
        onSubmit={onCreate}
        locations={locations}
      />

      <Drawer
        title={`编辑 · ${editing?.tag_id ?? ""}`}
        open={editing !== null}
        width={Math.min(480, window.innerWidth)}
        onClose={() => setEditing(null)}
        destroyOnHidden
      >
        {editing && (
          <AssetForm
            initial={editing}
            locations={locations}
            onSubmit={(draft) => onUpdate(editing.tag_id, draft)}
          />
        )}
      </Drawer>

      <LocationManager
        open={locMgrOpen}
        locations={locations}
        onChanged={loadLocations}
        onClose={() => setLocMgrOpen(false)}
      />

      <ScanCamera
        open={scanOpen}
        onClose={() => setScanOpen(false)}
        onDetected={(tagID) => {
          setKeyword(tagID);
          setPage(1);
          void load();
        }}
      />
    </div>
  );
}

function AssetFormModal(props: {
  open: boolean;
  onCancel: () => void;
  onSubmit: (draft: AssetDraft) => Promise<void>;
  locations: Location[];
}) {
  return (
    <Modal
      title="新建资产（自动配码）"
      open={props.open}
      onCancel={props.onCancel}
      destroyOnHidden
      footer={null}
    >
      <AssetForm onSubmit={props.onSubmit} locations={props.locations} />
    </Modal>
  );
}

function AssetForm(props: {
  initial?: Asset;
  locations: Location[];
  onSubmit: (draft: AssetDraft) => Promise<void>;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);

  // 位置级联选项：一级区域 → 二级点位（location_id 取叶子/区域 id）
  const locOptions = props.locations
    .filter((l) => l.parent_id === null)
    .map((zone) => ({
      value: zone.id,
      label: zone.name,
      children: props.locations
        .filter((s) => s.parent_id === zone.id)
        .map((s) => ({ value: s.id, label: s.name }))
    }));

  const onFinish = async (values: AssetDraft & { price_tmp?: number; locPath?: number[] }) => {
    setLoading(true);
    try {
      const { locPath, ...draft } = values as AssetDraft & { locPath?: number[] };
      const payload: AssetDraft = {
        ...draft,
        location_id: locPath?.length ? locPath[locPath.length - 1] : null
      };
      await props.onSubmit(payload);
      if (!props.initial) form.resetFields();
    } catch (e) {
      message.error((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const init = props.initial;
  // 编辑态反推位置级联路径（location_id → [区域id, 点位id]）
  let initLocPath: number[] | undefined;
  if (init?.location_id != null) {
    const leaf = props.locations.find((l) => l.id === init.location_id);
    if (leaf?.parent_id != null) initLocPath = [leaf.parent_id, leaf.id];
    else initLocPath = [init.location_id];
  }
  return (
    <Form
      form={form}
      layout="vertical"
      onFinish={onFinish}
      initialValues={init ? {
        seq: init.seq ?? undefined,
        name: init.name, category: init.category || undefined,
        model: init.model || undefined, sn: init.sn || undefined,
        buy_date: fmtDate(init.buy_date) || undefined,
        price: init.price ?? undefined, dept_id: init.dept_id || undefined,
        keeper: init.keeper || undefined, location: init.location || undefined,
        status: init.status, unit: init.unit || undefined,
        warranty_end: fmtDate(init.warranty_end) || undefined,
        remark: init.remark || undefined,
        parent_tag_id: init.parent_tag_id || undefined,
        qty: init.qty ?? 1,
        brand: init.brand || undefined,
        keeper_phone: init.keeper_phone || undefined,
        warranty_until: fmtDate(init.warranty_until) || undefined,
        locPath: initLocPath
      } : { status: "in_use", qty: 1 }}
    >
      {/* 表单四段分组（纯布局重构，字段与校验逻辑不变） */}
      <Divider titlePlacement="left" plain style={{ marginTop: 0 }}>基本信息</Divider>
      <Row gutter={12}>
        <Col xs={12}><Form.Item name="seq" label="序号（留空=自动）"><InputNumber min={1} precision={0} placeholder="自动分配" style={{ width: "100%" }} /></Form.Item></Col>
        <Col xs={12}><Form.Item name="name" label="名称" rules={[{ required: true, message: "名称必填" }]}><Input /></Form.Item></Col>
        <Col xs={12}><Form.Item name="keeper" label="保管人"><Input /></Form.Item></Col>
        <Col xs={12}><Form.Item name="keeper_phone" label="保管人电话"><Input /></Form.Item></Col>
        <Col xs={8}><Form.Item name="unit" label="单位"><Input /></Form.Item></Col>
        <Col xs={16}><Form.Item name="buy_date" label="采购日期"><Input placeholder="YYYY-MM-DD" /></Form.Item></Col>
      </Row>

      <Divider titlePlacement="left" plain>财务信息</Divider>
      <Row gutter={12}>
        <Col xs={12}><Form.Item name="brand" label="品牌"><Input /></Form.Item></Col>
        <Col xs={12}><Form.Item name="model" label="型号"><Input /></Form.Item></Col>
        <Col xs={12}><Form.Item name="sn" label="SN"><Input /></Form.Item></Col>
        <Col xs={8}><Form.Item name="price" label="价格"><InputNumber style={{ width: "100%" }} min={0} precision={2} /></Form.Item></Col>
        <Col xs={8}><Form.Item name="qty" label="数量"><InputNumber style={{ width: "100%" }} min={1} precision={0} /></Form.Item></Col>
        <Col xs={8}><Form.Item name="status" label="状态"><Select options={STATUS_OPTIONS} /></Form.Item></Col>
      </Row>

      <Divider titlePlacement="left" plain>归属与位置</Divider>
      <Row gutter={12}>
        <Col xs={24}><Form.Item name="locPath" label="安装位置（区域 → 点位）"><Cascader options={locOptions} placeholder="选择位置" changeOnSelect /></Form.Item></Col>
        <Col xs={24}><Form.Item name="location" label="位置（旧文本）"><Input placeholder="历史自由文本" /></Form.Item></Col>
        <Col xs={24}><Form.Item name="parent_tag_id" label="所属设备码号（部件挂载）"><Input placeholder="如 MT-2026-000026，空=独立资产" /></Form.Item></Col>
      </Row>

      <Divider titlePlacement="left" plain>维保与备注</Divider>
      <Row gutter={12}>
        <Col xs={24}><Form.Item name="warranty_until" label="维保到期"><Input placeholder="YYYY-MM-DD" /></Form.Item></Col>
        <Col xs={24}><Form.Item name="remark" label="备注"><Input.TextArea rows={2} /></Form.Item></Col>
      </Row>
      <Button type="primary" htmlType="submit" block loading={loading}>
        保存
      </Button>
    </Form>
  );
}

// LocationManager 位置两级树管理：添加一级区域 / 区域下添加二级点位 / 删除（有引用时后端拒绝并提示）。
function LocationManager(props: {
  open: boolean;
  locations: Location[];
  onChanged: () => void;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const [newZone, setNewZone] = useState("");
  const [newSpot, setNewSpot] = useState<Record<number, string>>({});

  const addZone = async () => {
    if (!newZone.trim()) return;
    try {
      await post("/locations", { name: newZone.trim() });
      setNewZone("");
      props.onChanged();
      message.success("区域已添加");
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const addSpot = async (parentId: number) => {
    const name = (newSpot[parentId] || "").trim();
    if (!name) return;
    try {
      await post("/locations", { name, parent_id: parentId });
      setNewSpot({ ...newSpot, [parentId]: "" });
      props.onChanged();
      message.success("点位已添加");
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const remove = async (id: number) => {
    try {
      await del(`/locations/${id}`);
      props.onChanged();
      message.success("已删除");
    } catch (e) {
      message.error((e as Error).message);
    }
  };

  const zones = props.locations.filter((l) => l.parent_id === null);
  return (
    <Modal
      title="安装位置管理（区域 → 点位）"
      open={props.open}
      onCancel={props.onClose}
      footer={null}
      width={520}
    >
      <Space.Compact style={{ width: "100%", marginBottom: 16 }}>
        <Input
          placeholder="新增一级区域，如：研发机房"
          value={newZone}
          onChange={(e) => setNewZone(e.target.value)}
          onPressEnter={addZone}
        />
        <Button type="primary" icon={<PlusOutlined />} onClick={addZone}>添加区域</Button>
      </Space.Compact>
      <Tree
        blockNode
        treeData={zones.map((z) => ({
          key: `z${z.id}`,
          title: (
            <span>
              {z.name}
              <a style={{ marginLeft: 8, color: "#ff4d4f" }} onClick={() => remove(z.id)}>删</a>
            </span>
          ),
          children: [
            ...props.locations
              .filter((s) => s.parent_id === z.id)
              .map((s) => ({
                key: `s${s.id}`,
                title: (
                  <span>
                    {s.name}
                    <a style={{ marginLeft: 8, color: "#ff4d4f" }} onClick={() => remove(s.id)}>删</a>
                  </span>
                )
              })),
            {
              key: `n${z.id}`,
              title: (
                <Space.Compact style={{ width: 260 }}>
                  <Input
                    size="small"
                    placeholder="新增二级点位"
                    value={newSpot[z.id] || ""}
                    onChange={(e) => setNewSpot({ ...newSpot, [z.id]: e.target.value })}
                    onPressEnter={() => addSpot(z.id)}
                  />
                  <Button size="small" icon={<PlusOutlined />} onClick={() => addSpot(z.id)} />
                </Space.Compact>
              )
            }
          ]
        }))}
        defaultExpandAll
      />
    </Modal>
  );
}
