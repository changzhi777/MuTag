[根目录](../CLAUDE.md) > **backend**

# backend · MuTag 活码服务 — 模块文档

> 更新：2026-11-18（init-architect V1.16 首建）｜ Go 1.26 + Gin + SQLite（modernc）/ Supabase PG17 双形态
> 根上下文：[../CLAUDE.md](../CLAUDE.md) · 唯一事实来源：[../MuTag-项目设计方案.md](../MuTag-项目设计方案.md)

---

## 变更记录 (Changelog)

| 日期 | 版本 | 变更内容 |
|------|------|----------|
| 2026-11-16 | — | M1 骨架（活码 302 + H5 + 四表自迁移）→ M4 财务三表与两段式导入 → M2 员工端登录/快捷操作；V1.7 PG 方言准备 → V1.8 pgx 激活 + cmd/migrate → V1.9 Supabase 真 PG 全套 e2e 实证（rebind 驱动/simple protocol/RETURNING） |
| 2026-11-17 | — | V1.11 扫码统计 `/tags/scan-stats` → V1.12 `/api/admin/config` 下发 BASE_URL → V1.14 服务端 QR 端点 `/qr/:urlCode` 上线（skip2/go-qrcode，106 容器实证 + 公网 200 实测；go.sum 欠账清偿）→ V1.15 cleanup 域（0004 迁移 + scan/execute/restore 三步流）+ dedupe 导入去重（precheck/dedup 默认 true） |
| 2026-11-18 | V1.0 | 🆕 本模块 CLAUDE.md 首建（init-architect V1.16）：接口全景 / 双形态存储 / 21 测试函数清点入档；qr-logo（`internal/qr` withLogo 升级）登记为待办未实施 |
| 2026-11-23 | V1.18 | scanChannel 扩 **app 渠道**（`resolve.go`：UA 嗅探 `QingMuApp`——mobile APK WebView 后缀标识；微信 MicroMessenger 优先，TestScanChannel 补 app/双标识两断言，全量回归绿）。qr-logo 待办已于 V1.17 全落地（FAQ 第 5 条同步修正） |
| 2026-11-24 | V1.18 | **0005 迁移修复 APK 扫码静默丢失**：双方言 scan_logs.channel CHECK 白名单 ('weapp','h5','gun') 拒 'app' → 分流器 Insert 被 `_ =` 吞错，部署当日起 APK 扫码全丢；resolve.go Insert 失败改 log.Printf 留痕；106 scp 单文件部署 + 容器启动自动迁移，psql 终验 channel=app 落库 ✓。教训：**渠道枚举代码与 DB CHECK 分离，加渠道必须同步 0005 类迁移** |
| 2026-11-24 | V1.19 | **资产模型增强（0006）+ 多管理员（0007）**：assets 扩列（parent_tag_id/qty/brand/keeper_phone/warranty_until/lat/lng/located_at）+ locations 两级树表 + /api/admin/locations CRUD（删引用校验/三级 400）；H5 详情展示所有信息（位置路径/所属设备/部件清单×qty）；0007 admins 表 + 登录双轨（username→admins / 空→ADMIN_PASSWORD）+ token 带用户名（exp.username.sig）+ ADMIN_SEED 播种（106 播 zc:张晨）；履历 Actor 换真实账号；e2e TestE2EAssetHierarchy；双方言生产迁移完成 |
| 2026-12-08 | V1.21 | **0010 项目管理模块**：双方言迁移（admins.pm_role + pm_projects/milestones/expenses/events/snapshots/dicts/import_batches 七表，枚举零 CHECK）+ 四角色权限矩阵（adminAuth 每请求读库取角色、删号即 token 失效、GET /me 带角色与 id）+ `/api/admin/pm/*` 全套（项目 CRUD 编号事务取号 / 里程碑 / 费用 / 字典 / 字段级履历同事务 / 看板 pmCompute as_of 口径 KPI×8+分布+趋势+九条预警 / 快照懒补+手动 / 甘特 timeline / 导出 plain+母版保真 pmtemplate embed 原模板 / 导入三段式 preview-confirm-rollback）；e2e 新增七函数+变异 63 全灭；测试驱动修复：管理员列表 NULL 扫描 500、导入事务单连接死锁（读取必须提升到事务外）、母版公式先读后写 |
| 2026-12-08 | — | **工具箱 toolbox 域**（规划 `.claude/plan/toolbox-watermark.md`）：新包 `internal/toolbox`（Probe 存在性探测 / BuildMaskPNG 蒙版 / imagejob exec IOPaint / videojob 内存 Registry 单飞行 / sweeper 24h 清扫，**零新依赖**）+ `/api/admin/toolbox/*` 七端点（status 双 false 降级 / image/remove 同步二进制 / video jobs 五件套）+ `TOOLBOX_*` 9 项 env；**首个 multipart 端点**（http.MaxBytesReader 硬限 + PNG magic 复核）；子进程统一 Setpgid 进程组 + `cmd.Cancel` 组杀 + `WaitDelay` 兜底（CombinedOutput 等孤儿 EOF 会挂）；e2e TestE2EToolboxImage（3.2s 真跑）/ TestE2EToolboxVideo（20s @ MPS 真跑；工具缺失或仓库不可写 skip） |
| 2026-12-09 | — | **腾讯文档同步（internal/tdoc + pm_sync，讨论稿 §14）**：新包 `internal/tdoc`（28 单测，纯标准库零依赖）：refresh token 换 access + 提前 5 分钟缓存、Access-Token/Client-Id/Open-Id 三件套、限频退避（429/400007，1s/2s/3s×3 次）、37019 token 失效刷新重试一次、七类错误（未配置/不可达/授权/无权限/限频/不存在/结构不符 + APIError）+ UserMessage（指引+接口原始原因）；**CheckRedirect 一律 ErrUseLastResponse**（标准库跨主机重定向不剥自定义 Access-Token 头——测试揪出的泄密隐患）；ParseLink（/sheet/ /aio/ /desktop 深链/裸 ID）、Meta/ConvertID/Sheets、v3 单元格类型优先级归一、v2 字符串原样、ReadSheet 分块 ≤1 万格/≤200 行补行列；`pm_sync_plan.go`（项目 17 字段逐字段 diff、里程碑编号+名称含作废匹配、费用组合键计数补差额只增）+ `pm_sync.go`（GET `/pm/sync/status`、POST `/pm/sync/preview`、POST `/pm/sync/batches/:batchID/confirm` + kind=tdoc_sync 批次；乐观守卫、预算依据闸门、include_details）；**解码器严格化共用**：decodePercent/decodeAmount 非数值文本报错（支持 %/¥/千分位）、decodeDay 序列号↔YYYY-MM-DD；行插入公共件 pmInsertProjectRow/MilestoneRow/ExpenseRow（导入同步共用）；回滚扩展（同步批次恢复仍等于同步值的字段+履历）；pm_import_batches 补 kind 字段双侧守卫；`TDOC_*` 5 项 env（三项凭证齐备才启用）；e2e 同步八函数 + **变异 10/10 全灭**；未配凭证 = 入口禁用 400「未配置」（设计行为，非缺陷） |

