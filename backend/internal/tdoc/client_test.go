package tdoc

// 凭证续期、统一请求头与错误分类的测试：用自定义传输层伪造腾讯文档的应答，不占端口。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	metaPath = "/openapi/drive/v2/files/300000000$A/metadata"
	metaOK   = `{"ret":0,"msg":"Succeed","data":{"ID":"300000000$A","title":"公司项目梳理台账","type":"sheet",` +
		`"url":"https://docs.qq.com/sheet/DABC","status":"normal","lastModifyTime":1700000000}}`
)

// base 固定时钟起点：token 的缓存与过期判断都相对它。
var base = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

// fakeRT 记录每个请求，并把应答交给 reply 决定（n = 同一路径的第几次请求；reply 为 nil 时模拟网络错误）。
type fakeRT struct {
	mu    sync.Mutex
	reqs  []*http.Request
	reply func(r *http.Request, n int) (status int, body string)
}

func (f *fakeRT) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 1
	for _, p := range f.reqs {
		if p.URL.Path == r.URL.Path {
			n++
		}
	}
	f.reqs = append(f.reqs, r)
	if f.reply == nil {
		return nil, errors.New("dial tcp: connection refused")
	}
	status, body := f.reply(r, n)
	hdr := http.Header{"Content-Type": []string{"application/json"}}
	if status >= 300 && status < 400 {
		hdr.Set("Location", "https://elsewhere.example/steal") // 客户端若跟随重定向，会再请求一次 /steal
	}
	if r.URL.Path == "/steal" {
		// 重定向的落点给正常应答：客户端若跟随了重定向，测试在断言上立刻失败，而不是陷入死循环
		status, body, hdr = 200, metaOK, http.Header{"Content-Type": []string{"application/json"}}
	}
	return &http.Response{
		StatusCode: status,
		Header:     hdr,
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

// requestsTo 发往某一路径的请求，按先后次序。
func (f *fakeRT) requestsTo(path string) []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*http.Request
	for _, r := range f.reqs {
		if r.URL.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// tokenJSON 授权接口的成功应答。
func tokenJSON(access string) string {
	return `{"access_token":"` + access + `","token_type":"Bearer","expires_in":7200,` +
		`"user_id":"uid-1","scope":"scope.sheet.readonly"}`
}

// apiReply token 接口固定成功；其余路径按 status / body 应答。
func apiReply(status int, body string) func(r *http.Request, n int) (int, string) {
	return func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A" + strconv.Itoa(n))
		}
		return status, body
	}
}

func newFakeClient(reply func(r *http.Request, n int) (int, string)) *Client {
	return New(Config{
		ClientID: "cid", ClientSecret: "secret-xyz", RefreshToken: "refresh-xyz",
		HTTP: &http.Client{Transport: &fakeRT{reply: reply}},
	})
}

func (c *Client) fake() *fakeRT { return c.http.Transport.(*fakeRT) }

func TestTokenIsRefreshedOnceAndCachedUntilNearExpiry(t *testing.T) {
	clock := base
	c := newFakeClient(apiReply(200, metaOK))
	c.now = func() time.Time { return clock }
	ctx := context.Background()

	// 首次调用：先换 token，再带上三件套请求头
	if _, err := c.Meta(ctx, "300000000$A"); err != nil {
		t.Fatalf("Meta: %v", err)
	}
	first := c.fake().requestsTo(metaPath)[0]
	if got := first.Header.Get("Access-Token"); got != "A1" {
		t.Fatalf("Access-Token = %q, want A1", got)
	}
	if got := first.Header.Get("Client-Id"); got != "cid" {
		t.Fatalf("Client-Id = %q, want cid", got)
	}
	if got := first.Header.Get("Open-Id"); got != "uid-1" {
		t.Fatalf("Open-Id = %q, want uid-1", got)
	}
	if got := first.URL.Query().Encode(); got != "" {
		t.Fatalf("元数据请求不应带查询参数，got %q", got)
	}

	// 有效期内再调用：复用缓存，不再换 token
	clock = base.Add(time.Hour)
	if _, err := c.Meta(ctx, "300000000$A"); err != nil {
		t.Fatalf("Meta: %v", err)
	}
	if got := last(c.fake().requestsTo(metaPath)).Header.Get("Access-Token"); got != "A1" {
		t.Fatalf("有效期内应复用 A1，got %q", got)
	}
	if n := len(c.fake().requestsTo("/oauth/v2/token")); n != 1 {
		t.Fatalf("有效期内不应再换 token，token 请求 %d 次", n)
	}

	// 距过期不足 5 分钟：提前换新
	clock = base.Add(7200*time.Second - 2*time.Minute)
	if _, err := c.Meta(ctx, "300000000$A"); err != nil {
		t.Fatalf("Meta: %v", err)
	}
	if got := last(c.fake().requestsTo(metaPath)).Header.Get("Access-Token"); got != "A2" {
		t.Fatalf("临近过期应换用 A2，got %q", got)
	}
}

