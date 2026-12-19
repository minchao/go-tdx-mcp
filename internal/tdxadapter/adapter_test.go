package tdxadapter

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBikeAvailabilityByCity(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{City: "台北市", Query: "公館"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 {
		t.Fatalf("stations = %+v", out.Stations)
	}
	s := out.Stations[0]
	if *s.AvailableRent != 7 || *s.GeneralBikes != 5 || *s.ElectricBikes != 2 || *s.AvailableReturn != 33 || s.Status != "正常營運" || s.ServiceType != "YouBike2.0" {
		t.Errorf("station = %+v", s)
	}
}

func TestBikeAvailabilityNearby(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	lat, lon := 25.0147, 121.5342
	out, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{Lat: &lat, Lon: &lon, RadiusM: 800})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || *out.Stations[0].DistanceM != 0 || out.Stations[1].Name != "YouBike2.0_臺大總圖" {
		t.Errorf("stations = %+v, want sorted by distance", out.Stations)
	}
	if !strings.Contains(f.calls()[0], "nearby%2825.014700%2C%20121.534200%2C%20800%29") {
		t.Errorf("request = %s", f.calls()[0])
	}

	bad := 40.0
	if _, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{Lat: &bad, Lon: &lon}); err == nil || !strings.Contains(err.Error(), "不在臺灣範圍內") {
		t.Errorf("out of range error = %v", err)
	}
}

func TestBikeAvailabilityUnsupportedCity(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	if _, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{City: "基隆", Query: "x"}); err == nil || !strings.Contains(err.Error(), "沒有基隆市") {
		t.Errorf("error = %v", err)
	}
}

func TestMissingCredentials(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, func(o *Options) { o.ClientSecret = "" })
	if _, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市"}); !errors.Is(err, ErrMissingCredentials) {
		t.Errorf("error = %v", err)
	}
}

func TestTooManyRequests(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v2/Bus/Route/City/Taipei", func(w http.ResponseWriter, _ *http.Request) {
		// Longer than the request deadline, so go-tdx returns it at once.
		w.Header().Set("Retry-After", "45")
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusTooManyRequests)
	})
	start := time.Now()
	_, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市", Query: "307"})
	if err == nil || !strings.Contains(err.Error(), "請約 45 秒後再試") || !strings.Contains(err.Error(), "TDX_MCP_RATE_LIMIT") {
		t.Errorf("error = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("a Retry-After past the deadline should fail fast")
	}
}

func TestBadRequest(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v2/Bus/Route/City/Taipei", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"City: 'Taipei' is not accepted"}`))
	})
	_, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市"})
	if err == nil || !strings.Contains(err.Error(), "is not accepted") {
		t.Errorf("error = %v", err)
	}
}

func TestClientRateLimitFailsFast(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, func(o *Options) { o.RateLimitN, o.RateLimitPeriod = 1, time.Minute })
	if _, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "新北市"})
	if err == nil || !strings.Contains(err.Error(), "已達頻率額度") || !strings.Contains(err.Error(), "秒後可再查詢") {
		t.Errorf("error = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("the rate limiter should fail before the deadline, not wait for it")
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1", n)
	}
}

func TestTokenErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusBadRequest, `{"error":"invalid_client","error_description":"Invalid client credentials"}`, "TDX 金鑰無效"},
		{http.StatusTooManyRequests, `{"error":"too_many_requests"}`, "暫時無法使用或請求過於頻繁"},
	}
	for _, tc := range cases {
		f := newFakeTDX(t)
		f.token = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}
		c := newTestClient(t, f, nil)
		_, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市"})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("token %d: error = %v, want %q", tc.status, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret\"") {
			t.Errorf("error leaks the token response: %v", err)
		}
	}
}

