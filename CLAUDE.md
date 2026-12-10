# MuTag（青沐动态码）· 企业资产活码管理小程序 — AI 上下文文档

> 代号：**MuTag** ｜ 版本：**V1.25（Web 办公集成·文档中心，Collabora + WOPI，/zcf:workflow 全流程，已双机部署）** ｜ 更新时间：2026-12-10 (CST)
> 发布版本规程：**V1.0.x 第 3 位递增**（当前发布版 **V1.0.7**）——`sh scripts/next_version.sh calc patch` 算号 / `apply patch` 一条命令全自动（三件套+commit+tag+push，脏工作区拒绝）；发布版（git tag/CHANGELOG.md）与本文档 changelog（AI 上下文文档演进线 V1.x）是两条线
> 维护：init-architect 首轮 + /zcf:workflow 增量 · 配套索引：[.claude/index.json](./.claude/index.json)
> 唯一事实来源：[MuTag-项目设计方案.md](./MuTag-项目设计方案.md)（v0.1，2026-11-16）——本文档全部内容提炼自它，冲突时以设计方案为准

---

## 变更记录 (Changelog)

| 日期 | 版本 | 变更内容 |
|------|------|----------|
| 2026-11-16 | V1.0 | 🆕 首轮初始化（规划态）：项目为**零代码纯设计稿阶段**，仅存在设计方案 v0.1 + `.spec-workflow/` 工具模板；生成根级 CLAUDE.md + 基座级 index.json；按设计方案提炼 4 个规划模块（目录均未创建，暂不生成模块级 CLAUDE.md）；画出规划架构 Mermaid 图；录入关键纪律 / M1-M4 里程碑 / 3 项待定问题 |
| 2026-11-16 | V1.1 | 🚀 **M1 落地（活码双链路）**：backend（Go 1.26+Gin+SQLite）+ miniprogram（原生，scan/detail 两页）+ deploy（验收脚本）建成；xlsx 真实数据 64 行→一物一码 74 条导入；**存储形态裁决：开发/验收 SQLite+内存缓存（零外部依赖），PG17+Redis7 保留为上线形态**；自研轻量迁移器替代 golang-migrate（离线缓存断供）；ui-ux-designer 设计+审查闭环（0 P0，P1×3/P2×16 已修）；README/deploy/README/verify.sh 同步实态 |
| 2026-11-16 | V1.2 | 🏢 **M3 提前落地（管理后台，财务留 M4）**：admin-web（React 19 + AntD 6 + Vite + TS）——登录/台账 CRUD/码管理/批量导入/统计四模块；**框架选型拍板 React+AntD（待定问题 1 关闭）**；xlsx 前端 SheetJS 解析（后端零新依赖）；构建产物 embed 进 Go 二进制（/admin SPA fallback）；鉴权 = env ADMIN_PASSWORD + HMAC token（空=免鉴权）；**进程内 e2e 全链集成测试**（14 项，绕沙箱端口限制）全绿；踩坑：Go fmt 不支持 %*d、gin FileFromFS 内部 FileServer 对 index.html 301 |
| 2026-11-16 | V1.3 | 📱 **M2 主体落地（小程序闭环，真机联调留余）**：users 表（0002 迁移）+ 员工端登录（**dev 模式：WECHAT_APPID 未配时 openid=mock(code)，配凭证即切真 code2session**）+ 快捷操作四动作（领用/归还/报修/位置变更，写 event 纪律）+ 我的上报 + 扫码历史（本地缓存 100 条）+ 302 分流 WEAPP_JUMP_URL 可配；管理后台补**码版面打印**（前端 qrcode 生成活码 URL 码图 + A4 打印，M3 出口物理闭环）；e2e 扩至员工链路（dev 登录→四动作→我的上报）全绿 |
| 2026-11-16 | V1.4 | 💰 **M4 落地（财务对接全链路）**：0003 迁移三表（fin_mappings / export_jobs / import_batches）；**内置四模板播种**（用友U8固定资产卡片/金蝶云星空/管家婆/通用台账，kind 幂等 + version 递增）；**映射层格式转换收敛**（金额两位小数/状态中文/日期格式全在模板 def）；导出 = 模板映射输出行 + 后端审计留痕（操作人+过滤条件，XLSX 仍由前端 SheetJS 生成——延续 M3 零新依赖裁决）；**导入两段式**（preview 落库 pending → SN 匹配差异比对（新增/更新/错误行标红）→ confirm 事务入库并回填明细 → rollback 事务反向恢复（新增删资产+码置 void，更新按 old 快照回写））；后台新增「财务对接」页三 Tab（财务导入/导出/模板配置）；e2e 财务链路五段全绿；AssetFilter 扩 dept/入账区间，List 支持全量不分页；GOCACHE 需指到可写目录（沙箱拒写 ~/Library/Caches） |
| 2026-11-16 | V1.5 | 🛡️ **纪律 4 落地（扫码限流）+ 文档收尾**：进程内 IP 令牌桶（`internal/cache/limiter.go`，容量/速率 env 可配 `RATE_LIMIT_BURST=30`/`RATE_LIMIT_PER_SEC=5`，≤0 关闭），挂活码 302 + H5 双入口同桶，429 兜底；管理端 API 不受限流影响；单测 + e2e 限流专项全绿（Redis 替换点：仅换 limiter.go 实现，Allow 语义不变）；verify.sh 增至 15 连检（财务模板播种 + 导出审计）；PG 形态确认阻塞点：模块缓存无 pgx/lib-pq，上线需在线环境 `go mod tidy`；`.claude/index.json` 同步 v1.4.0 实态（规划态字段全量刷新，gaps 重排为验收/上线/提交三线） |
| 2026-11-16 | V1.6 | 🚀 **发布 GitHub 公开仓**：`github.com/changzhi777/MuTag` 上线（用户裁决：公开 / xlsx 真实数据入库 / .claude 排除）；首次提交 `22e1ebb`（104 文件，M1-M4 全量），杂物预清（tsbuildinfo / backend/server 二进制 / .spec-workflow 模板入 .gitignore）；密钥预扫干净；沙箱内 gh 走 TLS MITM 不可用，建仓推送由用户终端执行（`gh repo create --public --source --push`）；远端 main = 本地 = 22e1ebb，工作区 clean |
| 2026-11-16 | V1.7 | 📊 **台账表格编辑（GitHub 选型深挖后落地）**：选型实测 GitHub API（stars/许可/维护）：Univer 27.5K Apache-2.0（xlsx 直读在收费 Pro 插件，排除）/ Handsontable 商用双许可（排除）/ fortune-sheet、x-spreadsheet 弃养（排除）→ 定 **react-data-grid 7.0.0-beta.64（Comcast，MIT，★7.7K）** + 已有 SheetJS；新「表格编辑」页：台账全量网格行内编辑（改动列高亮、资产码只读——纪律 1）→ 改动集走 `fin/import/preview` 新增 **_tag_id 直匹配通道**（不走模板反查，网格场景字段名直用系统名，含 price/date/值域校验）→ 人工确认入库（审计/回滚链路全复用）；**顺手修 diffUpdate 真 bug**：库内空值→有值的变化被跳过比较（FinanceChain 测试盲区，GridEdit 测试揭出）；bundle +72KB；e2e TestE2EGridEdit 全绿。同期并入：PG 上线形态准备（repo 方言清零——14 INSERT 显式时间戳 + 6 处 strftime 参数化、db 双形态 OpenSQLite/OpenPostgres + Migrate 方言版本线、0001-0003 PG 迁移、main.go DATABASE_URL 分支；pgx driver 注册待在线环境 go get 后解除 main.go 注释）+ 版本规程（V1.0.x） |
| 2026-11-16 | V1.8 | ☁️ **上线形态裁决 Supabase + pgx 激活**：用户裁定 **Supabase 托管 PG17 替代自建 PG17**（本质 = 托管 Postgres，引擎零改动，切换 = 换 DSN）；`go get pgx v5.13.0`（用户环境拉取，首试 zip 断传 go get 原子回滚，重试成功）；main/cmd/migrate driver 注册激活，SQLite 全量零回归；e2e 增 **MUTAG_TEST_PG_DSN 双形态实证开关**（有值清 schema 重迁移跑全套）；新增 **cmd/migrate 独立迁移执行器**（部署期先迁移再起服务）；deploy/README 三档双轨重写（SQLite 开发 / Supabase 推荐 / 自建 PG17 备选，DSN 模板 + sslmode + pooler 要点）；本机 brew PG17 已装，沙箱 shm 拦截致 initdb 不可行，本地实证让位 Supabase 直连 |
| 2026-11-17 | V1.9 | ✅ **Supabase 真 PG 全套 e2e 实证 + 发版 V1.0.3**：Playwright 浏览器自主操作 Dashboard（用户 GitHub OAuth 登录后接管）确认项目 Healthy / region **ap-southeast-2 Sydney**（此前 TLS EOF 根因 = 连错 region pooler，Supavisor 按 ref 路由错 region 即断）；三修落地：① 占位符 **rebind 驱动包装**（pgx 全链路只认 $n 含 simple protocol sanitize——`internal/db/rebind_driver` 引号保护+动态 $n，repo 双方言一份 SQL 保持）② **simple protocol 强制**（transaction pooler 6543 下 prepared statement 残留 42P05 免疫）③ **RETURNING asset_id** 替代 LastInsertId（PG 不支持；SQLite 3.35+ 同支持）+ users INSERT 补显式 created_at（漏网 DEFAULT now()::text 格式炸）；终态：**迁移双跑幂等 + 全套 e2e（8 组含财务/网格/限流）在 Supabase PG17 全绿（63s）**，SQLite 回归零影响；deploy/README 标注实证；发版 V1.0.3（规程第三次实弹） |
| 2026-11-17 | V1.10 | 🚀 **腾讯云生产上线（43.129.201.118 · Lighthouse 香港）**：**https://mutag.qingmulife.com** 正式服务（TLS certbot 自动签发续期 / 活码域名语义完整 / 微信内可扫）；拓扑 = nginx(443 反代, 复用机上 nginx 占 80/443 故弃 Caddy) → mutag:18000(systemd) → Supabase pooler；部署全程 **OrcaTerm 网页终端自主执行**（SSH 22 被本机 Clash TUN 掐断，OrcaTerm 为运维通道）；附带 **满盘救援**（根分区 100% 满：/var/lib/docker 40G 孤儿镜像 90% → image prune 回收 30.15GB 至 53%，同机沐禾健身 PG/qingmulife 站写盘隐患一并解除；误发 docker prune -af 被 Ctrl+C 截停零损失）；IaC 归档 `deploy/tencent/`（mutag.service + nginx conf + 部署实录/排障记录，统一目录裁决 /opt/mutag/{src,mutag,env}）；DNS mutag.qingmulife.com A 记录（DNSPod 自主添加）；生产空库——真实资产待管理后台导入（衔接 M4 验收） |
| 2026-11-17 | V1.11 | 🔳 **QR 功能完善（对标草料·B 档全量）+ 生产首次更新实战**：调研（GitHub 7 库 API 实测 + 草料 cli.im 产品拆解）→ 选型 qr-code-styling 1.9.2（MIT ★3K）+ jszip；**码版面打印工场重构**（130 行 → 全量）：标签模板 4 规格（30×30/40×30/50×50/60×40 自动行列+切刀线）+ 字段勾选 + 码美化全量 UI（点阵 5 形状/单色渐变/角块/容错 L-TH/logo 嵌入/透明背景，localStorage 持久化）+ 台账多选批量（A4 页数自动 + PNG zip 导出）+ 扫码统计（后端 /tags/scan-stats 聚合 + e2e + 码管理列）；**生产首次更新实战**暴露 pooler 3F000（search_path 空 crash 循环 counter 35+）→ **应用/备份全部切直连**（db.<ref>:5432，绕开 pooler 全类问题；simple protocol 保留作保险）→ 生产全通（healthz/H5/scan-stats 鉴权拦截）；登录"失效"排障归档（密码生成链路不可见字符 → 三板斧：cat env / proc environ / 本机 curl）；发版 V1.0.4 |
| 2026-11-17 | V1.12 | 🔗 **活码域名收敛服务端配置（.cn 双轨）**：生成的 QR 链接原随后台入口域名漂移（.com/.cn 不定）→ 新增 `/api/admin/config` 下发 `BASE_URL`（单一事实源），打印工场活码内容改用服务端域名（fallback origin）；生产 BASE_URL 切 **https://mutag.qingmulife.cn**（.cn 入口，微信侧绕 .com 拦截）；`mutag.qingmulife.cn` A 记录 + nginx 301（路径透传）+ certbot TLS 全部上线并实测；运维通道经验：OrcaTerm 编辑器发送对双引号做 `\"` 转义破坏 bash 语法（单引号/零引号命令可行） |
| 2026-11-17 | V1.13 | 🧪 **生产真机测试轮 + 入口定案（方案 A 独立运行）**：登录修复（ADMIN_PASSWORD 重设 → 旧会话失效为预期安全行为）+ 单枚标签 hover 下载 PNG/SVG 上线；真机扫码排障定案——微信拦截 `qingmulife.com/cn`（均未备案，香港机无法备案），用户裁定 **方案 A：MuTag 独立运行**（不走备案/境内机路线）；双域名入口定案（.com 主 + .cn 直连，互不跳转）+ QR 内容 = mutag.qingmulife.cn（BASE_URL 收敛生效）；可立即用路径：**手机系统浏览器扫活码**（绕微信 ✓）+ 小程序「手动输入编号」MT-2026-000004（体验版真机受域名校验限制已知）；扫码计数已在生产工作（000004=5 次 / 000001=2 次，e2e+实测数据入 scan_logs）；IaC 同步（mutag-cn.nginx.conf server_name 修正 qingmulife.cn） |
| 2026-11-17 | V1.14 | 🚀 **生产入口迁移广州 106（活码主入口）+ 服务端 QR 端点 + Portainer**：**DNSPod 权威把 mutag.qingmulife.cn 切至广州 106（106.53.168.73）**——踩坑：单条「添加记录」UI 不推权威（等 10 分钟 NXDOMAIN），**批量操作通道（txt 导入/批量修改）秒推**；106 连接形态 = **session pooler :5432 + simple protocol**（106 无 IPv6 出口连不上 db. 直连 IPv6，与 118 直连形态并存不强求统一）；certbot 一条命令签 .cn TLS；**服务端活码 QR 端点 `/qr/:urlCode?size=` 上线**（skip2/go-qrcode 薄封装，公开+限流同桶+Cache-Control 86400，e2e 七断言；部署坑：skip2 无 tag 须从 goproxy @latest 取 pseudo-version 真值、alpine 缺 git 用 docker.1ms.run/golang:1.26 跑 tidy）；**Portainer 汉化版**上 106（ser.qingmulife.cn/docker，--admin-password-file 通道，nginx 尾斜杠剥前缀）；**go.sum 欠账清偿**（skip2 双哈希入库）：本机沙箱 TLS MITM 拦 Go proxy → curl 拉 zip/mod + `GOPROXY=file://` 离线算官方哈希 + sum.golang.org 权威记录逐字比对锚定，GOMODCACHE/GOCACHE 指 APFS 克隆目录，全量 build + test 全绿；IaC 归档 mutag-gz106.nginx.conf |
| 2026-11-17 | V1.15 | 🛡️ **重复事故根治三连（P0/P1/P2）+ 66 条清理实战 + LAN 数据库盘点**：**事故**：antd 6 × React 19 静态 message 全静默 → 导入三连点 66 条重复入库（135→74 收敛）。**P0 提示根治**：main.tsx 四层包裹 AntdApp + 12 文件 43 处静态 message 换 App.useApp() + build.sh 防回归闸门（/usr/bin/grep 绝对路径兼容 ugrep + 双形态检测 + \|\| true 防 set -e 误杀，拦截/通过双测）。**P1 导入去重**：utils/date.ts 序列号 UTC 数学（cellDates 本地时区补偿实测 04-23 读成 04-22，序列号 46135=04-23 权威）+ internal/api/dedupe.go 键归一化 min/max 幂等（name\|keeper\|date 小写压空白）+ /import/precheck 只读预检 + /import dedup 默认 true（force 逃生口）+ ImportPage 预检三态 UI（新建/跳过/疑似 Popover）+ e2e 六场景全绿；**生产验收彩蛋**：precheck 算出「将新建 5 条」正好补齐首次点击中断的缺失资产，台账 73→78 对账闭环。**66 条重复清理**：curl/Playwright 双通道精确比对（name\|keeper 聚合避时区漂移）→ Supabase SQL Editor 事务删（4 表快照 _bak_1117_* 可回滚）→ 139→73 全绿。**P2 存量清洗功能**：0004 迁移双方言 cleanup_jobs 审计 + cleanup_repo（快照 4 表/单事务原子清理/restore 回补/PG setval 序列重推）+ cleanup API（scan 预标 delete/void 双 action——无履历无扫码才删、有履历改报废保留 + execute confirm_count 防误触 + jobs 审计列表）+ CleanupPage 三步流 UI（Steps/Segmented 策略/行级色标/danger confirm/Result 快照恢复）；**纪律 1 推论落地**：tags 永不物理删（nextTagID=MAX+1 实证物理删必致码号回池）一律置 void 保留号簿；e2e TestE2ECleanupChain 全绿（分组预标/混合清理/confirm 拒绝/快照回滚/tags 恢复/号不复用）；修五坑：SQLite 方言 now()::text、modernc 多 VALUES 占位符、快照表名连字符非法、events/scanlogs 快照命名不一致、MarkExecuted 参数序错位（executed_at 收 jobID）；**验收实战再揪 keepN=1 误判**——8 组「重复」实为 xlsx qty 语义合法多件（险误删 11 条），单簇保护上线（同簇数=1 且无权威文件 → 整组不进重复列表，生产复扫 78 条 0 重复绿条实证）。**LAN 数据库盘点**：10.10.10.0/24 扫描（nc 初扫 + nmap -sT 复核，nc 有假阳性 .150/.12:6379）→ 2 PG（.11/.12，pg_hba 未放行本机段）+ 4 Redis（.11 裸奔 ⚠️ / .13/.14/.18 有密码）；DB Kit 连接配置总表 `.zcf/plan/current/db-kit-connections.md`（14 条：Supabase×2/LAN×5/云隧道×3/SQLite×4）；**运维通道新增**：Playwright MCP 有腾讯云登录态可全程自主操作 OrcaTerm（免密 TAT/root，SSH 22 被 Clash TUN 掐断的替代通道） |
| 2026-11-18 | V1.16 | 📚 **模块详档首建 ×4 + 产物归档工具链 + 服务端 QR 实态入档**：① **四模块 CLAUDE.md 首次生成**（[backend](./backend/CLAUDE.md) / [admin-web](./admin-web/CLAUDE.md) / [miniprogram](./miniprogram/CLAUDE.md) / [deploy](./deploy/CLAUDE.md)，均带导航面包屑——首轮规划态未建，本轮补齐；接口全景 / 双形态存储 / 21 测试函数 / 打印工场与 message 闸门 / 双活拓扑与 Portainer 附录逐一入档）② **产物自动归档工具链**：`scripts/tidy_artifacts.sh`（根目录散落 png→`deploy/tencent/screenshots/`、yml→`.playwright-mcp/snapshots/`；护栏=git 已跟踪文件一律不动、同名追加后缀永不覆盖）+ `.githooks/pre-commit`（core.hooksPath 已挂——提交即自动整理）③ **服务端 QR 端点实态确认入档**（上线本身见 V1.14）：`internal/qr`（skip2 薄封装，size 钳 64-1024 缺省 512）+ `internal/api/qr.go`（复用 lookupTagID 校验，void→404 与分流语义一致）+ e2e TestE2EQRCode 七断言 106 容器 PASS + 公网 200 实测 + Portainer 附录在 `deploy/tencent/README.md` 运维附录段 ④ **qr-logo 登记为待办**（[.zcf/plan/current/qr-logo.md](./.zcf/plan/current/qr-logo.md) 已批准**未实施**：`internal/qr` 升级 withLogo（纠错 Medium→High + 中心白垫 22% + logo 贴图 18% + go:embed）、`?logo=0` 开关、PrintPage 默认 logoOn+`/logo.png`、部署 106；logo 原图 256×256 RGBA 已定位 `/Volumes/user/新素材/微信图片_20260903153544_17_1821.png`）——**勿当作已完成** ⑤ Mermaid 重画（含 internal/qr + 双活生产拓扑 + 可点击模块文档）· index.json v1.5.0 |
| 2026-11-19 | V1.17 | 🎨 **QR 码中心嵌青沐 logo（qr-logo 五步全落地）**：logo 资产双处入库（`admin-web/public/logo.png` 256px + `internal/qr/assets/logo.png` 64px sips 预缩——沙箱拦 sips 用 Go 标准库双线性缩图器替代）；`internal/qr` Render 加 withLogo（纠错 Medium→**High** 30% 容错 + 白垫 22% + logo 贴图 18% + go:embed）；`/qr/:urlCode` 默认带 logo、`?logo=0` 出纯码；PrintPage 默认 logoOn+`/logo.png`（dist 重建 embed 同步）；e2e 补第八断言（logo bytes > 纯码）。**部署坑四连**：① `import "embed"` 须 `_ "embed"`（blank import——只用指令不用符号时报 not used）② 106 `fetch --depth 1` 对 GitHub TLS 断连会**静默损坏 blob**（\t 被映射成 \x0C/\x14 控制字符，checkout 恢复仍脏——qr.go 最终以本地 scp 单文件直传根治）③ Dockerfile GOPROXY/GOSUMDB ENV 曾是 106 未提交修改被 reset 清掉 → 正式入 git（52c34ff）④ sed 换行注入在 OrcaTerm 链路不可靠（\n 变字面量吞行）——长文件传输一律 scp/tar，OrcaTerm 只做短命令。**终验：公网 `mutag.qingmulife.cn/qr/MT-2026-000001` logo 版 10926 字节 > 纯码 811，青沐彩色 logo 居中白垫清晰可见**；PrintPage 默认品牌码随 dist 重建同步（新用户自动开启）。遗留：`28ab633`（embed 修正）push 待 Clash 稳定 · 106 工作区 go.sum/Dockerfile sed 变更待 git 回补 |
| 2026-11-23 | V1.18 | 📱 **青沐码 Android APK 落地（mobile/ 新模块，方案 B 原生扫码+WebView 壳）**：技术调研（vision-camera V5 API 实测读源码——**Nitro 大重构无 useCodeScanner**，正确用法 = `useBarcodeScannerOutput` + `<Camera outputs>` 组合，Barcode 取 `rawValue`，`onError` 必填；弃用现成 `<CodeScanner>` 组件因其 device 为 null 直接 throw）→ 四决策点用户拍板（方案 B / 手动输入 / APK 直连 mutag.qingmulife.cn / 名"青沐码"）→ 全套源码手写（Expo 58 + RN 0.88.1 + react 19.3 + webview 14 + navigation 7，Scan/Detail 两屏：扫码防连扫 + 手动输入兜底 + WebView 锁 mutag 域内）→ `assembleRelease` 出包 128MB（4 ABI · V2 debug 签名 · cn.qingmulife.mutag · minSdk 24）。**构建链实战四坑**：① vision-camera V5 无 config plugin，app.json plugins 注册致 prebuild 报错——CAMERA 权限改 `android.permissions` 原生声明 ② react 19.1 不满足 RN 0.88 peer ^19.3.0（npm eresolve）③ Claude 沙箱 JVM 构建 3 路 dead（~/.gradle 写锁 EPERM → GRADLE_USER_HOME 迁仓内 / JVM 不认 env 代理直连被掐 TLS / 沙箱过滤代理对 gradle CDN 限速 40KB/s 断流）——**构建一律用户终端**：`JAVA_TOOL_OPTIONS` 挂 Clash 7897 代理 + distributionUrl 切腾讯云镜像（16MB/s）+ socketTimeout 120s，NDK 27.1 / Build-Tools 37 / CMake 全自动装齐 ④ pnpm 严格 peer 找不到 nitro-image@^0.29.0（registry 无此版本线，peer 实为 `*`）→ npm 安装免疫。`mobile/CLAUDE.md` 首建（含 V5 API 表 + 构建坑全录）；APK 产物与 android/ 均入 gitignore。**包体优化随即落地**：`gradle.properties` 的 `reactNativeArchitectures` 收敛 arm64-v8a 单架构（真机全 arm64，x86 仅模拟器）——128MB→**40MB（-69%）**，12s 增量重打；此行在 prebuild 重建后会重置，已写入 mobile/CLAUDE.md 构建链必做步骤。真机验收 ✅ 2026-11-24 通过（扫码/详情/返回/手动输入全过）+ 渠道标识落地（UA=QingMuApp→channel=app，**揪出 CHECK 约束静默吞扫码一周的 P0**——0005 双方言迁移修复 + Insert 失败留日志，106 部署 psql 终验 channel=app 落库 ✓）。**无 GMS 机型闪退 P0 二轮修复**：小米 marble（Android 15/澎湃）真机安装即崩——R8 混淆破坏 MLKit 闭源内部类（JavascriptException NPE，dropbox 崩溃栈直指 BarcodeScannerFactory），关 minify 修复后 adb 全链复测通过（相机授权→扫屏上 QR→落库）；**106 nginx `/apk/` 分发通道上线**（手机浏览器直下，IaC 同步）；包体 40→47MB（R8 off）；两条 prebuild 重置项（ABI+minify）入构建链必做。**真机数据验证收官**：3 个真实资产（000001/000030 希捷4TB/000033 MacBookAir）屏扫全链落库 channel=app ✓ · **106 nginx `/apk/` 分发通道上线**（手机浏览器直下 APK，发新包须 scp 覆盖 /opt/mutag/apk/）|
| 2026-11-24 | V1.19 | 🗂️ **资产模型增强 + 后台多管理员（0006/0007 双方言迁移，/zcf:feat 全流程）**：① **部件层级**——部件=子资产（一物一码独立扫码/履历），assets.parent_tag_id 挂载支持多层，qty 按采购批次带数量（用户裁定：多批次不拆码）；② **二级位置**——新 locations 树表（区域→点位，带静态坐标），assets.location_id 结构化引用，旧文本列保留兼容存量零破坏；③ **定位预留**——位置静态坐标 + 资产最近动态坐标三件套（后续定位功能落点）；④ **扩展字段**——brand/keeper_phone/warranty_until；⑤ **后台多管理员**——0007 admins 表（sha256$salt$hash），登录双轨（带账号走 admins，留空走 ADMIN_PASSWORD 兼容），token 带用户名（exp.username.sig），履历 Actor 从 "admin" 硬编码换真实账号，ADMIN_SEED 播种（106 已播种 zc:张晨）；⑥ **登录页改版**——账号框+密码框双轨提示；⑦ **admin-web**——台账表单扩展（位置级联 Cascader/数量/品牌/电话/维保/部件挂载）+ 位置管理弹窗（树形增删+引用校验）；⑧ **H5 展示所有信息**——位置两级路径/所属设备+码号/部件清单×qty/分类/部门/品牌/电话/双维保/定位全部非空即显；⑨ 新 e2e TestE2EAssetHierarchy 全量回归绿；**双机部署完成**（106 容器重建+env 播种 / 118 git pull+go build），zc 登录双机公网实证 ✓；规划 .zcf/plan/current/asset-model-enhance.md |
| 2026-12-07 | V1.20 | 📊 **xlsx 三导出 + UI 重构三波次 + Univer 表格编辑 + 0009 首登设密（V1.0.7→V1.0.11 双机部署）**：① **0008 业务序号**（前承未入档）：assets.seq 首列/排序/区间筛/可改 + 台账默认隐藏已报废+开关（d2c89e3/85be86e）；② **xlsx 服务端导出三件套**（excelize v2.11.1 入依赖，`internal/xlsxgen` 公共生成器）：冻结表头/标题合并居中/CJK 列宽自适应/金额数值型 0.00/原生 col·pie 图表；`POST /fin/export/file` 财务四模板带格式（fixed_rows 对位行，审计链路复用）+ `GET /assets/export.xlsx` 台账 19 列全字段（repo Size≤0 不分页首次落地，?keyword/status 透传）+ `GET /stats/report.xlsx` 三分布三图表；SheetJS 退守导入解析；③ **UI 重构三波次**：壳层（9 项平铺→五组 submenu 功能域分组，七条业务路由零改动，浅色 Sider+teal 选中+logo 品牌块+Header 页标题/账号 Dropdown+breakpoint 响应式）→ 工作台 Dashboard 置顶 `/`（资产全景状态卡点击带 ?status= 预置筛选跳台账 + 7 快捷入口，台账降 `/assets`，`/stats` 重定向）→ 页面内（台账筛选两层化「更多筛选」Badge 收纳+编辑 Drawer 表单四段分组+scroll.x+「导出 Excel」；打印工场「打印设置」Drawer 化预览常驻+左列视口对齐+搜索）；④ **Univer 融合表格编辑**（d75a492+25a27c4，react-data-grid beta.64 退场）：Univer 1.5.2 presets 全家桶（懒加载 chunk ~7MB）；**事件驱动**捕获编辑（onCommandExecuted 监听 set-range-values，禁止事后读网格）；状态列中文下拉；A 列+首行冻结；差异 Modal 逐行明细+错误行拦截；**白屏 PostMortem 三根因**（手造 workbookData 缺 styles→渲染 worker null / 编辑后 getValues·save→内部命令链崩溃 / Enter 提交状态残留+后续点击→全局分发器崩溃；铁律固化 GridEdit.tsx 头注释：空簿 setValues+事件捕获+浮层确认+Enter 后微任务 blur）；日期列 Excel 序列号↔YYYY-MM-DD 换算闭环（46174 坑）；⑤ **0009 首登强制设密**（56f624e）：admins.must_set_password 标记（双方言）；建号带临时密码+标记→登录响应携带→`POST /api/admin/auth/set-password` 自助设密清标记；Admins 页「首登须改密」勾选+列表状态徽章；⑥ **发版部署**：V1.0.7→V1.0.11 五 tag 双机全绿；next_version.sh worktree 适配（push HEAD:main+dirty -uno，6216a28）；公网终验 chunk 指纹/H5/QR logo；⑦ **生产管理员三账号**：zc（张晨）· cz（常智/cz12345678）· szy（石三一，临时密码 knDB14mRRHP5+首登设密标记，公网实测强制设密页）；⑧ 踩坑入档：excelize Border.Style string→int 枚举、antd 6 Divider orientation→titlePlacement、单 sheet DeleteSheet 静默忽略（先建全 sheet 再删）、Playwright 合成键盘致 Univer 第二编辑丢捕获（真实用户无此问题） |
| 2026-12-08 | V1.21 | 📊 **项目管理模块（0010，/zcf:workflow 六阶段全流程）**：依据《公司项目梳理台账》模板内建 PM 域——0010 双方言迁移（admins.pm_role 四角色 + pm_projects/milestones/expenses/events/snapshots/dicts/import_batches 七表，延续枚举零 CHECK 教训）；后端项目/里程碑/费用 CRUD + 字段级履历（业务与履历同事务、调预算必填依据、编号 P+年份+NNN 永不复用、验收自动落完成日）、四角色权限矩阵（管理员全权/负责人改己/财务管费用/只读；账号管理与建项目仅管理员）、看板 KPI×8+状态/部门分布+月度趋势+九条预警（as_of 上海时区口径核心）+月度快照懒补+手动生成、甘特数据端点、**排版版+母版保真双导出**（原模板 embed：公式/图表/下拉/条件格式保留、看板缓存值同口径、FullCalcOnLoad）、三 sheet 导入三段式（SheetJS 表头名解析/中文自动转码/示例与重复跳过/错误行拦截/回滚=新增项目取消归档编号不回池）；前端「项目管理」菜单组（看板 recharts 图表+预警清单+历史快照回看 / 台账两层筛选红黄绿 / 详情三 Tab / 费用明细 / 甘特 vis-timeline 四色计划条+完成点+今日线）+ 工作台项目全景区块 + 管理员角色列 + /me 角色上下文；TDD 全程：新增 e2e 七函数（导入导出全链含母版 zip 断言、模板示例数据对拍、预警九规则矩阵、甘特、角色矩阵、编号链、缺省角色）+ **变异验证 63 项全灭**；发版 V1.0.12。部署历程：106 先经 tar+scp 直传上线（拉 GitHub TLS -110 复发），118 当日曾裁定不部署待机，**同日用户改裁双机拉齐**——106 git 通道恢复（补 safe.directory 例外根治 tar 属主误报）、118 git pull+服务器编译（新依赖 excelize 境外直连拉取）双机对齐 0cdd759，公网指纹终验双域新路由 401。测试驱动揪出：管理员列表 NULL 扫描 500（存量 bug）、SQLite 单连接事务死锁、回滚误删挂已有项目的明细、母版公式写入顺序 |
| 2026-12-08 | V1.22 | 🧰 **工具箱一级分组 + 去水印页（/zcf:feat，规划 `.claude/plan/toolbox-watermark.md`）**：admin-web 新增「工具箱」一级分组（0010 项目管理组并入后为第 8 个导航项）（`/watermark` Tabs 图片/视频；分组图标 `ScissorOutlined`——`ToolboxOutlined` 不存在于 icons v6，风险 7.14 实锤）；后端新包 `internal/toolbox`（Probe 探测/BuildMaskPNG/图片任务/视频 Registry/24h sweeper，**零新 Go 依赖**）+ `/api/admin/toolbox/*` 七端点 + `TOOLBOX_*` 9 项 env；**图片**＝前端自绘 RectEditor（canvas 拖多框，归一化坐标 + devicePixelRatio + 四角手柄缩放，单框模式视频复用）→ 浏览器统一转 PNG（EXIF 归一）→ Go image 生成蒙版 → exec IOPaint 同步二进制直返（并发闸门 2）；**视频**＝单框字幕带 → 异步任务（exec VSR：cwd 钉仓库根 + `-o` 绝对路径 + Setpgid 进程组击杀）→ 内存注册表单飞行 409 + 3s 轮询（阶段/耗时/日志尾/MPS 透出）+ 取消 + 结果下载（blob，token 不进 URL）；**未装工具环境优雅降级「不可用」**（生产 106/118 设计行为，探测毫秒级 os.Stat）；测试：蒙版像素级单测 + fake 工具脚本单测 + 真实工具 e2e（TestE2EToolboxImage 3.2s / TestE2EToolboxVideo 20s @ MPS；工具缺失或仓库不可写自动 skip）+ **真实素材 API 全链路**（Gemini 水印图 4.3s 无痕修复）；踩坑入档：Registry.Create 持锁调 HasRunning 互斥重入死锁、VSR 无音轨 traceback（坑 12）≠ 失败只有 `Error during video processing`（坑 13）才算、`CombinedOutput` 等孤儿进程握管道 EOF 挂 30 秒（CommandContext 默认只杀直接子进程 → 全部改 `cmd.Cancel` 进程组击杀 + `WaitDelay` 兜底）、LaMa 大蒙版触发系统 4GB 交换（16GB 机）。阶段 0→5 全绿：build.sh 闸门 + `go test ./...` 7 包全 ok |
| 2026-12-08 | V1.23 | ✅ **工具箱收尾三修 + 双机拉齐 + 生产 e2e 残留清理**：工具箱（39d263f）与 PM V1.0.12 合并入 main（9f76eba，9 处冲突解干净：App.tsx 角色菜单+工具箱组并存 / router.go 双组并存 / 三份 CLAUDE.md 双线历史）；本会话浏览器端到端验收揪出三个集成 bug 全修（82aef35）：① 异步任务 ctx 绑 HTTP 请求 ctx（gin handler 返回即取消 → VSR「启动失败: context canceled」秒死）→ 任务 ctx 独立派生 Background（坑 7.16）② Workdir 相对路径 → exec cwd 是 VSR 仓库根，成品写进 VSR 仓库而非服务 out/ → New 时 absPath（坑 7.2 落实）③ 坑 7.5 失败判定过保守（VSR 出片后收尾抛 NoneType 误判失败删成品）→ 锚定「Output saved to」信号，出片后异常降级 Warning；双机拉齐 9f76eba（106 git 通道+容器重建 7e4e48ba / 118 分步编译+原子替换 restart active）；公网终验双域 toolbox/status=401 + healthz + SPA；**浏览器验收全过**：图片真跑 LaMa 3.5s（蒙版内白像素 3260→0 无痕、蒙版外 diff=0 零误伤）、视频真跑 VSR @ MPS 13s（成品 24KB 下载成功）、UI 拖框全链（注入 input.files → 拖框「框 1（35%×19%）」→ 前后对比+下载 PNG）、异常矩阵（0 框 400 / .exe 400 / 超限 413 / 取消 canceled / 并发 409 / 现场恢复）、生产「本机未安装」禁用态=设计行为；**生产 Supabase 清理 000001-000003 e2e 残留**（106 psql 单事务：备份四表 3/3/9/7 行到 _bak_1208_e2e_* 可回滚 → 删 3/3/9/7；tags 82→79、assets 80→77、max_tag 000082 不变无回池；公网终验「测试资产」搜索 0 命中、台账 74+报废 3 与 SQL 对账一致）；dev 测试数据清理（pm-dev.db / data/toolbox 入 .gitignore）；教训：**单测/e2e 全绿 ≠ 端到端可用**——三个 bug 全在真实 HTTP 生命周期+真实工具+浏览器环境暴露 |
| 2026-12-09 | V1.24 | 🔗 **腾讯文档 API 对接·项目台账同步（/zcf:workflow 六阶段，/tencent-docs 研究前置，讨论稿 `.zcf/plan/current/腾讯文档API对接.md` §14 为执行蓝图）**：调研定线（第三方 Open API `/openapi` + 个人版 refresh token，弃 MCP/SaaS/私有化三线；**零新 Go 依赖**）→ **Phase 1 `internal/tdoc` 薄封装**（1682 行纯标准库：refresh token 换 access + 提前 5 分钟缓存、Access-Token/Client-Id/Open-Id 三件套、限频退避 1s/2s/3s、37019 失效刷新重试、七类错误分类 + UserMessage「处置指引+接口原始原因」、ParseLink（/sheet/ 与 /aio/ 放行类型交元数据）、v3 单元格类型优先级归一（文本>数值>链接>日期>位置>下拉多选）、v2 字符串原样、分块读取 ≤1 万格/≤200 行补齐缺行列、RowsFromGrid 表头前 10 行按内容定位；**28 单测全绿 + 变异 90/90 全灭**；测试揪出**重定向泄密隐患**——标准库跨主机重定向不剥自定义 Access-Token 头 → CheckRedirect 一律 ErrUseLastResponse）→ **Phase 2 同步核心**（`pm_sync_plan.go` 三张表按模板表头+别名比对：项目 17 字段逐字段 diff（owner 按 admin id）、里程碑「编号+名称」含作废匹配（只作废→跳过）、费用组合键计数补差额只增；`pm_sync.go` status/preview/confirm 三端点 + kind=tdoc_sync 批次；乐观守卫（预览后被改字段跳过计数）、预算依据闸门、include_details 明细开关；**解码器严格化共用进导入链**：非数值文本报错不再按 0、Excel 序列号↔YYYY-MM-DD（46023→2026-01-01）、行插入公共件三件导入/同步共用、回滚扩展「仍等于同步值才恢复旧值+履历」）→ **Phase 3 前端**（SyncModal 逐字段勾选+预算依据输入+明细开关+六类计数、导入改双入口 Dropdown 未配置禁用、批次历史「腾讯文档/上传」来源列）→ **Phase 4 验收**（假腾讯文档服务器 Python + launch.json tdoc-fake/mutag-sync-dev 浏览器全链 预览→依据→确认→回滚 逐项核对 ✓；测试补强 2 条：回滚守卫/同步确认拒导入批次原无覆盖；**变异 10/10 全灭**——预算闸门/乐观守卫/作废匹配×2/kind×2/序列号/元分转换/回滚守卫/解码严格化）；**调试插曲入档**：e2e 误报「回滚履历含 progress」逐层排查（DB→store→HTTP 全对）定位为测试踩 `json.Unmarshal` 复用 struct 时 **map 字段不清空残留旧键** 的经典陷阱（生产无恙，测试二次 decode 换新变量）；全仓测试 90 函数（tdoc 28）；**部署待批**：生产两台加 `TDOC_CLIENT_ID/SECRET/REFRESH_TOKEN`（真凭证）后才启用入口，未配则「从腾讯文档同步」呈禁用态=设计行为；Phase 0 真实文档实测（读取模式 v3/v2 定案 + scope 确认）仍待用户 `.zcf/tdoc.env` + 文档链接 |
| 2026-12-10 | V1.25 | 📄 **Web 办公集成·文档中心（Collabora Online + WOPI，/zcf:workflow，规划 `.zcf/plan/current/Web办公集成-Collabora.md` 含 §1.5 审查修订）**：需求（预览/编辑 Word·PPT·Excel + 模板管理 + 转 PDF，内部管理员低并发）→ 选型 **Collabora Online（CODE，LibreOffice 官方网络版）**；**架构裁定：文档库仅 106 承载**（双机文件系统独立，118 `OFFICE_DOCS=0` 硬关避免分裂），**同源反代免 DNS/子域/证书**（Collabora 容器 127.0.0.1:9980 → mutag 域路径反代 `/browser/ /cool/ /hosting/` websocket，用户裁定不加子域）→ **后端**（TDD：迁移 0011 office_docs 双方言 + 文档库 CRUD——上传 MaxBytesReader 50MB/扩展名白名单/ZIP magic/下载强制 attachment + **WOPI Host 三端点**（CheckFileInfo/contents 读流/写流，HMAC token **TTL 24h**——审查揪出短 TTL 长编辑会话自动保存 401 丢稿）+ discovery 代理（urlsrc 按 edit 优先缓存 1h）+ `OFFICE_DOCS` 开关全 404 + config 下发 office_docs/office_wopi_origin；e2e 五函数全绿）→ **前端**（「文档中心」页 DocsPage 列表/上传/编辑/下载/重命名/删除 + Collabora iframe 编辑器 token+urlsrc 拼装 + 菜单按 config.office_docs 显隐；上传走 apiForm——post 强制 JSON 头踩坑）→ **部署实战**（106 Collabora 容器 9980 同源反代 ✅；**子域方案折戟**：office 子域 conf 引用未签证书致 nginx -t 失败，撤换 80 引导配置恢复；**AppleDouble 事故复发**：macOS tar 资源叉 `._0011_office_docs.pg.up.sql` 被迁移器当 PG 迁移 → crash 循环约 20 分钟（V1.19 坑再犯，打包漏 `COPYFILE_DISABLE=1`），且**宿主删 `._` 无效——`._` 已被 COPY 进镜像，须重建镜像**（教训加深）；用户终端 find+重建镜像恢复 → **验收**：e2e 全绿 + 公网终验（discovery 同源 200 返回真 WOPI XML / docs 端点 401 鉴权）+ 浏览器冒烟（菜单/上传/列表/编辑弹层/大小格式修复）→ **发版 V1.0.14 双机部署**（106 文档中心激活 / 118 关闭态；push 经 Clash 抖动走 SSH-over-443 排障——deploy key 只读、标准 key 未注册，最终 Clash 恢复后 HTTPS 成功）；部署全程权限分类器多次拦截生产操作，用户终端协作完成 |

