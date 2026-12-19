package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestResolveAirport(t *testing.T) {
	for in, want := range map[string]string{"松山": "TSA", "tpe": "TPE", "桃園機場": "TPE", "台中": "RMQ", "小港機場": "KHH", "馬公": "MZG", "臺東機場": "TTT"} {
		if a, err := ResolveAirport(in); err != nil || a.IATA != want {
			t.Errorf("ResolveAirport(%q) = %v, %v; want %s", in, a, err, want)
		}
	}
	if _, err := ResolveAirport("成田"); err == nil || !strings.Contains(err.Error(), "國內機場") {
		t.Errorf("err = %v", err)
	}
}

func TestParseFlightNo(t *testing.T) {
	for in, want := range map[string]string{"CI101": "CI/101", "ci 0101": "CI/101", "B7-8701": "B7/8701", "JX12": "JX/12", "AE 7951": "AE/7951"} {
		a, n, ok := parseFlightNo(in)
		if !ok || a+"/"+n != want {
			t.Errorf("parseFlightNo(%q) = %s/%s %v; want %s", in, a, n, ok, want)
		}
	}
	for _, in := range []string{"101", "12345", "CI101'", "C"} {
		if _, _, ok := parseFlightNo(in); ok {
			t.Errorf("parseFlightNo(%q) ok", in)
		}
	}
}

func TestRemarkZh(t *testing.T) {
	for in, want := range map[string]string{"出發DEPARTED": "出發", "延遲 DELAY": "延遲", "取消CANCELLED": "取消", "準時ON TIME": "準時", "出發": "出發", "": ""} {
		if got := remarkZh(in); got != want {
			t.Errorf("remarkZh(%q) = %q", in, got)
		}
	}
}

func TestFlightStatusAirport(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	// testNow is 08:00; the default window starts an hour earlier.
	out, err := c.FlightStatus(context.Background(), FlightStatusInput{Airport: "松山"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Airport.IATA != "TSA" || out.Direction != "departure" || out.Count != 2 {
		t.Fatalf("out = %+v", out)
	}
	first, second := out.Flights[0], out.Flights[1]
	if first.FlightNo != "ZZ9005" || first.Status != "取消" || first.To.Name != "澎湖機場" || first.Scheduled != "2026-12-21T07:40:00+08:00" {
		t.Errorf("first = %+v", first)
	}
	if second.FlightNo != "ZZ9003" || len(second.Codeshares) != 1 || second.Codeshares[0] != "YY7003" ||
		second.Status != "延遲" || second.Estimated != "2026-12-21T09:10:00+08:00" || second.To.Name != "東京羽田" || second.Aircraft != "A321" {
		t.Errorf("second = %+v", second)
	}
	calls := f.calls()
	if !strings.Contains(calls[0], "/Air/FIDS/Airport/Departure/TSA") || !strings.Contains(calls[0], "IsCargo=false") {
		t.Errorf("calls = %v", calls)
	}

	out, err = c.FlightStatus(context.Background(), FlightStatusInput{Airport: "TSA", TimeFrom: "06:00", Limit: 1})
	if err != nil || out.Count != 1 || !out.Truncated || out.Flights[0].FlightNo != "ZZ9001" || out.Flights[0].Actual == "" {
		t.Errorf("out = %+v, err = %v", out, err)
	}
}

func TestFlightStatusByNumber(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.FlightStatus(context.Background(), FlightStatusInput{FlightNo: "zz 0101"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || out.Airport != nil || out.Flights[0].To.Name != "東京成田" || out.Flights[0].From.Name != "臺灣桃園國際機場" || out.Flights[0].Status != "準時" || out.Flights[0].Gate != "A5" {
		t.Errorf("out = %+v", out)
	}
	q, _ := url.ParseQuery(strings.SplitN(f.calls()[0], "?", 2)[1])
	if q.Get("$filter") != "AirlineID eq 'ZZ' and FlightNumber eq '101'" {
		t.Errorf("query = %v", q)
	}
}

func TestFlightStatusErrors(t *testing.T) {
	c := newTestClient(t, newFakeTDX(t), nil)
	for _, in := range []FlightStatusInput{{}, {Airport: "成田"}, {Airport: "TSA", Direction: "both"}, {FlightNo: "101"}, {Airport: "TSA", TimeFrom: "8點"}} {
		if _, err := c.FlightStatus(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}

func TestOperatingFirst(t *testing.T) {
	main, cs := operatingFirst("AC6536", []string{"BR184", "NH5850"})
	if main != "BR184" || len(cs) != 2 || cs[0] != "AC6536" {
		t.Errorf("got %s %v", main, cs)
	}
	if main, cs := operatingFirst("CI101", nil); main != "CI101" || cs != nil {
		t.Errorf("got %s %v", main, cs)
	}
}