---

## 模块职责

MuTag 全部服务端逻辑的唯一载体：活码 302 分流（码不变内容改）、H5 只读详情 SSR、小程序/管理后台 JSON API、服务端 QR 码图渲染、SQLite/PG 双形态存储与方言迁移、进程内 TTL 缓存与 IP 令牌桶限流。管理后台 SPA 构建产物经 `internal/adminui` embed 进单二进制。

## 入口与启动

| 入口 | 说明 |
|------|------|
| `cmd/server/main.go` | 主服务：config.Load → OpenSQLite/OpenPostgres（`DATABASE_URL` 有值切 PG）→ `db.Migrate` 启动即幂等迁移 → `api.NewRouter` → :8080，SIGTERM 10s 优雅退出 |
| `cmd/migrate/main.go` | 独立迁移执行器（部署期先迁移再起服务；双方言版本线） |
| `scripts/seed/main.go` | 一物一码导入（消费 `scripts/seed/data.json`，由 `scripts/xlsx_to_json.py` 从真实 xlsx 生成） |
| `Dockerfile` | 多阶段：golang:1.26-alpine 构建 CGO_ENABLED=0 单二进制 → alpine:3.20 非 root（uid 10001）运行，EXPOSE 8080 |

```bash
# 本地开发（SQLite 零依赖）
go run ./cmd/server                      # 启动即自动迁移
# PG 形态（Supabase）
DATABASE_URL='postgres://...?sslmode=require' go run ./cmd/migrate && go run ./cmd/server
# 沙箱离线构建
GOFLAGS="-mod=mod -buildvcs=false" GOPROXY=off GOSUMDB=off go build ./cmd/server
```