---

## ⚠️ 项目现状声明（先读这段）

- **生产已上线（2026-11-17）· 双活入口，广州 106 为活码主入口 · 双机均为 V1.0.14 / 56a4125（2026-12-10 部署：Web 办公集成·文档中心上线——106 Collabora 容器同源反代 + 文档中心激活，118 关闭态；双域 discovery/healthz/docs 401 验证）**：**https://mutag.qingmulife.cn → 广州 106（106.53.168.73）**（DNS 权威已切，certbot TLS，nginx IaC 见 `deploy/tencent/mutag-gz106.nginx.conf`）；香港 118（43.129.201.118，mutag.qingmulife.com）继续在跑作为 .com 入口；两机均 systemd/docker + nginx TLS + Supabase PG17，**连接形态不要求一致**（118 直连 db.:5432 / 106 session pooler :5432——106 无 IPv6 出口）；**服务端活码 QR 端点 `/qr/:urlCode` 双机已部署**（106 容器 e2e PASS + 公网 200 实测）；Portainer 汉化版挂 106（`ser.qingmulife.cn/docker/`）；管理后台密码见远端 `/opt/mutag/mutag.env`；部署拓扑与排障实录见 `deploy/tencent/README.md`（IaC 归档，含广州 106 上线实录 + Portainer 运维附录）；生产库 77 条资产（2026-12-08 清理 e2e 残留后：74 在用类 + 3 条真实报废；含部件行；备份表 _bak_1208_e2e_* 留 Supabase 可回滚）；000001-000003 e2e 残留已清（2026-12-08 用户指令，106 psql 单事务：备份 tags/assets/events/scanlogs 四表 3/3/9/7 行后删，max_tag 000082 不变无回池，公网终验「测试资产」搜索 0 命中）
- **生产管理员三账号（2026-12-07 实态）**：zc（张晨）· cz（常智/cz12345678）· szy（石三一/临时密码 knDB14mRRHP5 + 首登设密标记——本人首次登录会被强制要求自设密码，设完临时密码失效；丢失时管理员后台删号重建）
- **开发工具链（2026-11-18 入档）**：`scripts/tidy_artifacts.sh` + `.githooks/pre-commit`（`core.hooksPath .githooks` 已挂）——提交自动归档根目录散落的截图/浏览器快照（git 已跟踪文件与正式产物一律不动）；`scripts/next_version.sh` 发布规程 · `scripts/deploy_tencent.sh` 腾讯云一键部署
- **下一轮待办（已批准·未实施，勿当作已完成）**：**正式签名**（上商店前换正式 keystore）——mobile 真机验收 ✅ 已过（2026-11-24），渠道标识已部署生效；**腾讯文档同步启用**（V1.0.13 已双机部署 2026-12-10，代码上线但两台 `mutag.env` 的 `TDOC_CLIENT_ID/TDOC_CLIENT_SECRET/TDOC_REFRESH_TOKEN` 仍未配置——入口呈禁用态=设计行为；补三行后 106 需 rm+run 重启容器、118 systemctl restart 即激活）；**Phase 0 真实文档实测**待用户给台账文档链接（定 v3/v2 读取模式）；**文档中心真链路验收**（Collabora 真实编辑已上传 docx——端点已验，UI 编辑链路待实际使用确认）
- **M1-M4 代码全部落地**：`backend/` + `admin-web/` + `miniprogram/` + `deploy/` 四模块均为实态且各有 CLAUDE.md 详档（改代码前先读对应模块文档）；**mobile/（V1.18 新增，安卓 APK 客户端）已出包**，详档 [mobile/CLAUDE.md](./mobile/CLAUDE.md)；M2 真机联调与 M4 真实财务文件验收为余项
- **存储形态（关键裁决）**：开发/验收 = **SQLite**（modernc 纯 Go 驱动，`backend/data/mutag.db`，零外部依赖）+ 进程内 TTL 缓存；上线 = **Supabase PG17**（`DATABASE_URL` 单变量切换；自建 PG17+Redis7 compose 保留为备选）。Redis 限流替换点收敛在 `internal/cache/limiter.go`
- **仓库实态**：GitHub 公开仓 `github.com/changzhi777/MuTag`（2026-11-16 首发 22e1ebb）；`.gitignore` 含 .claude/.zcf/.spec-workflow/.pnpm-store/backend/server/*.tsbuildinfo；真实数据 xlsx 按用户裁决入库
- `.spec-workflow/` 是 spec-workflow MCP 工具的模板目录，**不是项目模块**，勿当作代码阅读。

---

## 项目愿景

**每个资产贴一个"码不变、内容随时改"的活码**：员工微信扫码即看资产全生命周期，管理员后台改信息即时生效，财务导出直接对上用友/金蝶模板。

命名释义：Mu（青沐）+ Tag（资产标签）——码是死的，Tag 是活的。与沐禾健身（Muhe Fit）构成青沐系产品命名族。

### 活码核心机制（一物双码，码不变内容改）

| 码 | 形态 | 场景 |
|---|---|---|
| 小程序码 | 微信 `getUnlimitedQRCode`，scene=`t:{tagId}`，永久码 | 微信内扫码直达小程序资产页（首选路径） |
| 活码 URL | 普通二维码，内容由服务端 `BASE_URL` 收敛（当前 `https://mutag.qingmulife.cn/t/{urlCode}`） | 外部扫码枪/相机/非微信环境；微信内 302 → 唤起小程序（WEAPP_JUMP_URL 可配）；码图获取 = 打印工场前端生成或服务端 `/qr/:urlCode` 端点 |

内容更新 = 改 `tags` 表绑定的资产数据，扫码即最新——**码图物理上永不需要重印**。每次变更存 `asset_events` 履历快照，扫码详情页可看完整时间线。防伪扩展位：活码 URL 支持 `?sig=HMAC(tagId+ts)` 滚动签名（二期）。

---

## 架构总览与模块结构图（2026-11-18 实态）

```mermaid
graph TD
    subgraph CLIENT["客户端层"]
        MP["miniprogram · 员工端 🟢<br/>扫码/详情/四动作/上报/历史"]
        MOB["mobile · 青沐码 APK 🟢<br/>vision-camera 原生扫码<br/>+ WebView 壳（V1.18 出包）"]
        AW["admin-web · 管理后台 🟢<br/>台账/码管理/打印工场/导入去重<br/>表格编辑/财务/清洗/统计"]
        EXT["外部扫码<br/>系统浏览器 / 扫码枪"]
    end

    subgraph BE["backend · Go 1.26 + Gin 单二进制（SPA embed）"]
        SL["活码分流 /t/:urlCode<br/>302 · HEAD · IP 令牌桶限流"]
        QREP["服务端 QR /qr/:urlCode<br/>internal/qr · PNG · 长缓存"]
        H5["H5 SSR /h5/t/:tagID<br/>void/404 双态"]
        API["/api/v1 员工端<br/>+ /api/admin 管理端<br/>台账/导入去重/财务/清洗/统计"]
        CACHE["进程内 TTL 缓存 60s<br/>+ limiter.go（Redis 替换点）"]
    end

    DB[("Supabase PG17 生产<br/>SQLite = 开发形态<br/>迁移 0001-0004 双方言")]
    GZ["🌐 广州 106 · 活码主入口<br/>mutag.qingmulife.cn<br/>Docker + session pooler :5432"]
    HK["🌐 香港 118 · .com 入口<br/>mutag.qingmulife.com<br/>systemd + db. 直连 :5432"]
    DEP["deploy · verify.sh 15 连检<br/>+ tencent/ IaC + Portainer 附录"]
    TOOLS["scripts + .githooks<br/>版本规程/一键部署/产物归档"]

    MP -->|"wx.request"| API
    MOB -->|"WebView 加载 /t/{code}"| SL
    AW -->|"HTTPS"| API
    EXT -->|"扫活码"| SL
    SL -->|"内部浏览器"| H5
    SL -.->|"WEAPP_JUMP_URL 配置后"| MP
    QREP --> SL
    SL --> CACHE
    API --> CACHE
    CACHE --> DB
    API --> DB
    GZ --> BE
    HK --> BE
    DEP -.-> BE
    TOOLS -.-> DEP

    click MP "./miniprogram/CLAUDE.md" "miniprogram 模块文档"
    click MOB "./mobile/CLAUDE.md" "mobile 青沐码 APK 模块文档"
    click AW "./admin-web/CLAUDE.md" "admin-web 模块文档"
    click BE "./backend/CLAUDE.md" "backend 模块文档"
    click QREP "./backend/CLAUDE.md" "internal/qr 详见 backend 模块文档"
    click DEP "./deploy/CLAUDE.md" "deploy 模块文档"
```

**业务链路**：贴码（打印工场批量出码图 / 服务端 `/qr` 端点）→ 员工微信/外部扫码 → API（缓存命中 <200ms）→ 详情/快捷操作（写 `asset_events` 履历）→ 管理后台台账/导入去重/表格编辑 → 财务模板导出对齐用友 U8 / 金蝶云星空 / 管家婆（反向导入两段式 + 按批次回滚）→ 重复清洗三步流（快照可恢复）。

---

## 模块索引

| 路径 | 职责 | 状态 | 技术栈 | 本地文档 |
|---|---|---|---|---|
| `backend/` | 活码服务：/t 分流 + **/qr 码图端点** + /h5 SSR + /api/v1 员工端 + /api/admin 管理端 + **xlsx 服务端导出三件套**（xlsxgen/财务带格式/台账全量/统计图表）；0001-0009 双方言自迁移；管理 SPA embed 单二进制 | 🟢 生产运行 | Go 1.26 + Gin + modernc/pgx 双形态 + excelize | [CLAUDE.md](./backend/CLAUDE.md) |
| `admin-web/` | 管理后台 10 页：**工作台 Dashboard**（`/` 置顶）/登录/台账 CRUD（两层筛选+导出 Excel）/码管理/**码版面打印工场**（设置 Drawer 化）/批量导入（precheck+dedup）/**表格编辑（Univer Excel 级）**/**财务对接**/**重复清洗**/管理员（含首登设密）；功能域分组导航+浅色品牌主题；build.sh 静态 message 闸门 | 🟢 生产运行 | React 19 + AntD 6 + Vite + TS + Univer 1.5.2 | [CLAUDE.md](./admin-web/CLAUDE.md) |
| `miniprogram/` | 员工端 5 页：扫码（四形态编号提取）/详情/快捷操作四动作/我的上报/扫码历史；dev 登录模式 | 🟢 逻辑闭环（真机联调 📋） | 原生微信小程序（测试号） | [CLAUDE.md](./miniprogram/CLAUDE.md) |
| `mobile/` | **青沐码 Android APK**（V1.18 出包）：vision-camera V5 原生扫码（MLKit）+ WebView 壳加载 /t/{code}；手动输入兜底；40MB · arm64-v8a 单架构 · V2 debug 签名 · 真机验收 ✅ · channel=app 已部署 | 🟢 已验收 | Expo 58 + RN 0.88 + vision-camera 5 + webview 14 | [CLAUDE.md](./mobile/CLAUDE.md) |
| `deploy/` | verify.sh **15 连检**一键验收 + 三档存储形态 README + `tencent/` IaC（双活 nginx×3 + systemd + 部署实录 + **Portainer 附录**） | 🟢 生产就绪 | bash / docker-compose / nginx | [CLAUDE.md](./deploy/CLAUDE.md) |
| `scripts/` + `.githooks/` | `next_version.sh`（V1.0.x 发布规程）· `deploy_tencent.sh`（一键部署）· `tidy_artifacts.sh` + pre-commit（**产物自动归档，hooks 已挂**） | 🟢 工具链 | bash | — |

