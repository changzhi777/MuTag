import { Navigate, Outlet, Route, Routes, useLocation, useNavigate } from "react-router";
import { Avatar, Dropdown, Grid, Layout, Menu, Space, Spin, Typography } from "antd";
import { lazy, Suspense, useEffect, useState } from "react";
import {
  AppstoreOutlined, ClearOutlined, DashboardOutlined, EditOutlined, HighlightOutlined, LogoutOutlined,
  MenuOutlined, MoneyCollectOutlined, PrinterOutlined, QrcodeOutlined, ScissorOutlined, SettingOutlined,
  SwapOutlined, TableOutlined, TagOutlined, TeamOutlined, ToolOutlined, UploadOutlined, UserOutlined,
  ProjectOutlined, AccountBookOutlined, NodeIndexOutlined, FileTextOutlined
} from "@ant-design/icons";
import { api, clearToken, getToken } from "./api/client";
import { useMe } from "./api/me";
import Login from "./pages/Login";
import SetPassword from "./pages/SetPassword";
import Assets from "./pages/Assets";
import Codes from "./pages/Codes";
import Dashboard from "./pages/Dashboard";
import Finance from "./pages/Finance";
import ImportPage from "./pages/ImportPage";
import PrintPage from "./pages/PrintPage";
import CleanupPage from "./pages/CleanupPage";
import Admins from "./pages/Admins";
import WatermarkPage from "./pages/WatermarkPage";

// GridEdit 用 Univer（全家桶体量大），项目管理三页带 recharts——都是路由级懒加载，主包不增长
const GridEdit = lazy(() => import("./pages/GridEdit"));
const PmDashboard = lazy(() => import("./pages/pm/Dashboard"));
const PmProjects = lazy(() => import("./pages/pm/Projects"));
const PmProjectDetail = lazy(() => import("./pages/pm/ProjectDetail"));
const PmExpenses = lazy(() => import("./pages/pm/Expenses"));
const PmTimeline = lazy(() => import("./pages/pm/Timeline"));
const OfficeDocs = lazy(() => import("./pages/office/DocsPage"));

const PM_FALLBACK = (
  <div style={{ padding: 40, textAlign: "center" }}>
    <Spin size="large" />
  </div>
);

const { Sider, Content, Header } = Layout;

// 功能域分组导航（ui-relayout 方案）：submenu 只改菜单形态不改路由。
// 0010 项目管理组：看板/台账/费用全员可见（viewer 只读），甘特（/pm/timeline）Phase 4 接入；
// 系统组仅项目管理员可见（账号管理后端已限定管理员）。
// 工具箱组（规划 .claude/plan/toolbox-watermark.md）：本机外接工具容器，未装工具环境呈不可用态；
// 图标：@ant-design/icons v6 无 ToolboxOutlined（风险 7.14 实锤）→ fallback 剪刀。
function menuItemsFor(role: string, officeDocs = false) {
  const base = [
    { key: "dashboard", icon: <DashboardOutlined />, label: "工作台" },
    {
      key: "grp-pm", icon: <ProjectOutlined />, label: "项目管理",
      children: [
        { key: "pm/dashboard", icon: <DashboardOutlined />, label: "项目看板" },
        { key: "pm/projects", icon: <TableOutlined />, label: "项目台账" },
        { key: "pm/expenses", icon: <AccountBookOutlined />, label: "费用明细" },
        { key: "pm/timeline", icon: <NodeIndexOutlined />, label: "里程碑甘特" },
        ...(officeDocs ? [{ key: "office/docs", icon: <FileTextOutlined />, label: "文档中心" }] : [])
      ]
    },
    {
      key: "grp-assets", icon: <AppstoreOutlined />, label: "资产管理",
      children: [
        { key: "assets", icon: <TableOutlined />, label: "资产台账" },
        { key: "grid", icon: <EditOutlined />, label: "表格编辑" }
      ]
    },
    {
      key: "grp-codes", icon: <QrcodeOutlined />, label: "活码中心",
      children: [
        { key: "codes", icon: <TagOutlined />, label: "码管理" },
        { key: "print", icon: <PrinterOutlined />, label: "打印工场" }
      ]
    },
    {
      key: "grp-data", icon: <SwapOutlined />, label: "数据进出",
      children: [
        { key: "import", icon: <UploadOutlined />, label: "批量导入" },
        { key: "finance", icon: <MoneyCollectOutlined />, label: "财务对接" }
      ]
    },
    {
      key: "grp-maint", icon: <ToolOutlined />, label: "数据维护",
      children: [{ key: "cleanup", icon: <ClearOutlined />, label: "重复清理" }]
    },
    {
      key: "grp-tools", icon: <ScissorOutlined />, label: "工具箱",
      children: [{ key: "watermark", icon: <HighlightOutlined />, label: "去水印" }]
    }
  ];
  if (role === "admin") {
    base.push({
      key: "grp-sys", icon: <SettingOutlined />, label: "系统",
      children: [{ key: "admins", icon: <TeamOutlined />, label: "管理员" }]
    });
  }
  return base;
}

// 当前路径 → 菜单叶子 key（"/" 即工作台；台账正式路径 /assets）
function leafKeyOf(pathname: string): string {
  if (pathname === "/") return "dashboard";
  return pathname.slice(1);
}

// 当前路径 → Header 标题（菜单树里找叶子 label；项目详情 / 菜单外路径给专名）
function pageTitleOf(pathname: string): string {
  const key = leafKeyOf(pathname);
  if (key === "dashboard") return "工作台";
  if (key.startsWith("pm/projects/")) return "项目详情";
  if (key === "office/docs") return "文档中心";
  for (const grp of menuItemsFor("admin")) {
    const leaf = grp.children?.find((c) => c.key === key);
    if (leaf) return leaf.label;
  }
  return "";
}