func TestTokenFailureIsReportedWithoutLeakingSecrets(t *testing.T) {
	// 授权接口明确拒绝
	c := newFakeClient(func(r *http.Request, n int) (int, string) {
		return 400, `{"error":"invalid_grant","error_description":"refresh token expired"}`
	})
	_, err := c.Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("应报授权错误，got %v", err)
	}
	// 提示要点名该更新哪个环境变量，并带上接口返回的原因
	if msg := UserMessage(err); !strings.Contains(msg, "TDOC_REFRESH_TOKEN") || !strings.Contains(msg, "refresh token expired") {
		t.Fatalf("授权失败的提示 %q 应点名 TDOC_REFRESH_TOKEN 并附上接口返回的原因", msg)
	}

	// 网络错误：底层错误里带着含密钥的完整 URL；它不是授权问题，不能误导人去换 token
	_, err = newFakeClient(nil).Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrAuth) {
		t.Fatalf("换 token 时网络不通应报服务不可达，got %v", err)
	}
	if msg := UserMessage(err); !strings.Contains(msg, "检查服务器网络") {
		t.Fatalf("不可达的提示 %q 应说明连不上腾讯文档", msg)
	}
	text := err.Error() + UserMessage(err)
	for _, secret := range []string{"secret-xyz", "refresh-xyz"} {
		if strings.Contains(text, secret) {
			t.Fatalf("错误信息泄露了凭证：%q", text)
		}
	}
}

// tokenOKTransport 只有换 token 能成功，其余请求一律网络错误。
type tokenOKTransport struct{ failed []*http.Request }

func (t *tokenOKTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path != "/oauth/v2/token" {
		t.failed = append(t.failed, r)
		return nil, errors.New("connection reset by peer")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tokenJSON("A1")))}, nil
}

func TestNetworkFailureOnAnApiCallIsNotReportedAsAuth(t *testing.T) {
	tr := &tokenOKTransport{}
	c := New(Config{ClientID: "cid", ClientSecret: "secret-xyz", RefreshToken: "refresh-xyz", HTTP: &http.Client{Transport: tr}})
	_, err := c.Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrAuth) {
		t.Fatalf("接口的网络错误应报服务不可达而不是授权问题，got %v", err)
	}
	if len(tr.failed) != 1 || tr.failed[0].URL.Path != metaPath {
		t.Fatalf("应只请求一次元数据，实际 %+v", tr.failed)
	}
	if msg := UserMessage(err); !strings.Contains(msg, "检查服务器网络") || !strings.Contains(msg, "connection reset") {
		t.Fatalf("不可达的提示 %q 应说明连不上并带上底层原因", msg)
	}
}

func TestNewAppliesDefaults(t *testing.T) {
	c := New(Config{})
	if c.Mode() != ModeV3 || c.http == nil || c.baseURL != "https://docs.qq.com" {
		t.Fatalf("缺省值不符：mode=%q baseURL=%q http=%v", c.Mode(), c.baseURL, c.http)
	}
	// 验收时指向本地假服务器：地址末尾带不带斜杠都一样
	if got := New(Config{BaseURL: "http://127.0.0.1:18099/"}).baseURL; got != "http://127.0.0.1:18099" {
		t.Fatalf("BaseURL 末尾的斜杠应去掉，got %q", got)
	}
}

func TestUnconfiguredClientReportsNotConfigured(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.Meta(context.Background(), "x"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("空客户端应报未配置，got %v", err)
	}
	c := New(Config{ClientID: "cid", ClientSecret: "s"})
	if c.Enabled() {
		t.Fatal("缺 refresh token 时不应视为已启用")
	}
	if _, err := c.Meta(context.Background(), "x"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("未启用应报未配置，got %v", err)
	}
}

