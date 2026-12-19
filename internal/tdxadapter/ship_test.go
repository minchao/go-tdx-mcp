package tdxadapter

import (
	"context"
	"strings"
	"testing"
)

func TestFerrySchedule(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	ctx := context.Background()
	// testNow is Monday 2026-12-21 08:00: trip b (07:00) has left, trip c
	// runs on weekends only and the expired route is left out.
	out, err := c.FerrySchedule(ctx, FerryScheduleInput{Area: "澎湖"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Area != "澎湖縣" || out.Count != 2 || out.Sailings[0].Departure != "09:00" || out.Sailings[0].To != "乙島" ||
		len(out.Sailings[0].Via) != 1 || out.Sailings[1].Departure != "16:00" {
		t.Fatalf("out = %+v", out)
	}

	out, err = c.FerrySchedule(ctx, FerryScheduleInput{Area: "PenghuCounty", From: "甲島", To: "乙島", After: "00:00"})
	if err != nil || out.Count != 1 || out.Sailings[0].Departure != "10:00" || out.Sailings[0].Arrival != "10:40" || out.Sailings[0].Via != nil {
		t.Errorf("from/to: out = %+v, err = %v", out, err)
	}
	// 2026-12-26 is a Saturday.
	out, err = c.FerrySchedule(ctx, FerryScheduleInput{Area: "PenghuCounty", Route: "乙島", Date: "2026-12-26", After: "12:00"})
	if err != nil || out.Count != 2 || out.Sailings[0].Departure != "14:00" {
		t.Errorf("weekend: out = %+v, err = %v", out, err)
	}
	out, err = c.FerrySchedule(ctx, FerryScheduleInput{Area: "PenghuCounty", Route: "不存在"})
	if err != nil || out.Count != 0 || len(out.Routes) != 2 {
		t.Errorf("no match: out = %+v, err = %v", out, err)
	}

	out, err = c.FerrySchedule(ctx, FerryScheduleInput{Area: "高雄"})
	if err != nil || len(out.Frequencies) != 1 || out.Frequencies[0].Headway != "6–10 分" {
		t.Errorf("frequency: out = %+v, err = %v", out, err)
	}

	if _, err := c.FerrySchedule(ctx, FerryScheduleInput{Area: "臺東"}); err == nil || !strings.Contains(err.Error(), "澎湖縣") {
		t.Errorf("unsupported area: err = %v", err)
	}
}