function Shell() {
  const nav = useNavigate();
  const loc = useLocation();
  const screens = Grid.useBreakpoint();
  const me = useMe();
  const [collapsed, setCollapsed] = useState(false);
  const [officeDocs, setOfficeDocs] = useState(false);
  const selected = [leafKeyOf(loc.pathname)];
  const menuItems = menuItemsFor(me.pm_role, officeDocs);
  useEffect(() => {
    api<{ office_docs: boolean }>("/config").then((r) => setOfficeDocs(!!r.office_docs)).catch(() => undefined);
  }, []);
  const adminName = me.display_name || "管理员";

  return (
    <Layout style={{ minHeight: "100vh" }}>
      <Sider
        theme="light"
        width={200}
        collapsible
        collapsed={collapsed}
        onCollapse={setCollapsed}
        breakpoint="lg"
        collapsedWidth={screens.lg ? 80 : 0}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "16px 16px 8px", overflow: "hidden" }}>
          <img src="/logo.png" alt="青沐" style={{ width: 28, height: 28, flexShrink: 0 }} />
          {!collapsed && (
            <div>
              <div style={{ fontWeight: 600, fontSize: 15, color: "#0f172a", lineHeight: 1.2 }}>青沐码</div>
              <div style={{ fontSize: 11, color: "#94a3b8" }}>资产活码管理</div>
            </div>
          )}
        </div>
        <Menu
          mode="inline"
          selectedKeys={selected}
          defaultOpenKeys={["grp-pm", "grp-assets"]}
          onClick={({ key }) => nav(key === "dashboard" ? "/" : `/${key}`)}
          items={menuItems}
        />
        <div style={{ color: "#cbd5e1", padding: "12px 24px", fontSize: 12, position: "absolute", bottom: 16 }}>
          {__APP_VERSION__}
        </div>
      </Sider>
      <Layout>
        <Header
          style={{
            background: "#fff", display: "flex", justifyContent: "space-between", alignItems: "center",
            paddingInline: 16, borderBottom: "1px solid #f0f0f0"
          }}
        >
          <Space size="middle">
            {!screens.lg && <MenuOutlined style={{ fontSize: 16 }} onClick={() => setCollapsed(false)} />}
            <Typography.Text strong>{pageTitleOf(loc.pathname)}</Typography.Text>
          </Space>
          <Dropdown
            menu={{
              items: [{ key: "logout", icon: <LogoutOutlined />, label: "退出登录" }],
              onClick: () => {
                clearToken();
                nav("/login");
              }
            }}
          >
            <Space style={{ cursor: "pointer" }} size={8}>
              <Avatar size="small" icon={<UserOutlined />} />
              <span>{adminName}</span>
            </Space>
          </Dropdown>
        </Header>
        <Content style={{ padding: screens.lg ? 24 : 16, background: "#F5F7FA" }}>
          <Outlet />
        </Content>
      </Layout>
    </Layout>
  );
}

function RequireAuth() {
  // 后端未启用鉴权（open 形态）时 token 为空也放行；已启用则必须有 token
  const open = sessionStorage.getItem("mutag_auth_open") === "1";
  if (!getToken() && !open) return <Navigate to="/login" replace />;
  // 0009 首登强制设密：临时密码登录后标记在 → 无论访问什么都渲染设密页，设完才放行
  if (sessionStorage.getItem("mutag_must_set_password") === "1") return <SetPassword />;
  return <Shell />;
}

export default function App() {
  useEffect(() => {
    document.title = "青沐码 · 资产活码管理";
  }, []);
  return (
    <Routes>
        <Route path="/login" element={<Login />} />
        <Route element={<RequireAuth />}>
        {/* "/" = 工作台 Dashboard；台账正式路径 /assets（旧 /stats 书签重定向工作台） */}
        <Route path="/" element={<Dashboard />} />
        <Route path="/assets" element={<Assets />} />
        <Route path="/stats" element={<Navigate to="/" replace />} />
        {/* 0010 项目管理：路由级懒加载（recharts 只在看板 chunk） */}
        <Route path="/pm/dashboard" element={<Suspense fallback={PM_FALLBACK}><PmDashboard /></Suspense>} />
        <Route path="/pm/projects" element={<Suspense fallback={PM_FALLBACK}><PmProjects /></Suspense>} />
        <Route path="/pm/projects/:id" element={<Suspense fallback={PM_FALLBACK}><PmProjectDetail /></Suspense>} />
        <Route path="/pm/expenses" element={<Suspense fallback={PM_FALLBACK}><PmExpenses /></Suspense>} />
        <Route path="/pm/timeline" element={<Suspense fallback={PM_FALLBACK}><PmTimeline /></Suspense>} />
        {/* Web 办公集成（Collabora）：后端 config.office_docs 开关控制菜单与本路由 */}
        <Route path="/office/docs" element={<Suspense fallback={PM_FALLBACK}><OfficeDocs /></Suspense>} />
        <Route path="/codes" element={<Codes />} />
        <Route path="/print" element={<PrintPage />} />
        <Route path="/import" element={<ImportPage />} />
        <Route path="/grid" element={<Suspense fallback={<div style={{ padding: 40, textAlign: "center" }}><Spin size="large" /></div>}><GridEdit /></Suspense>} />
        <Route path="/finance" element={<Finance />} />
        <Route path="/cleanup" element={<CleanupPage />} />
        <Route path="/watermark" element={<WatermarkPage />} />
        <Route path="/admins" element={<Admins />} />
      </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