func TestMalformedResponsesAreReportedAsPlainErrors(t *testing.T) {
	// 状态 200 但应答不是约定的结构：按普通错误报告，文案里带上是哪一步解析不了
	c := newFakeClient(apiReply(200, `{"ret":0,"msg":"Succeed","data":{"ID":123}`))
	_, err := c.Meta(context.Background(), "300000000$A")
	var ae *APIError
	if err == nil || errors.As(err, &ae) || !strings.Contains(UserMessage(err), "调用失败") || !strings.Contains(UserMessage(err), "文档信息") {
		t.Fatalf("应答无法解析应报带说明的普通错误，got %v / %q", err, UserMessage(err))
	}

	if msg := UserMessage(ErrNotConfigured); !strings.Contains(msg, "TDOC_") {
		t.Fatalf("未配置的提示应点名环境变量，got %q", msg)
	}
	if UserMessage(nil) != "" {
		t.Fatal("nil 应给出空文案")
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	// 请求头里带着 access token：接口返回重定向时不能跟过去
	// （标准库跨主机重定向时只剥 Authorization / Cookie，不剥自定义请求头）
	c := newFakeClient(func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A1")
		}
		return 302, ``
	})
	_, err := c.Meta(context.Background(), "300000000$A")
	if err == nil || len(c.fake().requestsTo("/steal")) != 0 {
		t.Fatalf("不应跟随重定向，实际请求 %+v err=%v", c.fake().reqs, err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.HTTP != 302 || !strings.Contains(UserMessage(err), "TDOC_BASE_URL") {
		t.Fatalf("重定向应报出状态并提示检查地址，got %v / %q", err, UserMessage(err))
	}

	// 授权接口返回重定向：是地址配置问题，不是授权失效
	c2 := newFakeClient(func(r *http.Request, n int) (int, string) { return 302, `` })
	_, err = c2.Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrAuth) || !strings.Contains(UserMessage(err), "TDOC_BASE_URL") || len(c2.fake().requestsTo("/steal")) != 0 {
		t.Fatalf("授权接口重定向应报服务不可达并提示检查地址，got %v，实际请求 %+v", err, c2.fake().reqs)
	}
}

func TestServerErrorsOnTheTokenEndpointAreNotAuthProblems(t *testing.T) {
	c := newFakeClient(func(r *http.Request, n int) (int, string) { return 503, `<html>busy</html>` })
	_, err := c.Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrAuth) || !strings.Contains(UserMessage(err), "HTTP 503") {
		t.Fatalf("授权服务 5xx 应报服务不可达，got %v / %q", err, UserMessage(err))
	}
}

func TestRateLimitIsRetriedWithBackoffThenReported(t *testing.T) {
	var sleeps []time.Duration
	c := newFakeClient(func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A1")
		}
		if n <= 2 {
			return 429, `{"ret":400007,"msg":"too many requests"}`
		}
		return 200, metaOK
	})
	c.sleep = func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }

	if _, err := c.Meta(context.Background(), "300000000$A"); err != nil {
		t.Fatalf("限频两次后应成功，got %v", err)
	}
	if len(sleeps) != 2 || sleeps[0] != time.Second || sleeps[1] != 2*time.Second {
		t.Fatalf("退避间隔 = %v, want [1s 2s]", sleeps)
	}
	if n := len(c.fake().requestsTo(metaPath)); n != 3 {
		t.Fatalf("元数据请求 %d 次, want 3", n)
	}

	// 一直限频：重试到上限后报限频，而不是无限等
	c2 := newFakeClient(apiReply(429, `{"ret":400007,"msg":"too many requests"}`))
	c2.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := c2.Meta(context.Background(), "300000000$A")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("应报限频，got %v", err)
	}
	if msg := UserMessage(err); !strings.Contains(msg, "稍后再试") {
		t.Fatalf("限频的提示 %q 应让人稍后再试", msg)
	}
	if n := len(c2.fake().requestsTo(metaPath)); n != 4 {
		t.Fatalf("元数据请求 %d 次, want 4（首次 + 3 次重试）", n)
	}

	// 网关层的 429：应答体里没有业务码，同样要退避重试
	var sleeps3 []time.Duration
	c3 := newFakeClient(func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A1")
		}
		if n == 1 {
			return 429, `{"message":"rate limited"}`
		}
		return 200, metaOK
	})
	c3.sleep = func(_ context.Context, d time.Duration) error { sleeps3 = append(sleeps3, d); return nil }
	if _, err := c3.Meta(context.Background(), "300000000$A"); err != nil || len(sleeps3) != 1 {
		t.Fatalf("网关 429 应退避一次后成功，got err=%v sleeps=%v", err, sleeps3)
	}
}