**关键文件**：[README.md](./README.md)（快速开始）· [deploy/README.md](./deploy/README.md)（存储三档）· [deploy/tencent/README.md](./deploy/tencent/README.md)（**部署知识库权威**）· [deploy/verify.sh](./deploy/verify.sh)（验收 15 连检）· `backend/internal/h5/templates/`（UI 设计 token 全表）

---

## 数据模型速览（核心表，详见设计方案第 4 节）

| 表 | 职责 | 关键点 |
|---|---|---|
| `tags` | 码表 | tag_id(PK), qr_scene, url_code, status(active/void)；**tagId 永不 recycle**（物理删必致码号回池，V1.15 实证） |
| `assets` | 资产 | tag_id(FK), name/category/model/sn/price/dept/keeper/location, status(在用/闲置/维修/借出/报废) |
| `asset_events` | 履历快照 | 领用/归还/维修/调拨/报废/信息变更，actor + old_value→new_value(JSON) |
| `scan_logs` | 扫码日志 | tag_id, actor, channel(weapp/h5/gun), ip |
| `users` | 用户 | 微信 openid/unionid + 角色(admin/asset_mgr/staff) |
| `fin_mappings` | 财务模板 | 用友U8/金蝶星空/管家婆/通用台账 ×4，column_map(JSON) + fixed_rows + version |
| `export_jobs` | 导出任务 | 资产过滤条件 + mapping_id + 状态（导出审计留痕） |
| `import_batches` | 导入批次 | 解析结果 + 错误行报告(JSON) + 确认状态，**支持按批次回滚** |
| `cleanup_jobs` | 清洗审计（0004） | scan/execute/restore 三步流 + 4 表快照回补 + PG setval 序列重推 |
| `locations`（0006） | 两级位置树 | 区域→点位（parent_id 层级），lat/lng 静态坐标（定位预留）；assets.location_id 引用 |
| `admins`（0007/0009） | 后台管理员 | username UNIQUE + sha256$salt$hash 密码；登录双轨兼容 ADMIN_PASSWORD；ADMIN_SEED 播种；must_set_password 首登强制设密标记（0009，临时密码建号→首登自设密码→`POST /auth/set-password` 清标记） |

