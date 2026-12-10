// Package config 环境变量配置加载（stdlib 实现，零额外依赖）。
package config

import (
	"os"
	"strconv"
)

// Config 服务运行配置。
type Config struct {
	ListenAddr    string  // HTTP 监听地址
	SQLitePath    string  // SQLite 库文件路径（M1 开发形态）
	BaseURL       string  // 活码对外域名（如 https://mu.qingmu.cn）
	AdminPassword string  // 管理后台密码（空 = 本地开发免鉴权）
	WechatAppID   string  // 小程序 AppID（空 = dev 模式，openid 为 mock）
	WechatSecret  string  // 小程序 AppSecret
	TokenSecret   string  // 小程序会话 token 签名密钥
	WeappJumpURL  string  // 活码 302 微信内跳转目标（M2 配置后启用小程序唤起）
	RateBurst     float64 // 扫码限流桶容量（突发上限；<=0 关闭限流，纪律 4）
	RatePerSec    float64 // 扫码限流每秒回填令牌数
	DatabaseURL   string  // PG 连接串（有值 = 上线形态；空 = SQLite 开发形态）
	AdminSeed     string  // 首个管理员播种（username:password[:显示名]；admins 空时生效）

	// 工具箱（规划 .claude/plan/toolbox-watermark.md）：本机外接去水印工具。
	// 带路径的项允许 ~ 前缀（toolbox.New 统一展开）；工具只在开发机安装，
	// 未安装环境由探测呈现「不可用」禁用态（设计行为，非缺陷）。
	ToolboxIOPaint         string  // 图片去水印可执行文件
	ToolboxVSRPython       string  // 视频去字幕解释器
	ToolboxVSRRepo         string  // VSR 仓库根（exec 的 cwd，必须）
	ToolboxWorkdir         string  // 任务工作目录
	ToolboxMaxImageMB      int     // 图片上传硬上限
	ToolboxMaxVideoMB      int     // 视频上传硬上限
	ToolboxImageTimeoutSec int     // 图片同步处理超时
	ToolboxVideoTimeoutSec int     // 视频任务超时（兜底防僵尸进程）
	ToolboxRetentionHours  float64 // 任务目录保留时长（sweeper 依据）

	// 腾讯文档开放平台（项目台账同步）：三者齐备才启用；BaseURL 验收时可指向本地假服务器。
	TDocClientID     string
	TDocClientSecret string
	TDocRefreshToken string
	TDocBaseURL      string // 缺省 https://docs.qq.com
	TDocReadMode     string // v3（缺省）| v2：在线表格读取方式，实测后钉死

	// Web 办公集成（Collabora WOPI 文档中心）：OFFICE_DOCS=1 才启用（文档库仅 106 承载）。
	OfficeDocs       bool   // env OFFICE_DOCS=1
	OfficeDir        string // 文档落盘目录
	OfficeWOPIOrigin string // Collabora 对外地址（拼 WOPISrc）
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

// Load 从环境变量读取配置，缺省值面向本地开发。
func Load() Config {
	return Config{
		ListenAddr:    envOr("LISTEN_ADDR", ":8080"),
		SQLitePath:    envOr("SQLITE_PATH", "data/mutag.db"),
		BaseURL:       envOr("BASE_URL", "http://localhost:8080"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		AdminSeed:     envOr("ADMIN_SEED", ""),
		WechatAppID:   os.Getenv("WECHAT_APPID"),
		WechatSecret:  os.Getenv("WECHAT_SECRET"),
		TokenSecret:   envOr("TOKEN_SECRET", "dev-token-secret-change-me"),
		WeappJumpURL:  envOr("WEAPP_JUMP_URL", ""),
		RateBurst:     envFloat("RATE_LIMIT_BURST", 30),
		RatePerSec:    envFloat("RATE_LIMIT_PER_SEC", 5),
		DatabaseURL:   os.Getenv("DATABASE_URL"),

		ToolboxIOPaint:         envOr("TOOLBOX_IOPAINT", "~/.venvs/iopaint/bin/iopaint"),
		ToolboxVSRPython:       envOr("TOOLBOX_VSR_PYTHON", "~/.venvs/vsr/bin/python"),
		ToolboxVSRRepo:         envOr("TOOLBOX_VSR_REPO", "~/tools/video-subtitle-remover"),
		ToolboxWorkdir:         envOr("TOOLBOX_WORKDIR", "data/toolbox"),
		ToolboxMaxImageMB:      envInt("TOOLBOX_MAX_IMAGE_MB", 30),
		ToolboxMaxVideoMB:      envInt("TOOLBOX_MAX_VIDEO_MB", 500),
		ToolboxImageTimeoutSec: envInt("TOOLBOX_IMAGE_TIMEOUT_SEC", 120),
		ToolboxVideoTimeoutSec: envInt("TOOLBOX_VIDEO_TIMEOUT_SEC", 10800),
		ToolboxRetentionHours:  envFloat("TOOLBOX_RETENTION_HOURS", 24),

		TDocClientID:     os.Getenv("TDOC_CLIENT_ID"),
		TDocClientSecret: os.Getenv("TDOC_CLIENT_SECRET"),
		TDocRefreshToken: os.Getenv("TDOC_REFRESH_TOKEN"),
		TDocBaseURL:      envOr("TDOC_BASE_URL", "https://docs.qq.com"),
		TDocReadMode:     envOr("TDOC_READ_MODE", "v3"),

		OfficeDocs:       os.Getenv("OFFICE_DOCS") == "1",
		OfficeDir:        envOr("OFFICE_DOCS_DIR", "data/docs"),
		OfficeWOPIOrigin: envOr("OFFICE_WOPI_ORIGIN", ""),
	}
}
