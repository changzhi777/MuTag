// 当前登录账号（/api/admin/me）的 React 上下文：显示名 + 项目角色。
// 前端只做展示层隐藏（按钮/菜单），真正的权限由后端逐接口校验。
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { useLocation } from "react-router";
import { api, getToken } from "./client";
import type { PmRole } from "../types/pm";

export interface Me {
  id: number;
  username: string;
  display_name: string;
  pm_role: PmRole;
}

const MeCtx = createContext<Me | null>(null);

export function MeProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me | null>(null);
  const loc = useLocation();
  // 登录后/切页时重取（角色改动即时生效；登录页无 token 时不发请求）
  useEffect(() => {
    const hasAuth = !!getToken() || sessionStorage.getItem("mutag_auth_open") === "1";
    if (!hasAuth) {
      setMe(null);
      return;
    }
    let alive = true;
    api<Me>("/me")
      .then((m) => {
        if (!alive) return;
        setMe(m);
        if (m.display_name) sessionStorage.setItem("mutag_admin_name", m.display_name);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [loc.pathname]);
  return <MeCtx.Provider value={me}>{children}</MeCtx.Provider>;
}

/** 当前账号（未取到前视为管理员——避免闪藏按钮；真正的权限由后端裁决）。 */
export function useMe(): Me {
  return useContext(MeCtx) ?? { id: 0, username: "", display_name: "管理员", pm_role: "admin" };
}