## 对外接口（路由全景，`internal/api/router.go`）

### 公开（扫码面，限流同桶——纪律 4）

| 方法路径 | 行为 |
|---|---|
| GET/HEAD `/healthz` | 健康探针 `{"status":"ok"}` |
| GET `/` | H5 落地页；NoRoute 兜底 |
| GET/HEAD `/t/:urlCode` | 活码分流：active → 302（H5 或 `WEAPP_JUMP_URL`）；void/未知 → 200「已作废」/404；HEAD 兼容扫码枪 |
| GET `/h5/t/:tagID` | H5 只读详情 SSR（零外链，void/404 双态） |
| GET/HEAD `/qr/:urlCode?size=` | **服务端 QR 端点（V1.14）**：渲染活码 URL 的 PNG；`internal/qr` 薄封装 skip2/go-qrcode（size 钳 64-1024 缺省 512）；复用 lookupTagID 校验（void→404 与分流一致）；`Cache-Control: public, max-age=86400`（tagId 永不 recycle 支撑长缓存） |
| GET `/api/v1/assets/:tagID` | 资产详情 JSON `{asset, events}`（小程序数据源） |
| POST `/api/v1/auth/login` | 员工登录（`WECHAT_APPID` 未配 = dev 模式 mock openid；配凭证走真 code2session） |

### 员工端（/api/v1，HMAC token 鉴权）

`GET /auth/me` · `GET /auth/my-events` · `POST /assets/:tagID/actions`（快捷操作四动作，强制写 asset_events）

### 管理端（/api/admin，ADMIN_PASSWORD + HMAC；空密码 = open 免鉴权形态）

| 组 | 端点 |
|---|---|
| 台账/码 | GET/POST `/assets` · PUT `/assets/:tagID` · GET `/tags` · GET `/tags/scan-stats`（聚合） · POST `/tags/:tagID/void` · GET `/config`（下发 BASE_URL 单一事实源） |
| 导入 | POST `/import`（**dedup 默认 true**，force 逃生口） · POST `/import/precheck`（只读预检：新建/跳过/疑似三态） |
| 清洗（V1.15 P2） | POST `/cleanup/scan`（预标 delete/void 双 action） · POST `/cleanup/execute`（confirm_count 防误触） · GET `/cleanup/jobs`（审计） · POST `/cleanup/jobs/:jobID/restore`（快照回补） |
| 财务（M4） | GET/PUT `/fin/mappings` · POST `/fin/export`（审计留痕） · GET `/fin/export/jobs` · POST `/fin/import/preview`（含 `_tag_id` 直匹配通道） · GET `/fin/import/batches` · POST `/fin/import/batches/:batchID/confirm` · `.../rollback` |
| 工具箱（V1.21，本机自用） | GET `/toolbox/status`（探测，未启用双 false） · POST `/toolbox/image/remove`（PNG+rects → 同步成品字节） · GET/POST `/toolbox/video/jobs`（列表/创建，单飞行 409） · GET `.../:jobID`（状态） · POST `.../:jobID/cancel`（进程组击杀） · GET `.../:jobID/result`（成品下载）。工具只在开发机，未装环境 503/不可用态（设计行为） |
| 项目管理（0010） | GET `/pm/dashboard` · `/pm/alerts` · GET/POST `/pm/projects` · GET/PUT `/pm/projects/:id`（含 milestones/expenses/events 子资源与 `/pm/milestones/:id`、`/pm/expenses` 全局）· `/pm/timeline` · GET `/pm/export.xlsx?mode=plain|template` · POST `/pm/import/preview` · GET `/pm/import/batches`（带 kind） · POST `/pm/import/batches/:batchID/confirm`/`rollback` · `/pm/snapshots` · `/pm/dicts` |
| 腾讯文档同步（V1.24，pm 组内） | GET `/pm/sync/status`（任意登录可看 `{enabled,mode}`） · POST `/pm/sync/preview`（`{url}` 只读文档→比对→落 kind=tdoc_sync 批次，仅项目管理员） · POST `/pm/sync/batches/:batchID/confirm`（`{skip,fields,budget_notes,include_details}`）；未配凭证 status enabled=false、preview 400「未配置」（设计行为）；回滚复用 `/pm/import/batches/:batchID/rollback`（恢复仍等于同步值的字段） |
| 统计 | GET `/stats` |
| SPA | `/admin`（`internal/adminui` embed 构建产物 + SPA fallback） |

