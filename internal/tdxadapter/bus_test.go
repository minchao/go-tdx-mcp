package tdxadapter

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSearchBusRoutesByName(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	ctx := context.Background()

	out, err := c.SearchBusRoutes(ctx, SearchBusRoutesInput{City: "台北", Query: "307"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Routes[0].RouteName != "307" || out.Routes[1].RouteName != "307區" {
		t.Fatalf("routes = %+v, want 307 then 307區", out.Routes)
	}
	if out.Routes[0].Operators[0] != "首都客運" || out.Routes[0].Departure != "撫遠街" {
		t.Errorf("route = %+v", out.Routes[0])
	}
	if out.Scope != "臺北市" {
		t.Errorf("scope = %q", out.Scope)
	}

	// The route list is cached: a second search sends nothing.
	if _, err := c.SearchBusRoutes(ctx, SearchBusRoutesInput{City: "Taipei", Query: "紅30"}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1: %v", n, f.calls())
	}
	if !strings.Contains(f.calls()[0], "%24format=JSON") {
		t.Errorf("request %q lacks $format=JSON", f.calls()[0])
	}
}

func TestSearchBusRoutesByStops(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)

	out, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市", FromStop: "松山車站", ToStop: "臺北車站"})
	if err != nil {
		t.Fatal(err)
	}
	// 307 direction 0 passes 松山車站 (2) then 台北車站 (3); direction 1
	// passes them in the other order; the intercity route never reaches
	// 臺北車站.
	if out.Count != 1 {
		t.Fatalf("matches = %+v, want 1", out.Matches)
	}
	m := out.Matches[0]
	if m.RouteName != "307" || m.Direction != 0 || m.From.Sequence != 2 || m.To.Sequence != 3 || m.StopsBetween != 1 || m.InterCity {
		t.Errorf("match = %+v", m)
	}
	if out.Scope != "臺北市、公路客運" {
		t.Errorf("scope = %q", out.Scope)
	}
	if n := len(f.calls()); n != 2 {
		t.Errorf("upstream calls = %d, want 2 (city and intercity stop lists)", n)
	}
}

func TestSearchBusRoutesByStopsNotFound(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市", FromStop: "西門", ToStop: "撫遠街", Scope: "city", Operator: "欣欣"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 0 || len(out.Notes) == 0 || !strings.Contains(strings.Join(out.Notes, ""), "找不到") {
		t.Errorf("out = %+v, want no match with a note", out)
	}
}

func TestSearchBusRoutesErrors(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	ctx := context.Background()
	cases := []struct {
		in   SearchBusRoutesInput
		want string
	}{
		{SearchBusRoutesInput{City: "臺北市", Query: "307", FromStop: "a", ToStop: "b"}, "不能同時使用"},
		{SearchBusRoutesInput{City: "臺北市", FromStop: "a"}, "同時指定"},
		{SearchBusRoutesInput{FromStop: "a", ToStop: "b"}, "scope=both 需要指定 city"},
		{SearchBusRoutesInput{City: "新竹", Query: "1"}, "有歧義"},
	}
	for _, tc := range cases {
		if _, err := c.SearchBusRoutes(ctx, tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("SearchBusRoutes(%+v) error = %v, want %q", tc.in, err, tc.want)
		}
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("upstream calls = %d, want 0", n)
	}
}

func TestBusArrivals(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "307"})
	if err != nil {
		t.Fatal(err)
	}
	// The per-route stop list also returns 307區, which is filtered out.
	if len(out.Directions) != 2 {
		t.Fatalf("directions = %d, want 2", len(out.Directions))
	}
	d0 := out.Directions[0]
	if d0.Direction != 0 || d0.From != "撫遠街" || d0.To != "板橋前站" || len(d0.Stops) != 5 {
		t.Fatalf("direction 0 = %+v", d0)
	}
	first, third := d0.Stops[0], d0.Stops[2]
	if first.ETAMinutes != nil || first.Status != "末班車已過" || first.Plate != "" {
		t.Errorf("first stop = %+v, want no ETA after the last bus", first)
	}
	if third.ETAMinutes == nil || *third.ETAMinutes != 3 || third.Plate != "KKA-001" {
		t.Errorf("third stop = %+v, want 3 minutes", third)
	}
	if out.UpdatedAt != "2026-12-19T08:00:00+08:00" {
		t.Errorf("updated_at = %q", out.UpdatedAt)
	}
	calls := f.calls()
	if len(calls) != 2 {
		t.Fatalf("calls = %v", calls)
	}
	// Route names in paths may match partially, so an exact $filter is added.
	q, _ := url.ParseQuery(strings.SplitN(calls[1], "?", 2)[1])
	if q.Get("$filter") != "RouteName/Zh_tw eq '307'" {
		t.Errorf("$filter = %q", q.Get("$filter"))
	}
}

func TestBusArrivalsStopWindow(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	dir := 1
	out, err := c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "307", StopName: "台北車站", Direction: &dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Directions) != 1 {
		t.Fatalf("directions = %+v", out.Directions)
	}
	stops := out.Directions[0].Stops
	if len(stops) != 5 || stops[2].Name != "臺北車站" || stops[2].ETAMinutes == nil || *stops[2].ETAMinutes != 2 {
		t.Errorf("stops = %+v", stops)
	}

	_, err = c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "307", StopName: "不存在"})
	if err == nil || !strings.Contains(err.Error(), "沒有站牌") {
		t.Errorf("unknown stop error = %v", err)
	}
}

