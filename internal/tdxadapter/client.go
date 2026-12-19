// Package tdxadapter wraps the go-tdx generated clients for the MCP tools:
// name resolution, caching, the per-call request budget, and slim outputs.
package tdxadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/minchao/go-tdx"
	advbike "github.com/minchao/go-tdx/advanced/bike/v2"
	airv2 "github.com/minchao/go-tdx/basic/air/v2"
	bikev2 "github.com/minchao/go-tdx/basic/bike/v2"
	busv2 "github.com/minchao/go-tdx/basic/bus/v2"
	commonv2 "github.com/minchao/go-tdx/basic/common/v2"
	railv2 "github.com/minchao/go-tdx/basic/rail/v2"
	railv3 "github.com/minchao/go-tdx/basic/rail/v3"
	shipv3 "github.com/minchao/go-tdx/basic/ship/v3"
	ttv2 "github.com/minchao/go-tdx/basic/tourism/v2"
	tourism "github.com/minchao/go-tdx/tourism/opendata/v2"
)

const (
	defaultTimeout        = 30 * time.Second
	defaultCallBudget     = 2
	defaultMaxConcurrency = 4
	defaultMaxOutputBytes = 32 * 1024
)

// ErrMissingCredentials is returned by every tool call when the TDX
// credentials are not configured.
var ErrMissingCredentials = errors.New("尚未設定 TDX 金鑰：請到 https://tdx.transportdata.tw/ 註冊會員並申請 API 金鑰，再設定環境變數 TDX_CLIENT_ID 與 TDX_CLIENT_SECRET")

// Options configures a Client.
type Options struct {
	ClientID     string
	ClientSecret string
	// RateLimitN requests per RateLimitPeriod are passed to tdx.WithRateLimit;
	// RateLimitN == 0 disables client-side rate limiting.
	RateLimitN      int
	RateLimitPeriod time.Duration
	// Timeout bounds one upstream request, including rate-limit waits and
	// 429 retries.
	Timeout        time.Duration
	CallBudget     int
	MaxConcurrency int
	CacheEnabled   bool
	CacheMaxBytes  int64
	MaxOutputBytes int
	UserAgent      string
	// Logger receives debug logs of upstream requests and cache hits, and
	// the plan check; nil discards them.
	Logger *slog.Logger

	// Transport is the network transport under go-tdx (default
	// http.DefaultTransport); the integration tests record through it.
	Transport http.RoundTripper

	// Test hooks: server URLs and the token endpoint.
	BasicURL    string
	AdvancedURL string
	TourismURL  string
	TokenURL    string
}

// Client is the TDX adapter used by the MCP tools.
type Client struct {
	hasCreds       bool
	timeout        time.Duration
	callBudget     int
	maxOutputBytes int
	cacheEnabled   bool
	cache          *ttlLRUCache
	sf             singleflight.Group
	sem            chan struct{}
	now            func() time.Time
	upstreamCalls  atomic.Int64
	logger         *slog.Logger

	// http and servers serve tdx_query_raw; servers maps the catalog's
	// server names (basic, advanced, tourism) to base URLs.
	http    *http.Client
	servers map[string]string

	bus      *busv2.ClientWithResponses
	common   *commonv2.ClientWithResponses
	ship     *shipv3.ClientWithResponses
	air      *airv2.ClientWithResponses
	ttBus    *ttv2.ClientWithResponses // 台灣好行 (basic/tourism)
	railV2   *railv2.ClientWithResponses
	railV3   *railv3.ClientWithResponses
	bike     *bikev2.ClientWithResponses
	bikeNear *advbike.ClientWithResponses
	tourism  *tourism.ClientWithResponses
}

