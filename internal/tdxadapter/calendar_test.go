package tdxadapter

import (
	"context"
	"strings"
	"testing"
)

func TestCalendarMonth(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.Calendar(context.Background(), CalendarInput{Year: 2027, Month: 2})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range out.Holidays {
		names = append(names, d.Date[5:]+" "+d.Name)
	}
	if got := strings.Join(names, ","); got != "02-05 春節前一日,02-06 春節,02-08 補假,02-14 情人節,02-28 和平紀念日" {
		t.Errorf("holidays = %s", got)
	}
	if len(out.MakeupWorkdays) != 1 || out.MakeupWorkdays[0].Date != "2027-02-20" || out.MakeupWorkdays[0].Weekday != "星期六" {
		t.Errorf("makeup workdays = %+v", out.MakeupWorkdays)
	}
	if len(out.LongHolidays) != 1 || out.LongHolidays[0].Start != "2027-02-05" || out.LongHolidays[0].Days != 4 ||
		strings.Join(out.LongHolidays[0].Names, ",") != "春節前一日,春節,補假" {
		t.Errorf("long holidays = %+v", out.LongHolidays)
	}

	// The whole year includes March; the cache serves the second call.
	out, err = c.Calendar(context.Background(), CalendarInput{Year: 2027})
	if err != nil || len(out.Holidays) != 6 {
		t.Errorf("year: holidays = %+v, err = %v", out.Holidays, err)
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1", n)
	}
}

func TestCalendarErrors(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	for _, in := range []CalendarInput{{Year: 1999}, {Year: 2030}, {Month: 13}} {
		if _, err := c.Calendar(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
