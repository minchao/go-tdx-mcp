package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestSearchRailStations(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.SearchRailStations(context.Background(), SearchRailStationsInput{System: "metro", RailSystem: "北捷", Query: "台北車站"})
	if err != nil {
		t.Fatal(err)
	}
	// A transfer station has one ID per line.
	if out.Count != 2 || out.Stations[0].StationID != "BL12" || out.Stations[1].StationID != "R10" || out.Stations[0].RailSystem != "TRTC" {
		t.Errorf("stations = %+v", out.Stations)
	}
}

func TestSearchRailStationsMetroNeedsRailSystem(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	_, err := c.SearchRailStations(context.Background(), SearchRailStationsInput{System: "metro"})
	if err == nil || !strings.Contains(err.Error(), "rail_system") {
		t.Errorf("error = %v, want a hint to give rail_system", err)
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("upstream calls = %d, want 0", n)
	}
}

func TestRailTimetable(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.RailTimetable(context.Background(), RailTimetableInput{System: "tra", Origin: "台北車站", Destination: "彰化", Date: "2026-12-21", DepartAfter: "07:45", TrainTypes: []string{"自強"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Origin.StationID != "1000" || out.Destination.StationID != "3360" {
		t.Fatalf("stations = %+v %+v", out.Origin, out.Destination)
	}
	if out.Count != 2 || out.Trains[0].TrainNo != "151" || out.Trains[0].DurationMinutes != 125 || out.Trains[1].TrainNo != "123" {
		t.Errorf("trains = %+v", out.Trains)
	}

	// A later query of the same day reuses the cached timetable: the
	// cache key has no depart_after.
	out, err = c.RailTimetable(context.Background(), RailTimetableInput{System: "tra", Origin: "1000", Destination: "3360", Date: "2026-12-21", DepartAfter: "23:00"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || out.Trains[0].DurationMinutes != 90 {
		t.Errorf("overnight train = %+v, want 90 minutes", out.Trains)
	}
	if n := len(f.calls()); n != 2 {
		t.Errorf("upstream calls = %d, want 2", n)
	}
}

func TestRailTimetableUnknownStation(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	_, err := c.RailTimetable(context.Background(), RailTimetableInput{System: "thsr", Origin: "新左營", Destination: "台北"})
	if err == nil || !strings.Contains(err.Error(), "tdx_search_rail_stations") {
		t.Errorf("error = %v", err)
	}
}

func TestRailLiveBoard(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.RailLiveBoard(context.Background(), RailLiveBoardInput{System: "metro", RailSystem: "TRTC", Station: "台北車站"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Trains[0].Line != "淡水信義線" || *out.Trains[0].ETAMinutes != 1 {
		t.Errorf("trains = %+v", out.Trains)
	}
	calls := f.calls()
	q, _ := url.ParseQuery(strings.SplitN(calls[len(calls)-1], "?", 2)[1])
	if q.Get("$filter") != "StationID eq 'BL12' or StationID eq 'R10'" {
		t.Errorf("$filter = %q", q.Get("$filter"))
	}

	out, err = c.RailLiveBoard(context.Background(), RailLiveBoardInput{System: "tra", Station: "臺北"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || *out.Trains[0].DelayMinutes != 5 || out.Trains[0].Status != "誤點" || out.Trains[0].Direction != "逆行" {
		t.Errorf("tra board = %+v", out.Trains)
	}

	if _, err := c.RailLiveBoard(context.Background(), RailLiveBoardInput{System: "thsr", Station: "台北"}); err == nil || !strings.Contains(err.Error(), "tdx_get_rail_timetable") {
		t.Errorf("thsr error = %v", err)
	}
	if _, err := c.RailLiveBoard(context.Background(), RailLiveBoardInput{System: "metro", RailSystem: "貓纜", Station: "動物園"}); err == nil || !strings.Contains(err.Error(), "沒有提供") {
		t.Errorf("unsupported system error = %v", err)
	}
}

func TestRailFare(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.RailFare(context.Background(), RailFareInput{System: "thsr", Origin: "台北", Destination: "台中"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Fares[0].Price != 700 || out.Fares[0].CabinClass != "標準車廂" || out.Fares[1].CabinClass != "商務車廂" || out.Fares[0].FareClass != "成人" {
		t.Errorf("fares = %+v", out.Fares)
	}
	if len(out.Notes) == 0 {
		t.Error("want a note about the omitted commuter pass")
	}
}

func TestNormStation(t *testing.T) {
	for in, want := range map[string]string{"台北車站": "臺北", "臺鐵彰化站": "彰化", "高鐵台中站": "臺中", "站": "站", "Taipei Main Station": "taipeimainstation"} {
		if got := normStation(in); got != want {
			t.Errorf("normStation(%q) = %q, want %q", in, got, want)
		}
	}
}