// NewClient builds the adapter. One *http.Client is shared by every
// generated client, so the token cache and rate limiter are shared too.
func NewClient(opts Options) (*Client, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	budget := opts.CallBudget
	if budget <= 0 {
		budget = defaultCallBudget
	}
	concurrency := opts.MaxConcurrency
	if concurrency <= 0 {
		concurrency = defaultMaxConcurrency
	}
	maxOut := opts.MaxOutputBytes
	if maxOut <= 0 {
		maxOut = defaultMaxOutputBytes
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = "go-tdx-mcp"
	}
	basicURL := opts.BasicURL
	if basicURL == "" {
		basicURL = tdx.ServerBasic
	}
	advancedURL := opts.AdvancedURL
	if advancedURL == "" {
		advancedURL = tdx.ServerAdvanced
	}
	tourismURL := opts.TourismURL
	if tourismURL == "" {
		tourismURL = tdx.ServerTourism
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	tokenURL := opts.TokenURL
	if tokenURL == "" {
		tokenURL = tdx.TokenURL
	}
	base := opts.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	obs := &observer{next: base, logger: logger, tokenURL: tokenURL}

	tdxOpts := []tdx.Option{
		tdx.WithBaseTransport(obs),
		tdx.WithTokenURL(tokenURL),
		// WithMaxRetryWait keeps its default: the request deadline decides
		// whether a 429 is retried.
		tdx.WithMaxRetries(1),
		tdx.WithUserAgent(ua),
	}
	if opts.RateLimitN > 0 {
		tdxOpts = append(tdxOpts, tdx.WithRateLimit(opts.RateLimitN, opts.RateLimitPeriod))
	}
	hc := tdx.NewHTTPClient(context.Background(), opts.ClientID, opts.ClientSecret, tdxOpts...)
	hc.Timeout = timeout

	c := &Client{
		hasCreds:       opts.ClientID != "" && opts.ClientSecret != "",
		timeout:        timeout,
		callBudget:     budget,
		maxOutputBytes: maxOut,
		cacheEnabled:   opts.CacheEnabled,
		cache:          newTTLLRUCache(opts.CacheMaxBytes),
		sem:            make(chan struct{}, concurrency),
		now:            time.Now,
		logger:         logger,
		http:           hc,
		servers:        map[string]string{"basic": basicURL, "advanced": advancedURL, "tourism": tourismURL},
	}
	var err error
	if c.bus, err = busv2.NewClientWithResponses(basicURL, busv2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.common, err = commonv2.NewClientWithResponses(basicURL, commonv2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.ship, err = shipv3.NewClientWithResponses(basicURL, shipv3.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.air, err = airv2.NewClientWithResponses(basicURL, airv2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.ttBus, err = ttv2.NewClientWithResponses(basicURL, ttv2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.railV2, err = railv2.NewClientWithResponses(basicURL, railv2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.railV3, err = railv3.NewClientWithResponses(basicURL, railv3.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.bike, err = bikev2.NewClientWithResponses(basicURL, bikev2.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.bikeNear, err = advbike.NewClientWithResponses(advancedURL, advbike.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	if c.tourism, err = tourism.NewClientWithResponses(tourismURL, tourism.WithHTTPClient(hc)); err != nil {
		return nil, err
	}
	return c, nil
}

// HasCredentials reports whether the TDX credentials are configured.
func (c *Client) HasCredentials() bool { return c.hasCreds }

// CallBudget returns the per-call request budget.
func (c *Client) CallBudget() int { return c.callBudget }

// UpstreamCalls returns how many requests were sent to TDX (for tests and logs).
func (c *Client) UpstreamCalls() int64 { return c.upstreamCalls.Load() }

func (c *Client) retrievedAt() string { return formatTime(c.now()) }

// --- call budget ---

type budgetKey struct{}

type callBudget struct {
	limit int32
	used  atomic.Int32
}

// BudgetError is returned when a tool call would send more requests than
// TDX_MCP_CALL_BUDGET allows.
type BudgetError struct {
	Need, Limit int
	Hint        string
}

func (e *BudgetError) Error() string {
	msg := fmt.Sprintf("這次查詢需要 %d 支 TDX API，但每次工具呼叫最多 %d 支（TDX_MCP_CALL_BUDGET）", e.Need, e.Limit)
	if e.Hint != "" {
		msg += "；" + e.Hint
	}
	return msg
}

// startCall prepares the context of one tool call: the request budget and
// the overall deadline (1.5 × the upstream timeout, so a second sequential
// request only gets what is left).
func (c *Client) startCall(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if !c.hasCreds {
		return ctx, func() {}, ErrMissingCredentials
	}
	ctx = context.WithValue(ctx, budgetKey{}, &callBudget{limit: int32(c.callBudget)})
	ctx, cancel := context.WithTimeout(ctx, c.timeout*3/2)
	return ctx, cancel, nil
}

func budgetOf(ctx context.Context) *callBudget {
	b, _ := ctx.Value(budgetKey{}).(*callBudget)
	return b
}

// remaining reports how many more upstream requests this call may send.
func remaining(ctx context.Context) int {
	b := budgetOf(ctx)
	if b == nil {
		return 1 << 30
	}
	return int(b.limit - b.used.Load())
}

// require fails before any request is sent when the cache misses among keys
// exceed the remaining budget.
func (c *Client) require(ctx context.Context, hint string, keys ...string) error {
	need := c.missing(keys...)
	if left := remaining(ctx); need > left {
		return &BudgetError{Need: need, Limit: c.callBudget, Hint: hint}
	}
	return nil
}

// missing counts keys that are not cached.
func (c *Client) missing(keys ...string) int {
	n := 0
	for _, k := range keys {
		if !c.cached(k) {
			n++
		}
	}
	return n
}

func (c *Client) cached(key string) bool {
	if !c.cacheEnabled {
		return false
	}
	_, ok := c.cache.Get(key)
	return ok
}

// --- cached fetch ---

func cacheKey(prefix string, parts ...any) string {
	b, _ := json.Marshal(parts)
	return prefix + ":" + string(b)
}

// cachedFetch returns the cached value of key, or fetches it once for all
// concurrent callers (singleflight) and caches it for ttl. A miss uses one
// unit of the call budget.
func cachedFetch[T any](ctx context.Context, c *Client, key string, ttl time.Duration, fetch func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if c.cacheEnabled {
		if v, ok := c.cache.Get(key); ok {
			c.logger.DebugContext(ctx, "cache hit", "key", key)
			return v.(T), nil
		}
	}
	if b := budgetOf(ctx); b != nil {
		if b.used.Add(1) > b.limit {
			b.used.Add(-1)
			return zero, &BudgetError{Need: int(b.limit) + 1, Limit: int(b.limit), Hint: "請分次查詢或縮小範圍"}
		}
	}

	// Detach cancellation so one cancelled caller does not abort a shared
	// fetch; bound it by the upstream timeout and what is left of the
	// caller's deadline. Every upstream request then has a deadline, which
	// the go-tdx rate limiter needs to fail fast.
	timeout := c.timeout
	if dl, ok := ctx.Deadline(); ok {
		if left := time.Until(dl); left < timeout {
			timeout = left
		}
	}
	ch := c.sf.DoChan(key, func() (any, error) {
		if c.cacheEnabled {
			if v, ok := c.cache.Get(key); ok {
				return v, nil
			}
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		select {
		case c.sem <- struct{}{}:
		case <-fetchCtx.Done():
			return zero, fetchCtx.Err()
		}
		defer func() { <-c.sem }()

		c.upstreamCalls.Add(1)
		res, err := fetch(fetchCtx)
		if err != nil {
			return zero, err
		}
		if c.cacheEnabled {
			c.cache.Set(key, res, ttl)
		}
		return res, nil
	})

	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return zero, r.Err
		}
		return r.Val.(T), nil
	}
}

// Cache TTLs (§4.5).
const (
	ttlReference = 24 * time.Hour
	ttlTimetable = 6 * time.Hour
	ttlFare      = 24 * time.Hour
	ttlRealtime  = 30 * time.Second
)

// checkJSON checks a generated call: err is its transport error, and res
// returns its HTTP response, body, and whether the JSON200 field is set.
func checkJSON(err error, res func() (*http.Response, []byte, bool)) error {
	if err != nil {
		return transportError(err)
	}
	resp, body, ok := res()
	if err := check(resp, body, nil); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("TDX 回應 HTTP %d 但沒有 JSON 資料", statusOf(resp))
	}
	return nil
}

func statusOf(resp *http.Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}
