// Package api HTTP 路由与处理器：活码 302 分流、H5 详情、JSON API、健康检查。
package api

import (
	"context"
	"database/sql"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/adminui"
	"mutag/backend/internal/cache"
	"mutag/backend/internal/h5"
	"mutag/backend/internal/repo"
	"mutag/backend/internal/tdoc"
	"mutag/backend/internal/toolbox"
)

// Deps API 层依赖集合。
type Deps struct {
	DB               *sql.DB
	Store            *repo.Store
	Cache            *cache.TTLCache
	Limiter          *cache.Limiter // 扫码限流（nil = 关闭；纪律 4）
	H5               *h5.Renderer
	AdminPassword    string           // 管理后台密码（空 = 免鉴权）
	BaseURL          string           // 活码对外域名（下发前端构造码内容）
	WechatAppID      string           // 小程序 AppID（空 = dev 模式登录）
	WechatSecret     string           // 小程序 AppSecret
	TokenSecret      string           // 小程序会话 token 签名密钥
	WeappJumpURL     string           // 活码 302 微信内跳转目标（配置后启用小程序唤起）
	Toolbox          *toolbox.ToolBox // 工具箱（本机外接去水印工具；nil = 未启用，端点 503）
	TDoc             *tdoc.Client     // 腾讯文档 Open API 客户端（项目台账同步；nil = 未配置，入口禁用）
	OfficeDocs       bool             // Web 办公集成（Collabora WOPI 文档中心；false = 全部端点 404）
	OfficeDir        string           // 文档落盘目录（106: /opt/mutag/data/docs）
	OfficeWOPIOrigin string           // Collabora 对外地址（https://office.qingmulife.cn），拼 WOPISrc 用
	OfficeMaxMB      int              // 上传硬上限 MB（缺省 50）
}

// rateLimit 扫码限流中间件：按 ClientIP 令牌桶（活码/H5 匿名扫码无 openid）。
func rateLimit(l *cache.Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if l == nil || l.Allow(c.ClientIP()) {
			c.Next()
			return
		}
		c.String(http.StatusTooManyRequests, "429: 扫码过于频繁，请稍后再试")
		c.Abort()
	}
}

