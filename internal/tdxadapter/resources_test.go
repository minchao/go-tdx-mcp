package tdxadapter

import (
	"context"
	"testing"
)

func TestRailStations(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	for _, system := range []string{"tra", "thsr"} {
		out, err := c.RailStations(context.Background(), system)
		if err != nil || out.Count == 0 || out.Count != len(out.Stations) || out.Stations[0].StationID == "" || out.Stations[0].Name == "" || (system == "tra" && out.Stations[0].Lat == 0) {
			t.Errorf("%s: out = %+v, err = %v", system, out, err)
		}
	}
	if _, err := c.RailStations(context.Background(), "metro"); err == nil {
		t.Error("metro: want an error")
	}
	// A second read is served from the cache.
	n := len(f.calls())
	if _, err := c.RailStations(context.Background(), "tra"); err != nil || len(f.calls()) != n {
		t.Errorf("calls %d → %d, err %v", n, len(f.calls()), err)
	}
}

func TestEntries(t *testing.T) {
	if e := CityEntries(); len(e) != 22 || len(e[0].Aliases) == 0 {
		t.Errorf("cities = %+v", e[:1])
	}
	for _, s := range MetroSystemEntries() {
		if (s.Code == "TRTC") != s.LiveBoard && (s.Code == "TRTC" || s.Code == "TMRT") {
			t.Errorf("%s live_board = %v", s.Code, s.LiveBoard)
		}
	}
}
