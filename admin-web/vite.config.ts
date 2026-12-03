import { readFileSync } from "node:fs";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// 构建时注入仓库根 VERSION（发布规程 V1.0.x 产出）→ 前端 __APP_VERSION__ 显示
// 注意：不能用 import.meta.url（vite 会把 config 打包到 .vite-temp 临时文件，相对路径算错）
const APP_VERSION = readFileSync(`${process.cwd()}/../VERSION`, "utf8").trim();

// dev 代理 /api → 本地 Go 服务；build 产物由 backend/internal/adminui embed
export default defineConfig({
  plugins: [react()],
  define: {
    __APP_VERSION__: JSON.stringify(APP_VERSION)
  },
  server: {
    port: 5180,
    proxy: { "/api": "http://localhost:8090" }
  },
  base: "/admin/",
  build: {
    outDir: "dist"
    // 不做 manualChunks：Univer 的传递依赖若被拆裂（双实例），内部单例状态为 null 会导致渲染 worker 崩溃白屏
  }
});
