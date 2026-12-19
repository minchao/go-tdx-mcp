package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/minchao/go-tdx"
)

// check turns the result of a generated client call into an error the
// model can act on. Generated methods return a nil error for TDX error
// statuses, so every call must go through here.
func check(resp *http.Response, body []byte, err error) error {
	if err != nil {
		return transportError(err)
	}
	return apiError(tdx.CheckResponse(resp, body))
}

func transportError(err error) error {
	var rl *tdx.RateLimitError
	if errors.As(err, &rl) {
		return fmt.Errorf("已達頻率額度（TDX_MCP_RATE_LIMIT），約 %d 秒後可再查詢；請求沒有送出", ceilSeconds(rl.Wait))
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return tokenError(re)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("TDX 回應逾時，請稍後再試")
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("無法連線到 TDX，請稍後再試（%T）", unwrapAll(err))
}

// tokenError classifies a token endpoint failure. Only invalid_client and
// unauthorized_client mean the key is wrong; the token endpoint's own limit
// (20 requests a minute) and 5xx are temporary. The response body is not
// passed on.
func tokenError(re *oauth2.RetrieveError) error {
	switch re.ErrorCode {
	case "invalid_client", "unauthorized_client":
		return errors.New("TDX 金鑰無效（client id 或 secret 錯誤），請確認 TDX_CLIENT_ID 與 TDX_CLIENT_SECRET")
	}
	status := 0
	if re.Response != nil {
		status = re.Response.StatusCode
	}
	return fmt.Errorf("TDX 認證服務暫時無法使用或請求過於頻繁（HTTP %d），請稍後再試", status)
}

func apiError(err error) error {
	var ae *tdx.APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch {
	case ae.StatusCode == http.StatusTooManyRequests:
		// With the client-side limiter, a 429 means another program shares
		// the key or TDX_MCP_RATE_LIMIT is above the plan's limit.
		const hint = "；若經常發生，請確認 TDX_MCP_RATE_LIMIT 不高於 TDX 方案的上限，且沒有其他程式共用同一把金鑰"
		if d, ok := ae.RetryAfter(); ok {
			return fmt.Errorf("已達 TDX 頻率限制，請約 %d 秒後再試%s", ceilSeconds(d), hint)
		}
		return errors.New("已達 TDX 頻率限制，請稍後再試" + hint)
	case ae.StatusCode == http.StatusBadRequest:
		return fmt.Errorf("TDX 拒絕這個查詢，參數可能錯誤：%s", truncateRunes(ae.Message, 200))
	case ae.StatusCode == http.StatusUnauthorized || ae.StatusCode == http.StatusForbidden:
		return fmt.Errorf("TDX 拒絕存取（HTTP %d），請確認金鑰與訂閱方案", ae.StatusCode)
	case ae.StatusCode == http.StatusNotFound:
		return errors.New("TDX 找不到這筆資料（HTTP 404），請確認路線、車站或縣市")
	case ae.StatusCode >= 500:
		return fmt.Errorf("TDX 暫時無法使用（HTTP %d），請稍後再試", ae.StatusCode)
	default:
		return fmt.Errorf("TDX 回應錯誤（HTTP %d）：%s", ae.StatusCode, truncateRunes(ae.Message, 200))
	}
}

func ceilSeconds(d time.Duration) int {
	return int(math.Ceil(d.Seconds()))
}

func unwrapAll(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