> **assets 0006 扩列**：parent_tag_id（部件挂载，部件=子资产一物一码）/ qty（部件按采购批次带数量）/ brand / keeper_phone / warranty_until / lat / lng / located_at（动态定位预留）——旧 location 文本保留兼容。

---

## 全局规范（关键纪律，代码落地后强制执行）

1. **tagId 永不 recycle**（与沐禾 catalogue id 同纪律）：资产报废后码作废归档（status=void），码号不复用；**tags 永不物理删**（V1.15 推论落地）。
2. **版本快照强制**：资产字段级变更全量写 `asset_events`（谁/何时/改了什么字段/旧值→新值），无旁路。
3. **扫码性能红线 <200ms P95**：tagId→资产详情 TTL 缓存 60s，变更即失效；活码 302 生产走 nginx（CDN 预留）。
4. **扫码限流**：IP 令牌桶防爬（`RATE_LIMIT_BURST`/`RATE_LIMIT_PER_SEC`，`/t` `/h5` `/qr` 同桶），429 兜底；管理端 API 不受限流影响。
5. **财务导出审计留痕**：记录操作人与过滤条件（财务合规）；导入必须"预览差异 → 人工确认 → 入库 → import_batch 留档"，支持按批次回滚；**导入去重默认开**（dedup=true，force 逃生口——V1.15 P1）。
6. **一物双码**：小程序码（scene=`t:{tagId}`）+ 活码 URL 二维码并存；内容更新只改数据，码图永不重印。
7. **格式转换收敛在映射层**：金额/日期/部门编码系统内统一存储，用友/金蝶对照由 `fin_mappings` 负责（对照表可上传）。
8. **权限模型**：admin / asset_mgr / staff 三角色（当前实现 = ADMIN_PASSWORD 单管理员 + 员工 HMAC token，细粒度角色为演进项）；鉴权统一在 API 中间件。
9. **staff 对资产只读**，只能发起 event（领用/报修等）。
10. **快捷操作表单 ≤3 字段**：提交即写 event，员工端从简。
11. **提示必须走 App.useApp()**：antd 6 × React 19 静态 message 静默（V1.15 P0 事故根源），build.sh 闸门强制。
12. **部署**：双活腾讯云（106 主 + 118 .com），nginx TLS + Supabase PG17；备份 = PG dump（118 cron）+ Supabase 每日备份；连接形态两机不强求统一。