### 处理器文件地图（internal/api）

`router.go`（Deps+路由）· `resolve.go`（302 分流+lookupTagID 缓存通道）· `handlers.go`（资产 CRUD/统计/config）· `admin.go`（管理端鉴权+码管理+导入）· `mp.go`（员工端）· `fin.go`（财务域）· `cleanup.go`（清洗三步流）· `dedupe.go`（键归一化 min/max 幂等）· `qr.go`（QR 端点）· `auth.go`/`authn.go`（管理/员工双鉴权）· `toolbox.go`（工具箱七端点）· `pm.go`/`pm_dash.go`/`pm_dict.go`/`pm_io.go`（PM 域 CRUD/看板/字典/导入导出+解码器+行插入公共件）· `pm_sync.go`/`pm_sync_plan.go`（腾讯文档同步端点与比对）· `pm_perm.go`（PM 角色矩阵）

## 关键依赖与配置

**go.mod 直接依赖（4 个）**：gin v1.12.0 · pgx/v5 v5.13.0（simple protocol 强制，免疫 pooler 42P05）· skip2/go-qrcode pseudo-version `v0.0.0-20200617195104-da1b6568686e`（无 git tag，pseudo-version 必须从 goproxy @latest 取真值）· modernc.org/sqlite v1.60.1（纯 Go 零 CGO）

**环境变量**（`internal/config/config.go`）：

| 变量 | 缺省 | 说明 |
|---|---|---|
| `LISTEN_ADDR` | :8080 | 监听地址（生产 18000） |
| `SQLITE_PATH` | data/mutag.db | SQLite 文件（开发形态） |
| `DATABASE_URL` | 空 | **形态开关**：有值 → PG，空 → SQLite |
| `BASE_URL` | http://localhost:8080 | 活码对外域名（QR 内容/前端码构造单一事实源） |
| `ADMIN_PASSWORD` | 空（免鉴权） | 管理后台密码 |
| `WECHAT_APPID`/`WECHAT_SECRET` | 空 | 空 = 员工登录 dev mock 模式 |
| `TOKEN_SECRET` | dev-…-change-me | 员工 token HMAC 密钥 |
| `WEAPP_JUMP_URL` | 空 | 302 微信内跳转目标（配后启用小程序唤起） |
| `RATE_LIMIT_BURST`/`RATE_LIMIT_PER_SEC` | 30 / 5 | IP 令牌桶（≤0 关闭） |
| `TOOLBOX_IOPAINT`/`TOOLBOX_VSR_PYTHON`/`TOOLBOX_VSR_REPO`/`TOOLBOX_WORKDIR` | `~/.venvs/iopaint/bin/iopaint` / `~/.venvs/vsr/bin/python` / `~/tools/video-subtitle-remover` / `data/toolbox` | 工具箱路径（~ 由 toolbox.New 展开） |
| `TOOLBOX_MAX_IMAGE_MB`/`TOOLBOX_MAX_VIDEO_MB` | 30 / 500 | 上传硬上限（MaxBytesReader） |
| `TOOLBOX_IMAGE_TIMEOUT_SEC`/`TOOLBOX_VIDEO_TIMEOUT_SEC`/`TOOLBOX_RETENTION_HOURS` | 120 / 10800 / 24 | 图片同步超时 / 视频任务超时 / 结果保留时长 |
| `TDOC_CLIENT_ID`/`TDOC_CLIENT_SECRET`/`TDOC_REFRESH_TOKEN` | 空 | 腾讯文档开放平台凭证（**三项齐备才启用同步入口**；真凭证只进服务器 env，不进对话） |
| `TDOC_BASE_URL` | https://docs.qq.com | Open API 地址（验收可指向本地假服务器，见 launch.json `tdoc-fake`） |
| `TDOC_READ_MODE` | v3 | 在线表格读取方式 `v3`（单元格带类型）或 `v2`（字符串原样）；**真实文档实测后钉死**（Phase 0 待办） |