func TestSingleflightSharesFetch(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	release := make(chan struct{})
	f.override("/api/basic/v2/Bus/Route/City/Taipei", func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	// The first caller gives up; the shared fetch still completes for the
	// second.
	ctx1, cancel1 := context.WithCancel(context.Background())
	errs := make(chan error, 2)
	go func() { _, err := c.SearchBusRoutes(ctx1, SearchBusRoutesInput{City: "臺北市"}); errs <- err }()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市"})
		errs <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel1()
	if err := <-errs; !errors.Is(err, context.Canceled) {
		t.Errorf("first caller error = %v, want canceled", err)
	}
	close(release)
	if err := <-errs; err != nil {
		t.Errorf("second caller error = %v", err)
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1", n)
	}
}

func TestResolveCity(t *testing.T) {
	for in, want := range map[string]string{"台北": "Taipei", "臺北市": "Taipei", "北市": "Taipei", "taipei": "Taipei", "Taipei City": "Taipei", "桃園縣": "Taoyuan", "新竹市": "Hsinchu", "HsinchuCounty": "HsinchuCounty", "Hsinchu County": "HsinchuCounty", "馬祖": "LienchiangCounty"} {
		c, err := ResolveCity(in)
		if err != nil || c.Code != want {
			t.Errorf("ResolveCity(%q) = %v, %v; want %s", in, c.Code, err, want)
		}
	}
	for in, want := range map[string]string{"新竹": "有歧義", "嘉義": "嘉義縣(ChiayiCounty)", "火星": "找不到縣市", "": "請指定縣市"} {
		if _, err := ResolveCity(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ResolveCity(%q) error = %v, want %q", in, err, want)
		}
	}
}

func TestResolveMetroSystem(t *testing.T) {
	for in, want := range map[string]string{"北捷": "TRTC", "台北捷運": "TRTC", "trtc": "TRTC", "機場捷運": "TYMC", "高雄": "KRTC", "環狀線": "NTMC"} {
		s, err := ResolveMetroSystem(in, "Station")
		if err != nil || s.Code != want {
			t.Errorf("ResolveMetroSystem(%q) = %v, %v; want %s", in, s.Code, err, want)
		}
	}
	if _, err := ResolveMetroSystem("中捷", "LiveBoard"); err == nil {
		t.Error("TMRT has no LiveBoard")
	}
}

func TestParseDateAndClock(t *testing.T) {
	for in, want := range map[string]string{"": "2026-12-21", "today": "2026-12-21", "tomorrow": "2026-12-22", "2027-01-02": "2027-01-02"} {
		d, err := parseDate(in, testNow)
		if err != nil || d.Format("2006-01-02") != want {
			t.Errorf("parseDate(%q) = %v, %v; want %s", in, d, err, want)
		}
	}
	if _, err := parseDate("12/25", testNow); err == nil {
		t.Error("want an error for 12/25")
	}
	if m, err := parseClock("24:30"); err != nil || m != 24*60+30 {
		t.Errorf("parseClock(24:30) = %d, %v", m, err)
	}
	if _, err := parseClock("7點"); err == nil {
		t.Error("want an error for 7點")
	}
}

func TestOData(t *testing.T) {
	if got := odataString("O'Brien"); got != "'O''Brien'" {
		t.Errorf("odataString = %s", got)
	}
	if validID("307' or 1 eq 1") || validID(strings.Repeat("a", 65)) || !validID("紅30") {
		t.Error("validID")
	}
}

func TestFitOutput(t *testing.T) {
	out := struct {
		Items     []string `json:"items"`
		Truncated bool     `json:"truncated,omitempty"`
	}{Items: make([]string, 100)}
	for i := range out.Items {
		out.Items[i] = strings.Repeat("x", 100)
	}
	fitOutput(2000, &out, func() int { return len(out.Items) }, func(n int) { out.Items = out.Items[:n] }, func() { out.Truncated = true })
	if !out.Truncated || len(out.Items) == 0 || len(out.Items) > 19 {
		t.Errorf("items = %d truncated = %v", len(out.Items), out.Truncated)
	}
}