func TestExpiredTokenIsRefreshedOnceAndRequestRetried(t *testing.T) {
	c := newFakeClient(func(r *http.Request, n int) (int, string) {
		if r.URL.Path == "/oauth/v2/token" {
			return 200, tokenJSON("A" + strconv.Itoa(n))
		}
		if n == 1 {
			return 200, `{"ret":37019,"msg":"token expired"}`
		}
		return 200, metaOK
	})
	if _, err := c.Meta(context.Background(), "300000000$A"); err != nil {
		t.Fatalf("过期后刷新重试应成功，got %v", err)
	}
	if got := last(c.fake().requestsTo(metaPath)).Header.Get("Access-Token"); got != "A2" {
		t.Fatalf("重试应换用新 token A2，got %q", got)
	}

	// 刷新后仍报过期：不再反复刷新，报授权错误（限死时间：若实现反复刷新，下面的请求次数断言会暴露）
	c2 := newFakeClient(apiReply(200, `{"ret":37019,"msg":"token expired"}`))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := c2.Meta(ctx, "300000000$A")
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("持续过期应报授权错误，got %v", err)
	}
	if n := len(c2.fake().requestsTo("/oauth/v2/token")); n != 2 {
		t.Fatalf("只应刷新一次（共 2 次 token 请求），got %d", n)
	}
}

func TestErrorsAreClassifiedForTheCaller(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		want    error // nil = 普通业务错误
		wantRet int
		msg     string // UserMessage 必须包含的处置指引
		raw     string // UserMessage 必须附上的接口原始说明
	}{
		{"文档不存在", 404, `{"code":400003,"message":"not found"}`, ErrNotFound, 0, "找不到该文档", "not found"},
		{"无权限 v3", 403, `{"code":400005,"message":"denied"}`, ErrPermission, 0, "没有权限", "denied"},
		{"未授权 v3", 401, `{"code":400006,"message":"unauthenticated"}`, ErrAuth, 0, "TDOC_REFRESH_TOKEN", "unauthenticated"},
		{"无权限 v2", 200, `{"ret":400005,"msg":"no permission"}`, ErrPermission, 0, "没有权限", "no permission"},
		{"应用标识错误", 200, `{"ret":10302,"msg":"Client-Id 错误"}`, ErrAuth, 0, "授权", "Client-Id 错误"},
		{"参数错误 v2", 200, `{"ret":10002,"msg":"Input parameter verification failed"}`, nil, 10002, "调用失败", "Input parameter verification failed"},
		{"参数错误 v3", 400, `{"code":400001,"message":"bad param"}`, nil, 400001, "调用失败", "bad param"},
		{"非 JSON 的服务端错误", 502, `<html>bad gateway</html>`, nil, -502, "调用失败", "HTTP 502"},
	}
	for _, tc := range cases {
		c := newFakeClient(apiReply(tc.status, tc.body))
		_, err := c.Meta(context.Background(), "300000000$A")
		if err == nil {
			t.Fatalf("%s：应返回错误", tc.name)
		}
		if tc.want != nil {
			if !errors.Is(err, tc.want) {
				t.Errorf("%s：got %v, want %v", tc.name, err, tc.want)
			}
		} else {
			var ae *APIError
			if !errors.As(err, &ae) || ae.Code != tc.wantRet {
				t.Errorf("%s：业务码不符，got %v, want code %d", tc.name, err, tc.wantRet)
			}
		}
		if msg := UserMessage(err); !strings.Contains(msg, tc.msg) || !strings.Contains(msg, tc.raw) {
			t.Errorf("%s：提示 %q 应包含 %q 与 %q", tc.name, msg, tc.msg, tc.raw)
		}
	}
}

func last(reqs []*http.Request) *http.Request {
	if len(reqs) == 0 {
		return &http.Request{Header: http.Header{}}
	}
	return reqs[len(reqs)-1]
}
