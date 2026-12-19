package tdxadapter

import (
	"context"
	"strings"
	"testing"
)

func TestTourismDetail(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	ctx := context.Background()
	out, err := c.TourismDetail(ctx, TourismDetailInput{Category: "attraction", ID: "A_001", Include: "service_time"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "臺北虛構博物館" || out.Description != "這是一間虛構的博物館。 用來測試。" || out.VisitMinutes != 90 || out.Fee != "全票 30 元" ||
		len(out.ServiceTimes) != 1 || out.ServiceTimes[0].Start != "09:30" || len(out.ServiceTimes[0].Days) != 6 {
		t.Errorf("out = %+v", out)
	}
	// No fee data: TDX answers 404, which is a note, not an error.
	out, err = c.TourismDetail(ctx, TourismDetailInput{Category: "attraction", ID: "A_001", Include: "fee"})
	if err != nil || out.Fees != nil || !strings.Contains(strings.Join(out.Notes, ""), "請參考 fee 欄位") {
		t.Errorf("fee: out = %+v, err = %v", out, err)
	}
	if n := len(f.calls()); n != 3 {
		t.Errorf("calls = %v; the detail should be cached", f.calls())
	}

	out, err = c.TourismDetail(ctx, TourismDetailInput{Category: "hotel", ID: "H_001"})
	if err != nil || out.Stars != 3 || out.CheckIn != "15:00" || out.PriceTo != 3600 || out.City != "臺南市" {
		t.Errorf("hotel: out = %+v, err = %v", out, err)
	}
	if _, err := c.TourismDetail(ctx, TourismDetailInput{Category: "restaurant", ID: "R_404"}); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Errorf("not found: err = %v", err)
	}
	for _, in := range []TourismDetailInput{
		{Category: "hotel", ID: "H_001", Include: "fee"},
		{Category: "event", ID: "E_1", Include: "service_time"},
		{Category: "attraction", ID: "../x"},
		{Category: "museum", ID: "A_001"},
	} {
		if _, err := c.TourismDetail(ctx, in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