// NewRouter 注册全部路由。
func NewRouter(d Deps) *gin.Engine {
	// 内置财务模板 / 项目字典幂等播种（生产启动 / e2e 建路由均触发，保证模板与字典选项可用）
	if d.DB != nil && d.Store != nil {
		if err := repo.EnsureFinDefaults(context.Background(), d.DB); err != nil {
			log.Printf("seed fin defaults: %v", err)
		}
		if err := repo.EnsurePmDictDefaults(context.Background(), d.DB); err != nil {
			log.Printf("seed pm dict defaults: %v", err)
		}
	}

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/healthz", health(d))
	r.HEAD("/healthz", health(d))

	// 根路径落地页 + NoRoute 友好兜底（API 路径保持 JSON 语义）
	r.GET("/", d.H5.HomeHandler())
	r.NoRoute(d.H5.NotFoundHandler())

	// 活码分流器：码不变，目标可换（HEAD 兼容扫码枪探测）；限流防爬（纪律 4）
	r.GET("/t/:urlCode", rateLimit(d.Limiter), resolve(d))
	r.HEAD("/t/:urlCode", rateLimit(d.Limiter), resolve(d))

	// H5 只读详情页（同一限流桶——爬虫可绕过 302 直打 H5）
	r.GET("/h5/t/:tagID", rateLimit(d.Limiter), d.H5.DetailHandler(d.Store.Tags(), d.Store.Assets(), d.Store.Events(), d.Store.Locations()))

	// 活码 QR 图端点：服务端渲染活码 URL 的 PNG（公开 + 限流 + HEAD 兼容）
	r.GET("/qr/:urlCode", rateLimit(d.Limiter), d.qrPNG)
	r.HEAD("/qr/:urlCode", rateLimit(d.Limiter), d.qrPNG)

	// JSON API（小程序数据源）
	r.GET("/api/v1/assets/:tagID", assetDetail(d))

	// 小程序员工端（登录/身份/快捷操作/我的上报）
	mp := r.Group("/api/v1")
	{
		mp.POST("/auth/login", d.mpLogin)
		authed := mp.Group("", userAuth(d.TokenSecret))
		authed.GET("/auth/me", d.mpMe)
		authed.GET("/auth/my-events", d.mpMyEvents)
		authed.POST("/assets/:tagID/actions", d.mpAction)
	}

	// 管理后台 API（鉴权除 login 外全覆盖）
	admin := r.Group("/api/admin")
	{
		admin.POST("/login", adminLogin(d.AdminPassword, d.Store))
		authed := admin.Group("", adminAuth(d.AdminPassword, d.Store))
		authed.GET("/assets", d.listAssets)
		authed.POST("/assets", d.createAsset)
		authed.PUT("/assets/:tagID", d.updateAsset)
		authed.GET("/config", d.appConfig)
		authed.GET("/tags", d.listTags)
		authed.GET("/tags/scan-stats", d.scanStats)
		authed.POST("/tags/:tagID/void", d.voidTag)
		authed.POST("/import", d.importAssets)
		authed.POST("/import/precheck", d.importPrecheck)

		// P2 存量重复清洗（规划：.claude/plan/db-import-clean-dedupe.md 阶段 3）
		cleanup := authed.Group("/cleanup")
		{
			cleanup.POST("/scan", d.cleanupScan)
			cleanup.POST("/execute", d.cleanupExecute)
			cleanup.GET("/jobs", d.cleanupJobs)
			cleanup.POST("/jobs/:jobID/restore", d.cleanupRestore)
		}

		// 0006 位置管理（两级树）
		loc := authed.Group("/locations")
		{
			loc.GET("", d.listLocations)
			loc.POST("", d.createLocation)
			loc.PUT("/:id", d.updateLocation)
			loc.DELETE("/:id", d.deleteLocation)
		}

		// 0007 管理员管理
		admins := authed.Group("/admins")
		{
			admins.GET("", d.listAdmins)
			admins.POST("", d.createAdmin)
			admins.PUT("/:id", d.updateAdmin)
			admins.DELETE("/:id", d.deleteAdmin)
		}
		authed.GET("/assets/export.xlsx", d.exportAssets)

		authed.GET("/stats", d.stats)
		authed.GET("/stats/report.xlsx", d.statsReport)
		authed.POST("/auth/set-password", d.setOwnPassword)
		authed.GET("/me", adminMe())

		// M4 财务对接：模板 / 导出审计 / 导入预览确认回滚
		fin := authed.Group("/fin")
		{
			fin.GET("/mappings", d.listMappings)
			fin.PUT("/mappings/:mappingID", d.updateMapping)
			fin.POST("/export", d.exportRows)
			fin.POST("/export/file", d.exportFile)
			fin.GET("/export/jobs", d.listExportJobs)
			fin.POST("/import/preview", d.importPreview)
			fin.GET("/import/batches", d.listBatches)
			fin.POST("/import/batches/:batchID/confirm", d.confirmBatch)
			fin.POST("/import/batches/:batchID/rollback", d.rollbackBatch)
		}

		// 0010 项目管理：全公司可见，按账号项目角色限编辑（权限在各处理器内逐接口校验）
		pm := authed.Group("/pm")
		{
			pm.GET("/dashboard", d.pmDashboard)
			pm.GET("/alerts", d.pmAlerts)
			pm.GET("/projects", d.pmProjectList)
			pm.POST("/projects", d.pmProjectCreate)
			pm.GET("/projects/:id", d.pmProjectGet)
			pm.PUT("/projects/:id", d.pmProjectUpdate)
			pm.GET("/projects/:id/milestones", d.pmMilestoneList)
			pm.POST("/projects/:id/milestones", d.pmMilestoneCreate)
			pm.GET("/projects/:id/expenses", d.pmExpenseListByProject)
			pm.POST("/projects/:id/expenses", d.pmExpenseCreate)
			pm.GET("/projects/:id/events", d.pmEventList)
			pm.PUT("/milestones/:id", d.pmMilestoneUpdate)
			pm.DELETE("/milestones/:id", d.pmMilestoneVoid)
			pm.GET("/timeline", d.pmTimeline)
			pm.GET("/export.xlsx", d.pmExportXLSX)
			pm.POST("/import/preview", d.pmImportPreview)
			pm.GET("/import/batches", d.pmImportBatches)
			pm.POST("/import/batches/:batchID/confirm", d.pmImportConfirm)
			pm.POST("/import/batches/:batchID/rollback", d.pmImportRollback)
			pm.GET("/expenses", d.pmExpenseList)
			pm.PUT("/expenses/:id", d.pmExpenseUpdate)
			pm.DELETE("/expenses/:id", d.pmExpenseVoid)
			pm.GET("/snapshots", d.pmSnapshotList)
			pm.POST("/snapshots", d.pmSnapshotCreate)
			pm.GET("/snapshots/:period", d.pmSnapshotGet)
			pm.GET("/dicts", d.pmDictList)
			pm.PUT("/dicts/:type", d.pmDictUpsert)
			pm.GET("/sync/status", d.pmSyncStatus)
			pm.POST("/sync/preview", d.pmSyncPreview)
			pm.POST("/sync/batches/:batchID/confirm", d.pmSyncConfirm)
		}

		// Web 办公集成（Collabora WOPI，V1.25）：文档库 CRUD 仅管理员；WOPI 由 Collabora
		// 回调（access_token 鉴权，不走 Bearer），开关关闭时处理器统一 404。
		office := authed.Group("/office")
		{
			office.GET("/docs", d.officeList)
			office.POST("/docs", d.officeUpload)
			office.PUT("/docs/:id", d.officeRename)
			office.DELETE("/docs/:id", d.officeDelete)
			office.GET("/docs/:id/download", d.officeDownload)
			office.GET("/docs/:id/token", d.officeToken)
			office.GET("/discovery", d.officeDiscovery)
		}
		wopi := r.Group("/wopi")
		{
			wopi.GET("/files/:id", d.wopiFileInfo)
			wopi.GET("/files/:id/contents", d.wopiGetContents)
			wopi.POST("/files/:id/contents", d.wopiPutContents)
		}

		// 工具箱（规划 .claude/plan/toolbox-watermark.md）：工具探测 + 去水印（图片同步 / 视频异步）。
		// 工具只装在开发机，未启用环境 status 双 false、其余 503——前端呈不可用禁用态。
		tb := authed.Group("/toolbox")
		{
			tb.GET("/status", d.toolboxStatus)
			tb.POST("/image/remove", d.toolboxImageRemove)
			vj := tb.Group("/video/jobs")
			{
				vj.GET("", d.toolboxVideoJobs)
				vj.POST("", d.toolboxVideoCreate)
				vj.GET("/:jobID", d.toolboxVideoStatus)
				vj.POST("/:jobID/cancel", d.toolboxVideoCancel)
				vj.GET("/:jobID/result", d.toolboxVideoResult)
			}
		}
	}

	// 管理后台 SPA（构建产物内嵌）
	adminui.Register(r)

	return r
}