## 数据模型（迁移 `internal/db/migrations/`，双方言独立版本线）

| 迁移 | 表 | 说明 |
|---|---|---|
| 0001 | `tags` / `assets` / `asset_events` / `scan_logs` | 码（url_code, active/void，**tagId 永不 recycle**）/ 资产 / 履历快照 / 扫码日志 |
| 0002 | `users` | openid + 角色（admin/asset_mgr/staff） |
| 0003 | `fin_mappings` / `export_jobs` / `import_batches` | 财务模板（内置四模板幂等播种）/ 导出审计 / 导入批次（可回滚） |
| 0004 | `cleanup_jobs` | 清洗审计（快照 4 表回补 / PG setval 序列重推） |

文件命名：SQLite `NNNN_*.up/down.sql`；PG 带中缀 `NNNN_*.pg.up/down.sql`（`db.SelectUpMigrationsByDialect` 按方言挑版本线）。repo 层 `?` 占位符双方言一份 SQL（`internal/db/rebind_driver.go` 包装 pgx 做 `?`→`$n` rebind + 引号保护；PG 侧 `RETURNING` 替代 LastInsertId）。

`internal/repo` 文件地图：`repo.go`（Store 聚合+EnsureFinDefaults 播种）· `asset_repo.go` · `tag_repo.go` · `event_repo.go` · `scan_log_repo.go` · `user_repo.go` · `fin_repo.go` · `cleanup_repo.go`（单事务原子清理+restore+快照）

`internal/cache`：`cache.go`（TTL 60s，tagId→资产，变更即失效）· `limiter.go`（IP 令牌桶，Redis 替换点——上线只换此文件实现，Allow 语义不变）

## 测试与质量

**90 个测试函数**（`go test ./...`；SQLite 全量 + `MUTAG_TEST_PG_DSN` 有值时全套 e2e 跑真 PG，清 schema 重迁移）：

- `internal/api`（39）：TestE2EFullChain（管理全链）/ TestE2EEmployeeChain / TestE2EAuthMode（open/鉴权双形态）/ TestE2EFinanceChain / TestE2EGridEdit / TestE2EImportDedupe（六场景）/ TestE2ECleanupChain / TestE2ERateLimit / TestE2EScanStats / TestE2EAppConfig / TestE2EQRCode（七断言）/ TestE2EHomeAndNoRoute / TestResolveTarget / TestScanChannel；PM 域 TestE2EPmImportExport / PmSync 系列（Chain 全链 / StaleFieldGuard 并发守卫 / RollbackSkipsChangedFields 回滚守卫 / PermissionsAndUnconfigured / AutoCode 取号 / BatchListKind / RejectsImportBatch）/ PmDecodeStrictNumbers（数字严格化）；toolbox 相关
- `internal/tdoc`（28）：token 刷新缓存/泄露防护/未配置/限频退避/失效重试/错误分类文案/重定向不跟随、链接解析/A1/元数据/v3 归一/v2 原样/分块读取/缺省值、RowsFromGrid 表头定位/列序/空行/缺列
- `internal/cache`（3）：令牌桶容量回填 / key 隔离 / 关闭态
- `internal/db`（2）：rebind / 方言迁移挑选
- `internal/repo`（1）：nextTagSeq 解析；`internal/h5`（1）：模板渲染
- `internal/toolbox`（11）：蒙版像素级 / fake 工具 / 真实工具 e2e（缺工具自动 skip）；`internal/xlsxgen`（5）