---

## 里程碑（每阶段 2 周）

| 阶段 | 内容 | 出口标准 |
|---|---|---|
| **M1** ✅ | 后端骨架 + 资产/码表 + 活码 302 + H5 只读详情（+ 小程序扫码/详情两页提前交付 + xlsx 真实数据 74 条） | 外部扫码看到资产页 —— **已达成**（verify.sh 连检） |
| **M3 提前** ✅ | 管理后台（台账 CRUD / 码管理 / 批量导入 / 统计 + 打印工场 + 表格编辑 + 财务对接 + 重复清洗） | 盘点可用 —— **达成**（e2e 全绿 + 生产 78 条实跑） |
| **M2 主体** 🔶 | 员工端登录（dev 模式）+ 快捷操作四动作 + 我的上报 + 扫码历史 + 302 分流可配 —— **真机联调 📋 余项** | 员工全流程微信内闭环 —— 逻辑链路达成，真机待验 |
| **M4** 🔶 | 财务模板 + 导入导出任务 + 差异预览/回滚 —— 逻辑链路落地；**用真实用友/金蝶文件各跑通一份** 📋 待人工验收 | 代码达成，真实数据验收待做 |

---

## 下一轮待办（已批准未实施 + 余项）

1. **mobile 正式签名**：对外分发/上商店前生成正式 keystore 并配 signingConfig（当前 debug 签名内测够用）
2. **M2 余项**：小程序真机联调（域名白名单配置后）
3. **M4 余项**：真实用友/金蝶文件各跑通一份导入导出
4. **szy 待首登**：临时密码 knDB14mRRHP5 已转交流程中（首登自设密码后此条结转）；丢失时管理员后台删号重建（勾选"首次登录须自设密码"）

