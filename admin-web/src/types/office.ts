// Web 办公集成（Collabora WOPI 文档中心）前端类型。

export interface OfficeDoc {
  id: number;
  name: string;
  ext: string;
  size_bytes: number;
  updated_at: string;
}

export interface OfficeTokenResp {
  access_token: string;
  wopi_src: string;
}

export interface OfficeDiscoveryResp {
  urls: Record<string, string>; // 扩展名 → 编辑器 urlsrc（Collabora /hosting/discovery）
}