e2e 为**进程内**集成测试（net/http/httptest 起 router，绕沙箱端口限制）。部署实证：106 容器内 TestE2EQRCode PASS；公网 `https://mutag.qingmulife.com/qr/MT-2026-000001` 200。

## 常见问题 (FAQ)

1. **沙箱构建失败？** TLS MITM 拦 Go proxy：`GOFLAGS="-mod=mod -buildvcs=false" GOPROXY=off GOSUMDB=off` 走模块缓存；GOCACHE/GOMODCACHE 指可写目录（沙箱拒写 ~/Library/Caches，可指 APFS 克隆目录 `cp -Rc`）。
2. **skip2/go-qrcode 依赖拉不动？** 无 git tag；go.sum 双哈希已入库（2026-11-17 与 sum.golang.org 权威记录比对锚定）。alpine 容器缺 git 跑不动 tidy → 用 `docker.1ms.run/golang:1.26`（Debian 自带 git）。
3. **Supabase pooler 报 42P05/3F000？** simple protocol 已强制（OpenPostgres 自动追加）；生产推荐 db.<ref>:5432 直连（118 形态）；106 无 IPv6 出口走 session pooler :5432——两形态并存不强求统一。
4. **物理删 tags 会怎样？** 码号回池（nextTagID=MAX+1 实证）——纪律 1 禁止，一律置 void。
5. **`/t` 分流渠道归类（V1.18）**：`scanChannel` 按 UA 嗅探——`MicroMessenger` → weapp（优先级最高）、`QingMuApp`（mobile APK WebView 后缀）→ app、其余 → h5；**新增渠道要动三处**：此纯函数 + TestScanChannel 断言 + **双方言 CHECK 约束迁移**（0005 先例——漏迁移则 Insert 静默失败，现已有日志留痕）。

6. **手动 SQL 补数据的时间格式**：asset_events/各表 created_at 为 TEXT，系统写入格式 = RFC3339 带 **+00:00** 完整偏移（nowText()）；PG 的 now()::text 输出 **+00** 短偏移——timeFromText 解析失败会让 H5 履历列表**整体静默置空**（2026-11-24 补录挂载履历踩坑）。手动补数据用 `nowText()` 同格式（T 分隔 + :00 结尾），补完 curl H5 验履历非空。
7. **macOS tar 打包的 AppleDouble 坑（2026-11-24 106 实锤）**：mac tar 为每个文件生成 `._filename` 资源叉条目——106 解压后 `._0001_init.pg.up.sql` 被 Go 迁移器当 PG 迁移执行 → 二进制垃圾 → 08P01 crash 循环（106 服务 502）。规避：打包用 `COPYFILE_DISABLE=1 tar --exclude=._*` 或 git pull/rsync；中招后 `find . -name "._*" -type f -delete` 清理重建。


## 相关文件清单

- 入口：`cmd/server/main.go` · `cmd/migrate/main.go` · `Dockerfile`
- API：`internal/api/router.go`（先读这个）· `internal/api/qr.go` · `internal/api/dedupe.go` · `internal/api/cleanup.go`
- 存储：`internal/db/db.go` · `internal/db/rebind_driver.go` · `internal/db/migrations/`（16 文件）
- 渲染：`internal/h5/h5.go` + `internal/h5/templates/{_common,detail,notfound}.html`（UI 设计 token 全表）
- QR：`internal/qr/qr.go`（ClampSize/Render；logo 升级点）
- 数据种子：`scripts/xlsx_to_json.py` · `scripts/seed/{main.go,data.json}`（真实数据 74 条源）
- 管理后台 embed：`internal/adminui/adminui.go` + `internal/adminui/dist/`（由 `admin-web/build.sh` 覆盖写入，勿手改）
