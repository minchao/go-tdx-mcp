package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestTaiwanTripBus(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	ctx := context.Background()
	out, err := c.TaiwanTripBus(ctx, TaiwanTripBusInput{Route: "峽谷"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Route != "測試峽谷線" || out.City != "花蓮縣" || out.Count != 3 || out.Arrivals[0].Stop != "測試博物館" ||
		out.Arrivals[0].Direction != "測試遊客中心—測試轉運站" || *out.Arrivals[1].Minutes != 7 || out.FirstBus != "0700" {
		t.Fatalf("out = %+v", out)
	}
	out, err = c.TaiwanTripBus(ctx, TaiwanTripBusInput{Route: "測試峽谷線", Stop: "醫院"})
	if err != nil || out.Count != 2 || out.Arrivals[1].Status != "尚未發車" || out.Arrivals[1].NextBusTime == "" {
		t.Errorf("stop: out = %+v, err = %v", out, err)
	}

	// No Taiwan Trip arrivals: fall back to the city bus data by RouteUID.
	out, err = c.TaiwanTripBus(ctx, TaiwanTripBusInput{Route: "測試海岸線"})
	if err != nil || out.Count != 0 || !strings.Contains(strings.Join(out.Notes, ""), "末班車已過 2 站") {
		t.Errorf("fallback: out = %+v, err = %v", out, err)
	}
	last := f.calls()[len(f.calls())-1]
	q, _ := url.ParseQuery(strings.SplitN(last, "?", 2)[1])
	if !strings.Contains(last, "/Bus/EstimatedTimeOfArrival/City/NewTaipei") || q.Get("$filter") != "RouteUID eq 'NWT9002'" {
		t.Errorf("last call = %s", last)
	}

	for _, in := range []TaiwanTripBusInput{{Route: "海岸"}, {Route: "不存在"}, {}} {
		if _, err := c.TaiwanTripBus(ctx, in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
