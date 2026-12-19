package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestQueryRaw(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.QueryRaw(context.Background(), QueryRawInput{
		Path: "/v2/Bus/Route/City/{City}", PathParams: map[string]string{"City": "Taipei"},
		Filter: "RouteName/Zh_tw eq '307'", Select: "RouteUID,RouteName", Top: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count == nil || *out.Count == 0 || out.Bytes == 0 || out.Summary == "" || !strings.HasPrefix(out.Query, "/v2/Bus/Route/City/Taipei?$filter=RouteName/Zh_tw eq '307'&$format=JSON") {
		t.Errorf("out = %+v", out)
	}
	call := f.calls()[0]
	u, _ := url.Parse("http://x" + call)
	q := u.Query()
	if u.Path != "/api/basic/v2/Bus/Route/City/Taipei" || q.Get("$top") != "5" || q.Get("$format") != "JSON" || q.Get("$select") != "RouteUID,RouteName" {
		t.Errorf("call = %s", call)
	}
}

func TestQueryRawTourismAndLimits(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.QueryRaw(context.Background(), QueryRawInput{Path: "/service/odata/V2/Tourism/Attraction"})
	if err != nil || out.Count == nil || *out.Count != 2 {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	if call := f.calls()[0]; !strings.HasPrefix(call, "/api/tourism/service/odata/V2/Tourism/Attraction?") || strings.Contains(call, "format") || !strings.Contains(call, "%24top=30") {
		t.Errorf("call = %s", call)
	}
	_, err = c.QueryRaw(context.Background(), QueryRawInput{Path: "/service/odata/V2/Tourism/Attraction", MaxBytes: 100})
	if err == nil || !strings.Contains(err.Error(), "max_bytes") {
		t.Errorf("err = %v", err)
	}
}

func TestBuildRawErrors(t *testing.T) {
	route := "/v2/Bus/Route/City/{City}"
	city := map[string]string{"City": "Taipei"}
	for _, tc := range []struct {
		in   QueryRawInput
		want string
	}{
		{QueryRawInput{Path: "/v2/Rail/TRA/Station"}, "v3"},
		{QueryRawInput{Path: "/v2/Bus/Shape/City/{City}"}, "Shape"},
		{QueryRawInput{Path: "/v2/Bus/Route/City/Taipei?$top=1"}, "查詢字串"},
		{QueryRawInput{Path: route}, "缺少 path_params.City"},
		{QueryRawInput{Path: route, PathParams: map[string]string{"City": "Tokyo"}}, "其中之一"},
		{QueryRawInput{Path: route, PathParams: map[string]string{"City": "Taipei", "Route": "1"}}, "沒有 path 參數"},
		{QueryRawInput{Path: "/v2/Bus/Route/City/{City}/{RouteName}", PathParams: map[string]string{"City": "Taipei", "RouteName": "../x"}}, "不允許"},
		{QueryRawInput{Path: route, PathParams: city, Params: map[string]string{"$top": "5"}}, "各自的欄位"},
		{QueryRawInput{Path: "/v2/Air/FIDS/Airport/Departure/{IATA}", PathParams: map[string]string{"IATA": "TPE"}, Params: map[string]string{"IsCargo": "maybe"}}, "boolean"},
		{QueryRawInput{Path: "/v2/Bike/Station/NearBy"}, "$spatialFilter"},
		{QueryRawInput{Path: route, PathParams: city, Filter: "a\nb"}, "控制字元"},
		{QueryRawInput{Path: route, PathParams: city, Skip: -1}, "負數"},
		{QueryRawInput{Path: "/service/odata/V2/Tourism/Hotel/{HotelID}", PathParams: map[string]string{"HotelID": "H1"}, Top: 5}, "不接受 top；只接受 select"},
		{QueryRawInput{Path: "/v2/Air/Airport/{IATA}", PathParams: map[string]string{"IATA": "TSA"}, Filter: "x"}, "不接受 filter 等 OData 參數"},
	} {
		if _, _, _, err := buildRaw(tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err = %v, want %q", tc.in, err, tc.want)
		}
	}
	_, path, q, err := buildRaw(QueryRawInput{Path: "/v2/Bus/Route/City/{City}/{RouteName}", PathParams: map[string]string{"City": "Taipei", "RouteName": "紅 30"}, Top: 999})
	if err != nil || path != "/v2/Bus/Route/City/Taipei/%E7%B4%85%2030" || q.Get("$top") != "200" {
		t.Errorf("path = %s, q = %v, err = %v", path, q, err)
	}
}

func TestQueryRawSearch(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.QueryRaw(context.Background(), QueryRawInput{Search: "metro stationexit"})
	if err != nil || len(out.Endpoints) != 1 || out.Endpoints[0].Path != "/v2/Rail/Metro/StationExit/{RailSystem}" || len(out.Endpoints[0].Params["RailSystem"]) == 0 {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	out, err = c.QueryRaw(context.Background(), QueryRawInput{Search: "Bus"})
	if err != nil || len(out.Endpoints) != rawSearchLimit || !out.Truncated {
		t.Errorf("bus: %d endpoints, truncated %v, err %v", len(out.Endpoints), out.Truncated, err)
	}
	out, _ = c.QueryRaw(context.Background(), QueryRawInput{Search: "FIDS Departure {IATA}"})
	if len(out.Endpoints) != 1 || out.Endpoints[0].Query[0] != "IsCargo (boolean)" {
		t.Errorf("fids = %+v", out.Endpoints)
	}
	if len(f.calls()) != 0 {
		t.Errorf("search sent requests: %v", f.calls())
	}
	if _, err := c.QueryRaw(context.Background(), QueryRawInput{}); err == nil {
		t.Error("want an error without path or search")
	}
}

func TestRowCount(t *testing.T) {
	for _, tc := range []struct {
		v  any
		n  int
		ok bool
	}{
		{[]any{1, 2}, 2, true},
		{map[string]any{"value": []any{1}}, 1, true},
		{map[string]any{"UpdateTime": "x", "Stations": []any{1, 2, 3}}, 3, true},
		{map[string]any{"A": []any{1}, "B": []any{}}, 0, false},
		{map[string]any{"A": "x"}, 0, false},
	} {
		if n, ok := rowCount(tc.v); n != tc.n || ok != tc.ok {
			t.Errorf("rowCount(%v) = %d, %v", tc.v, n, ok)
		}
	}
}

func TestBuildRawSingleRecord(t *testing.T) {
	_, path, q, err := buildRaw(QueryRawInput{Path: "/service/odata/V2/Tourism/Hotel/{HotelID}", PathParams: map[string]string{"HotelID": "H_001"}, Select: "HotelName"})
	if err != nil || path != "/service/odata/V2/Tourism/Hotel/H_001" || q.Has("$top") || q.Get("$select") != "HotelName" {
		t.Errorf("path = %s, q = %v, err = %v", path, q, err)
	}
}
