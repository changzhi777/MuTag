import React from "react";
import ReactDOM from "react-dom/client";
import { HashRouter } from "react-router";
import { App as AntdApp, ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import App from "./App";
import { MeProvider } from "./api/me";
import "./print.css";

// 五层包裹：ConfigProvider(主题/zhCN) → AntdApp(useApp 实例) → HashRouter → MeProvider(项目角色) → App
// antd 6 × React 19 静态 message 静默，全部提示必须经 App.useApp()（build.sh 有防回归闸门）
ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ConfigProvider
      locale={zhCN}
      theme={{
        token: { colorPrimary: "#0D9488", colorBgLayout: "#F5F7FA" },
        components: {
          Layout: { siderBg: "#ffffff" },
          Menu: { itemSelectedBg: "#E6F5F3", itemSelectedColor: "#0D9488" }
        }
      }}
    >
      <AntdApp>
        <HashRouter>
          <MeProvider>
            <App />
          </MeProvider>
        </HashRouter>
      </AntdApp>
    </ConfigProvider>
  </React.StrictMode>
);
