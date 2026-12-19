package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestFlightSchedule(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	// testNow is Monday 2026-12-21.
	out, err := c.FlightSchedule(context.Background(), FlightScheduleInput{Origin: "松山", Destination: "金門", IncludeMetar: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Weekday != "星期一" || out.Count != 1 || out.Flights[0].FlightNo != "ZZ9001" || len(out.Flights[0].Codeshares) != 1 || out.Flights[0].Codeshares[0] != "YY7001" {
		t.Fatalf("out = %+v", out)
	}
	if out.Metar == nil || out.Metar.Weather != "雨" || out.Metar.Wind != "110 degree 5 KT" || out.Destination.Name != "金門機場" {
		t.Errorf("metar = %+v, destination = %+v", out.Metar, out.Destination)
	}
	q, _ := url.ParseQuery(strings.SplitN(f.calls()[0], "?", 2)[1])
	if !strings.Contains(f.calls()[0], "/GeneralSchedule/Domestic") || q.Get("$filter") != "DepartureAirportID eq 'TSA' and ArrivalAirportID eq 'KNH'" {
		t.Errorf("calls = %v", f.calls())
	}

	out, err = c.FlightSchedule(context.Background(), FlightScheduleInput{Origin: "桃園", Destination: "nrt", Date: "tomorrow"})
	if err != nil || out.Count != 1 || out.Weekday != "星期二" || out.Destination.Name != "東京成田" || out.Flights[0].Terminal != "1" {
		t.Errorf("international = %+v, err = %v", out, err)
	}
	if !strings.Contains(strings.Join(f.calls(), " "), "/GeneralSchedule/International") {
		t.Errorf("calls = %v", f.calls())
	}

	for _, in := range []FlightScheduleInput{
		{Origin: "NRT", Destination: "HND"},
		{Origin: "成田", Destination: "松山"},
		{Origin: "松山", Destination: "TSA"},
	} {
		if _, err := c.FlightSchedule(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
