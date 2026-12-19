package tdxadapter

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestServiceAlertsTRA(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "tra"})
	if err != nil {
		t.Fatal(err)
	}
	// The "全線營運正常" entry only sets the status; the ended alert is skipped.
	if out.Status != "有異常狀況" || out.Count != 1 || out.Scope != "臺鐵" {
		t.Fatalf("out = %+v", out)
	}
	a := out.Alerts[0]
	if a.Title != "山線號誌故障" || a.Level != "中度" || a.Direction != "雙向" || a.Cause != "號誌故障" ||
		strings.Join(a.Affected, ",") != "竹南－豐原,123 次" || a.End != "2026-12-21T12:00:00+08:00" {
		t.Errorf("alert = %+v", a)
	}
	if !strings.Contains(strings.Join(out.Notes, ""), "已略過 1 則已結束") {
		t.Errorf("notes = %v", out.Notes)
	}
	if out.UpdatedAt != "2026-12-21T07:55:00+08:00" {
		t.Errorf("updated_at = %s", out.UpdatedAt)
	}
}

func TestServiceAlertsNormal(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "THSR"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "正常營運" || out.Count != 0 || out.Alerts == nil {
		t.Errorf("out = %+v", out)
	}
}

func TestServiceAlertsBusWithNews(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "bus", City: "台北", IncludeNews: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Scope != "臺北市公車" || out.Count != 1 {
		t.Fatalf("out = %+v", out)
	}
	a := out.Alerts[0]
	if a.Effect != "改道或站牌不停靠" || a.Cause != "施工" || strings.Join(a.Affected, ",") != "307,臺北客運" || a.Start == "" {
		t.Errorf("alert = %+v", a)
	}
	if len(out.News) != 1 || out.News[0].Title != "跨年夜公車加班" {
		t.Errorf("news = %+v (the ended item must be skipped)", out.News)
	}
	if n := len(f.calls()); n != 2 {
		t.Errorf("upstream calls = %d, want 2", n)
	}
}

func TestServiceAlertsMetro(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "metro", RailSystem: "北捷"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "營運停止" || out.Count != 1 || out.Alerts[0].Level != "重度" || strings.Join(out.Alerts[0].Affected, ",") != "文湖線" {
		t.Errorf("out = %+v", out)
	}
}

func TestServiceAlertsErrors(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	cases := []struct {
		in   ServiceAlertsInput
		want string
	}{
		{ServiceAlertsInput{}, "請指定 mode"},
		{ServiceAlertsInput{Mode: "air"}, "mode 必須是"},
		{ServiceAlertsInput{Mode: "metro"}, "rail_system"},
		{ServiceAlertsInput{Mode: "bus"}, "intercity"},
		{ServiceAlertsInput{Mode: "bus", City: "臺南市"}, "沒有臺南市的公車通阻資料"},
	}
	for _, tc := range cases {
		if _, err := c.ServiceAlerts(context.Background(), tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err = %v, want %q", tc.in, err, tc.want)
		}
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("upstream calls = %d, want 0", n)
	}
}

func TestServiceAlertsNewsUnavailable(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v3/Ship/Alert", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"UpdateTime":"2026-12-21T07:00:00+08:00","SrcUpdateTime":"2026-12-21T07:00:00+08:00","AuthorityCode":"MOTC","Alerts":[]}`))
	})
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "ship", IncludeNews: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "沒有進行中的通阻" || !strings.Contains(strings.Join(out.Notes, ""), "沒有航運的最新消息") {
		t.Errorf("out = %+v", out)
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1", n)
	}
}

func TestServiceAlertsUpcoming(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v2/Bus/Alert/InterCity", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
 {"AlertID":"U1","Title":"跨年交通管制","Description":"","Status":2,"Effect":1,"Cause":11,"StartTime":"2026-12-31T22:00:00+08:00","EndTime":"2027-01-01T03:00:00+08:00","Scope":{}},
 {"AlertID":"U2","Title":"國道施工","Description":"","Status":2,"Effect":7,"Cause":4,"StartTime":"2026-12-20T00:00:00+08:00","EndTime":"2026-12-25T00:00:00+08:00","Scope":{}}]`))
	})
	out, err := c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "bus", InterCity: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Alerts[0].Title != "國道施工" || out.Alerts[0].Upcoming || !out.Alerts[1].Upcoming {
		t.Fatalf("alerts = %+v, want the active one first", out.Alerts)
	}
	if out.Status != "有異常狀況" || !strings.Contains(strings.Join(out.Notes, ""), "1 則尚未生效") {
		t.Errorf("status = %s, notes = %v", out.Status, out.Notes)
	}

	// Only upcoming alerts: nothing is in effect now.
	f.override("/api/basic/v2/Bus/Alert/City/Taoyuan", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"AlertID":"U3","Title":"路跑","Description":"","Status":2,"Effect":1,"StartTime":"2027-01-01T07:00:00+08:00","EndTime":"2027-01-01T09:00:00+08:00","Scope":{}}]`))
	})
	out, err = c.ServiceAlerts(context.Background(), ServiceAlertsInput{Mode: "bus", City: "桃園"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "沒有進行中的通阻" || out.Count != 1 || !out.Alerts[0].Upcoming {
		t.Errorf("out = %+v", out)
	}
}
