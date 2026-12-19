package tdxadapter

import (
	"context"
	"strings"
	"testing"
)

func TestFindNearby(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	lat, lon := 25.0478, 121.5170
	out, err := c.FindNearby(context.Background(), FindNearbyInput{Lat: &lat, Lon: &lon})
	if err != nil {
		t.Fatal(err)
	}
	// Transport only by default; the far stop and the attraction are left
	// out. Two records at one spot merge; the stop across the road stays.
	var got []string
	for _, p := range out.Places {
		got = append(got, p.Type+":"+p.Name)
	}
	if strings.Join(got, ",") != "tra_station:臺北,bike_station:YouBike2.0_捷運台北車站,bus_stop:臺北車站(忠孝),bus_stop:臺北車站(忠孝),metro_station:台北車站" {
		t.Errorf("places = %v", got)
	}
	if out.Places[0].DistanceM != 0 || out.TypeCounts["bus_stop"] != 2 || out.Places[2].Merged != 2 || out.Places[3].Merged != 0 {
		t.Errorf("out = %+v", out)
	}
	call := f.calls()[0]
	if !strings.Contains(call, "/api/tourism/service/odata/V2/Tourism/Nearby?") || !strings.Contains(call, "Distance=300") || !strings.Contains(call, "Y=25.0478") {
		t.Errorf("request = %s", call)
	}
}

func TestFindNearbyTypes(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	lat, lon := 25.0478, 121.5170
	out, err := c.FindNearby(context.Background(), FindNearbyInput{Lat: &lat, Lon: &lon, RadiusM: 1000, Types: []string{"attraction", "metro_station"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Places[0].Type != "metro_station" || out.Places[1].Name != "國立臺灣博物館" {
		t.Errorf("places = %+v", out.Places)
	}
	for _, in := range []FindNearbyInput{{}, {Lat: &lat, Lon: &lat}, {Lat: &lat, Lon: &lon, Types: []string{"airport"}}} {
		if _, err := c.FindNearby(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
