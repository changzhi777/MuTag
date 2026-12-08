// 管理后台 API client：token 管理 + 统一错误处理
const TOKEN_KEY = "mutag_admin_token";

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || "";
}

export function setToken(t: string): void {
  localStorage.setItem(TOKEN_KEY, t);
}

export function clearToken(): void {
  localStorage.removeItem(TOKEN_KEY);
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/admin${path}`, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${getToken()}`,
      ...(init?.headers || {})
    }
  });
  if (res.status === 401) {
    clearToken();
    window.location.hash = "#/login";
    throw new Error("登录已失效，请重新登录");
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `请求失败（${res.status}）`);
  }
  return res.json();
}

export function post<T>(path: string, body: unknown): Promise<T> {
  return api<T>(path, { method: "POST", body: JSON.stringify(body) });
}

export function put<T>(path: string, body: unknown): Promise<T> {
  return api<T>(path, { method: "PUT", body: JSON.stringify(body) });
}

export function del<T>(path: string): Promise<T> {
  return api<T>(path, { method: "DELETE" });
}

// multipart 上传（工具箱）：不设 Content-Type，浏览器自动带 boundary
export async function apiForm<T>(path: string, form: FormData): Promise<T> {
  const res = await fetch(`/api/admin${path}`, {
    method: "POST",
    headers: { Authorization: `Bearer ${getToken()}` },
    body: form
  });
  if (res.status === 401) {
    clearToken();
    window.location.hash = "#/login";
    throw new Error("登录已失效，请重新登录");
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `请求失败（${res.status}）`);
  }
  return res.json();
}

// multipart 上传且响应为二进制（图片去水印：成功回图片字节，失败回 JSON error——按 Content-Type 区分）
export async function apiFormBlob(path: string, form: FormData): Promise<Blob> {
  const res = await fetch(`/api/admin${path}`, {
    method: "POST",
    headers: { Authorization: `Bearer ${getToken()}` },
    body: form
  });
  if (res.status === 401) {
    clearToken();
    window.location.hash = "#/login";
    throw new Error("登录已失效，请重新登录");
  }
  const ct = res.headers.get("Content-Type") || "";
  if (!res.ok || !ct.startsWith("image/")) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `请求失败（${res.status}）`);
  }
  return res.blob();
}

// 鉴权下载（视频成品）：fetch → blob——result 端点在鉴权之内，<a href> 带不了 Bearer，
// token 也不许进 URL（坑 7.11）
export async function apiDownload(path: string): Promise<Blob> {
  const res = await fetch(`/api/admin${path}`, {
    headers: { Authorization: `Bearer ${getToken()}` }
  });
  if (res.status === 401) {
    clearToken();
    window.location.hash = "#/login";
    throw new Error("登录已失效，请重新登录");
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `下载失败（${res.status}）`);
  }
  return res.blob();
}
