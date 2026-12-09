// Package tdoc 腾讯文档开放平台 Open API 的最小只读封装（项目台账同步用）。
// 只做四件事：凭证续期、统一请求头与错误分类、在线表格按范围读取、网格转成按表头的行。
// 不向腾讯文档写任何数据。文本到数字或日期的解析也不在这里做——那要按字段决定，
// 在这里统一转换会把「00123」这类文本改成数字。
package tdoc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL 腾讯文档开放平台地址（验收时可指向本地假服务器）。
const DefaultBaseURL = "https://docs.qq.com"

const (
	tokenSkew    = 5 * time.Minute // 距到期不足这么久就提前换新 token
	maxRetries   = 3               // 限频时的重试上限
	maxCells     = 10000           // 单次范围读取的单元格上限（接口约束）
	maxChunkRows = 200             // 单次范围读取的行数上限
)

// 业务码：v2 的 ret 与 v3 的 code 共用同一套数值。
const (
	codeRateLimited     = 400007
	codeNotFound        = 400003
	codePermission      = 400005
	codeUnauthenticated = 400006
	codeTokenExpired    = 37019
	codeBadAccessToken  = 10313
	codeBadClientID     = 10302
	codeBadOpenID       = 10303
)

// Mode 在线表格的读取方式。
type Mode string

const (
	ModeV3 Mode = "v3" // /openapi/spreadsheet/v3：单元格带类型
	ModeV2 Mode = "v2" // /openapi/sheetbook/v2：单元格全是字符串
)

// Config 构造参数。
type Config struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	RefreshToken string
	Mode         Mode         // 缺省 v3
	HTTP         *http.Client // 缺省 30 秒超时的客户端
}

// 错误分类：调用方用 errors.Is 判断，用 UserMessage 取给用户看的文案。
var (
	ErrNotConfigured = errors.New("tdoc: 未配置腾讯文档凭证")
	ErrAuth          = errors.New("tdoc: 授权无效")
	ErrPermission    = errors.New("tdoc: 无权限")
	ErrRateLimited   = errors.New("tdoc: 触发限频")
	ErrUnavailable   = errors.New("tdoc: 连不上腾讯文档")
	ErrNotFound      = errors.New("tdoc: 资源不存在")
	ErrLayout        = errors.New("tdoc: 文档结构不符")
)

// APIError 其余的业务错误；Code 是 v2 的 ret 或 v3 的 code，非 JSON 响应时是 HTTP 状态的负值。
type APIError struct {
	HTTP int
	Code int
	Msg  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("tdoc: http=%d code=%d msg=%s", e.HTTP, e.Code, e.Msg)
}

// Client 腾讯文档 Open API 客户端；零值与未配齐凭证的实例都不可用（Enabled 为 false）。
type Client struct {
	http         *http.Client // 测试注入走 Config.HTTP；已关掉重定向跟随
	baseURL      string
	clientID     string
	clientSecret string
	refreshToken string
	mode         Mode
	now          func() time.Time
	sleep        func(ctx context.Context, d time.Duration) error

	mu        sync.Mutex
	access    string
	openID    string
	expiresAt time.Time
}

// New 构造客户端。
func New(cfg Config) *Client {
	c := &Client{
		baseURL:      strings.TrimRight(cfg.BaseURL, "/"),
		clientID:     cfg.ClientID,
		clientSecret: cfg.ClientSecret,
		refreshToken: cfg.RefreshToken,
		mode:         cfg.Mode,
		now:          time.Now,
		sleep:        sleepContext,
	}
	if c.baseURL == "" {
		c.baseURL = DefaultBaseURL
	}
	if c.mode == "" {
		c.mode = ModeV3
	}
	hc := http.Client{Timeout: 30 * time.Second}
	if cfg.HTTP != nil {
		hc = *cfg.HTTP
	}
	// 请求头里带着 access token、授权接口的查询串里带着密钥，而标准库跨主机重定向时不剥自定义请求头：
	// 一律不跟随重定向，由调用方看到 3xx 后报错。
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &hc
	return c
}

// Enabled 三项凭证是否齐备。
func (c *Client) Enabled() bool {
	return c != nil && c.clientID != "" && c.clientSecret != "" && c.refreshToken != ""
}

// Mode 读取方式。
func (c *Client) Mode() Mode { return c.mode }

// token 取可用的 access token 与其 Open ID；缓存将过期时用 refresh token 换新。
func (c *Client) token(ctx context.Context) (access, openID string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.access != "" && c.now().Before(c.expiresAt) {
		return c.access, c.openID, nil
	}
	access, openID, expiresIn, err := c.refresh(ctx)
	if err != nil {
		return "", "", err
	}
	c.access, c.openID = access, openID
	c.expiresAt = c.now().Add(time.Duration(expiresIn)*time.Second - tokenSkew)
	return access, openID, nil
}