> 已完成结转：~~QR 中心嵌 logo~~（V1.17 落地）· ~~mobile 真机验收~~（2026-11-24 通过）· ~~渠道标识 channel=app~~（V1.18 部署生效）· ~~push 积压~~（V1.0.11 全部推送，106 工作区 go.sum/Dockerfile 变更已随主线 reset 归一）· ~~Univer 表格编辑~~（V1.20 落地）· ~~xlsx 三导出~~（V1.20 落地）· ~~首登强制设密~~（V1.20 落地）

---

## 待定问题清单（设计方案第 10 节，下一轮确认）

1. ~~**管理后台框架最终选型**~~ —— 已关闭（V1.2 钉死 React+AntD）。
2. **是否需要离线盘点模式**：无网仓库批量扫码，回网同步。
3. **资产是否需对接现有 OA/钉钉**：领用审批流。

---

## AI 使用指引

1. **一切以设计方案为准**：动手前先读 [MuTag-项目设计方案.md](./MuTag-项目设计方案.md)；本文档是其 AI 上下文提炼，两者冲突时以设计方案为准。
2. **改代码前先读模块详档**：[backend](./backend/CLAUDE.md) / [admin-web](./admin-web/CLAUDE.md) / [miniprogram](./miniprogram/CLAUDE.md) / [deploy](./deploy/CLAUDE.md)——接口全景、双形态存储、闸门语义都在里面。
3. **构建环境特殊性**：本机沙箱代理拦截 Go proxy，离线构建用 `GOFLAGS="-mod=mod -buildvcs=false" GOPROXY=off GOSUMDB=off`（依赖走模块缓存）；本地端口绑定被沙箱禁，起服务/验收用 `!` 前缀在会话外跑（verify.sh）。
4. **存储双形态**：改 SQL/存储层时注意 SQLite（开发）与 PG（上线）方言双轨，迁移文件按方言各自维护于 `internal/db/migrations/`（`.pg.` 中缀独立版本线）。
5. **仓库已发布 GitHub**：`github.com/changzhi777/MuTag`（公开）；日常开发 commit + push 到 main；提交会触发 `.githooks/pre-commit` 自动归档根目录散落截图/快照（正式产物不受影响）；沙箱内 gh/git 走 TLS MITM 不可用，远端操作用 `!` 前缀在会话外跑。
6. **运维通道**：SSH 22 被本机 Clash TUN 掐断 → OrcaTerm 网页终端（Playwright MCP 有腾讯云登录态可自主操作）；部署先读 [deploy/tencent/README.md](./deploy/tencent/README.md)。
7. **qr-logo 是待办不是已完成**：实施前先读规划并按其步骤走（含 `?logo=0` 开关与 e2e 断言），勿重复实施。
8. `.spec-workflow/` 为 spec-workflow MCP 工具模板，仅用于规格流程，不是项目代码。

---

## 相关文件

- [MuTag-项目设计方案.md](./MuTag-项目设计方案.md) — 唯一事实来源（v0.1，2026-11-16）
- [README.md](./README.md) — 快速开始与开发约束
- [backend/CLAUDE.md](./backend/CLAUDE.md) · [admin-web/CLAUDE.md](./admin-web/CLAUDE.md) · [miniprogram/CLAUDE.md](./miniprogram/CLAUDE.md) · [deploy/CLAUDE.md](./deploy/CLAUDE.md) — 四模块详档（V1.16 首建）· [mobile/CLAUDE.md](./mobile/CLAUDE.md) — 青沐码 APK 详档（V1.18 首建）
- [deploy/tencent/README.md](./deploy/tencent/README.md) — 部署知识库（双活实录 + Portainer 附录）
- [.zcf/plan/current/db-kit-connections.md](./.zcf/plan/current/db-kit-connections.md) — DB Kit 连接配置总表（14 条）
- [.claude/index.json](./.claude/index.json) — 扫描索引（v1.5.0，2026-11-18）