func TestBusArrivalsBudget(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, func(o *Options) { o.CallBudget = 1 })
	_, err := c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "307"})
	var be *BudgetError
	if !errors.As(err, &be) || be.Need != 2 || be.Limit != 1 {
		t.Fatalf("error = %v, want budget error 2 > 1", err)
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("upstream calls = %d, want 0: the budget is checked before sending", n)
	}
}

func TestBusArrivalsUsesCityStopList(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, func(o *Options) { o.CallBudget = 1 })
	// Cache the scope-wide stop list, as tdx_search_bus_routes does.
	if _, err := c.busAllStops(context.Background(), busScope{City: cityByCode("Taipei")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "307"}); err != nil {
		t.Fatalf("with the city stop list cached one request suffices: %v", err)
	}
	if n := len(f.calls()); n != 2 {
		t.Errorf("upstream calls = %d, want 2", n)
	}
}

func TestBusArrivalsRouteNotFound(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v2/Bus/StopOfRoute/City/Taipei/999", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	})
	_, err := c.BusArrivals(context.Background(), BusArrivalsInput{City: "臺北市", RouteName: "999"})
	if err == nil || !strings.Contains(err.Error(), "tdx_search_bus_routes") {
		t.Errorf("error = %v, want a hint to search routes", err)
	}
	if n := len(f.calls()); n != 1 {
		t.Errorf("upstream calls = %d, want 1: the error path sends no extra request", n)
	}
}

func TestBusSchedule(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	dir := 0
	// 2026-12-21 is a working Monday: trip 2 runs only on non-holidays.
	out, err := c.BusSchedule(context.Background(), BusScheduleInput{City: "臺北市", RouteName: "307", Direction: &dir, StopName: "臺北車站", DepartAfter: "06:30"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Directions) != 1 {
		t.Fatalf("directions = %+v", out.Directions)
	}
	got := tripTimes(out.Directions[0].Trips)
	if got != "07:25,08:30" {
		t.Errorf("trips = %s, want 07:25,08:30", got)
	}
	if out.ServiceBasis != "weekday" {
		t.Errorf("basis = %s", out.ServiceBasis)
	}

	// 2026-12-25 is a national holiday: trip 2 (NationalHolidays = 0) does not run.
	out, err = c.BusSchedule(context.Background(), BusScheduleInput{City: "臺北市", RouteName: "307", Direction: &dir, Date: "2026-12-25"})
	if err != nil {
		t.Fatal(err)
	}
	if got := tripTimes(out.Directions[0].Trips); got != "06:00,08:00" || out.ServiceBasis != "national_holiday" {
		t.Errorf("holiday trips = %s basis %s, want 06:00,08:00 national_holiday", got, out.ServiceBasis)
	}
}

func TestBusScheduleFirstStopOnly(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	dir := 1
	// The return timetable only has the first stop's times.
	out, err := c.BusSchedule(context.Background(), BusScheduleInput{City: "臺北市", RouteName: "307", Direction: &dir, StopName: "臺北車站"})
	if err != nil {
		t.Fatal(err)
	}
	if got := tripTimes(out.Directions[0].Trips); got != "06:30,09:10" {
		t.Errorf("trips = %s, want the first-stop departures", got)
	}
	if !strings.Contains(strings.Join(out.Notes, ""), "tdx_get_bus_arrivals") {
		t.Errorf("notes = %v", out.Notes)
	}
	if n := len(f.calls()); n > 2 {
		t.Errorf("upstream calls = %d, want at most 2 (schedule, calendar)", n)
	}
}

func TestBusScheduleStopNotFound(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	dir := 0
	_, err := c.BusSchedule(context.Background(), BusScheduleInput{City: "臺北市", RouteName: "307", Direction: &dir, StopName: "不存在的站"})
	if err == nil || !strings.Contains(err.Error(), "找不到站牌") {
		t.Errorf("err = %v", err)
	}
}

func tripTimes(trips []BusTripTime) string {
	var s []string
	for _, t := range trips {
		s = append(s, t.Time)
	}
	return strings.Join(s, ",")
}

func TestBusScheduleHeadwayWithStop(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	f.override("/api/basic/v2/Bus/Schedule/City/Taipei/307", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"RouteUID":"TPE16111","RouteID":"16111","RouteName":{"Zh_tw":"307"},"SubRouteUID":"TPE161110","SubRouteID":"161110","SubRouteName":{"Zh_tw":"307"},"Direction":0,
 "Frequencys":[{"StartTime":"05:30","EndTime":"23:00","MinHeadwayMins":5,"MaxHeadwayMins":10,"ServiceDay":{"Sunday":1,"Monday":1,"Tuesday":1,"Wednesday":1,"Thursday":1,"Friday":1,"Saturday":1}}]}]`))
	})
	out, err := c.BusSchedule(context.Background(), BusScheduleInput{City: "臺北市", RouteName: "307", StopName: "臺北車站"})
	if err != nil || len(out.Directions) != 1 || len(out.Directions[0].Headways) != 1 {
		t.Errorf("out = %+v, err = %v; a headway route has no stop times to look up", out, err)
	}
}