// refresh 用 refresh token 换 access token。失败原因只带回错误码与描述，不带请求参数。
func (c *Client) refresh(ctx context.Context) (access, openID string, expiresIn int64, err error) {
	query := url.Values{
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"grant_type":    {"refresh_token"},
		"refresh_token": {c.refreshToken},
	}
	body, status, err := c.send(ctx, "/oauth/v2/token", query, nil)
	if err != nil {
		return "", "", 0, fmt.Errorf("%w: 授权服务（%v）", ErrUnavailable, err)
	}
	var tok struct {
		AccessToken      string `json:"access_token"`
		ExpiresIn        int64  `json:"expires_in"`
		UserID           string `json:"user_id"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Ret              int    `json:"ret"`
		Msg              string `json:"msg"`
	}
	_ = json.Unmarshal(body, &tok)
	switch {
	case status >= 500:
		return "", "", 0, fmt.Errorf("%w: 授权服务 HTTP %d", ErrUnavailable, status)
	case status >= 300 && status < 400:
		return "", "", 0, fmt.Errorf("%w: %s", ErrUnavailable, redirectHint("授权服务", status))
	case status >= 400 || tok.AccessToken == "":
		why := "HTTP " + strconv.Itoa(status)
		for _, s := range []string{tok.ErrorDescription, tok.Error, tok.Msg} {
			if s != "" {
				why = s
				break
			}
		}
		return "", "", 0, fmt.Errorf("%w: %s", ErrAuth, why)
	}
	return tok.AccessToken, tok.UserID, tok.ExpiresIn, nil
}

// redirectHint 不跟随重定向时给用户的说明：多半是接口地址少写了协议或写错了主机。
func redirectHint(who string, status int) string {
	return fmt.Sprintf("%s返回了重定向（HTTP %d），请检查 TDOC_BASE_URL 是否写对", who, status)
}

// invalidate 丢弃缓存的 token，下次请求前重新换取。
func (c *Client) invalidate() {
	c.mu.Lock()
	c.access = ""
	c.mu.Unlock()
}

// envelope Open API 的响应信封：v2 用 ret / msg，v3 出错时用 code / message。
type envelope struct {
	Ret     int             `json:"ret"`
	Msg     string          `json:"msg"`
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// do 调用一次 Open API，返回信封里的 data（没有 data 时返回整个响应体）。
// 限频按退避重试；token 失效时刷新一次再重试。
func (c *Client) do(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if !c.Enabled() {
		return nil, ErrNotConfigured
	}
	refreshed := false
	for attempt := 0; ; attempt++ {
		access, openID, err := c.token(ctx)
		if err != nil {
			return nil, err
		}
		body, status, err := c.send(ctx, path, query, map[string]string{
			"Access-Token": access, "Client-Id": c.clientID, "Open-Id": openID,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		var env envelope
		_ = json.Unmarshal(body, &env)
		switch {
		case status == http.StatusTooManyRequests || env.Ret == codeRateLimited:
			if attempt >= maxRetries {
				return nil, fmt.Errorf("%w: 已重试 %d 次", ErrRateLimited, maxRetries)
			}
			if err := c.sleep(ctx, time.Duration(attempt+1)*time.Second); err != nil {
				return nil, err
			}
		case env.Ret == codeTokenExpired && !refreshed:
			refreshed = true
			c.invalidate()
		default:
			if err := classify(status, env); err != nil {
				return nil, err
			}
			if len(env.Data) > 0 && string(env.Data) != "null" {
				return env.Data, nil
			}
			return body, nil
		}
	}
}

// classify 把非成功响应归到错误分类里；成功返回 nil。
func classify(status int, env envelope) error {
	code, msg := env.Ret, env.Msg
	if code == 0 && status >= http.StatusBadRequest {
		code, msg = env.Code, env.Message
	}
	if code == 0 && status >= http.StatusBadRequest {
		code, msg = -status, "HTTP "+strconv.Itoa(status)
	}
	if code == 0 && status >= http.StatusMultipleChoices && status < http.StatusBadRequest {
		return &APIError{HTTP: status, Code: -status, Msg: redirectHint("接口", status)}
	}
	switch code {
	case 0:
		return nil
	case codeNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, msg)
	case codePermission:
		return fmt.Errorf("%w: %s", ErrPermission, msg)
	case codeUnauthenticated, codeTokenExpired, codeBadAccessToken, codeBadClientID, codeBadOpenID:
		return fmt.Errorf("%w: %s", ErrAuth, msg)
	}
	return &APIError{HTTP: status, Code: code, Msg: msg}
}

// send 发出 GET 请求并读回响应体。网络错误只保留底层原因：*url.Error 的文本带着完整 URL，
// 而授权接口的 URL 里有密钥。
func (c *Client) send(ctx context.Context, path string, query url.Values, headers map[string]string) ([]byte, int, error) {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// sleepContext 可被取消的等待。
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// guidance 一类错误的处置指引；包装在错误里的原始说明会附在指引后面，便于排查。
type guidance struct {
	sentinel error
	text     string
}

var userGuidance = []guidance{
	{ErrNotConfigured, "未配置腾讯文档凭证（TDOC_CLIENT_ID / TDOC_CLIENT_SECRET / TDOC_REFRESH_TOKEN）"},
	{ErrUnavailable, "连不上腾讯文档服务，请检查服务器网络后重试"},
	{ErrAuth, "腾讯文档授权无效或已过期，请更新 TDOC_REFRESH_TOKEN"},
	{ErrPermission, "没有权限访问该腾讯文档：请确认授权账号能打开它，且应用已获得对应权限"},
	{ErrNotFound, "找不到该文档，请检查腾讯文档链接是否完整"},
	{ErrRateLimited, "腾讯文档接口调用过于频繁，请稍后再试"},
	{ErrLayout, "文档结构与台账模板不一致：找不到表头行，请确认工作表的表头没有被修改"},
}

// UserMessage 把错误翻译成给后台用户看的文案。
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	for _, g := range userGuidance {
		if !errors.Is(err, g.sentinel) {
			continue
		}
		raw := strings.TrimPrefix(err.Error(), g.sentinel.Error()+": ")
		if raw == err.Error() {
			return g.text
		}
		return g.text + "（详情：" + raw + "）"
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return "腾讯文档接口调用失败：" + ae.Msg
	}
	return "腾讯文档接口调用失败：" + err.Error()
}
