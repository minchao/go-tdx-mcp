//go:build integration

package tdxadapter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minchao/go-tdx"
)

// The integration tests call the real TDX API. They run one at a time and
// share one client, whose rate limiter (TDX_MCP_RATE_LIMIT, default 5/m)
// makes requests wait instead of failing: the timeout is longer than a
// rate-limit window.

var liveClient *Client

// recordKeep are the names and IDs the live tests and TestRecorded query,
// most specific first.
var recordKeep = []string{`"307"`, `"BL12"`, `"R10"`, `"高雄"`, `"左營"`, `"美麗島"`, `"西門"`, `"太魯閣線"`, `"皇冠北海岸線"`, "公館", "臺北車站", "臺北", "台北", "臺中", "台中"}

func live(t *testing.T) *Client {
	t.Helper()
	id, secret := os.Getenv("TDX_CLIENT_ID"), os.Getenv("TDX_CLIENT_SECRET")
	if id == "" || secret == "" {
		t.Skip("TDX_CLIENT_ID and TDX_CLIENT_SECRET are not set")
	}
	if liveClient == nil {
		n, period := 5, time.Minute
		if v := os.Getenv("TDX_MCP_RATE_LIMIT"); strings.HasSuffix(v, "/s") {
			period = time.Second
		}
		opts := Options{
			ClientID: strings.TrimSpace(id), ClientSecret: strings.TrimSpace(secret),
			RateLimitN: n, RateLimitPeriod: period,
			Timeout: 90 * time.Second, CallBudget: 3, CacheEnabled: true,
		}
		if os.Getenv("TDX_RECORD") == "1" {
			opts.Transport = &recorder{next: http.DefaultTransport, dir: filepath.Join("testdata", "recorded"), maxRows: 30, keep: recordKeep}
		}
		c, err := NewClient(opts)
		if err != nil {
			t.Fatal(err)
		}
		liveClient = c
	}
	return liveClient
}

func logJSON(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	t.Log(truncateRunes(string(b), 1500))
}

// TestLiveRateLimitHeaders records the rate-limit headers of the plan (§10).
func TestLiveRateLimitHeaders(t *testing.T) {
	live(t)
	hc := tdx.NewHTTPClient(context.Background(), strings.TrimSpace(os.Getenv("TDX_CLIENT_ID")), strings.TrimSpace(os.Getenv("TDX_CLIENT_SECRET")))
	// Uses the quota once, outside the shared limiter; a later 429 is
	// retried by go-tdx within the 90 s deadline.
	resp, err := hc.Get(tdx.ServerBasic + "/v2/Bus/Route/City/Taipei/307?$format=JSON&$top=1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for k, v := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "x-ratelimit") || k == "Retry-After" {
			t.Logf("%s: %v", k, v)
		}
	}
}

func TestLiveBus(t *testing.T) {
	c := live(t)
	ctx := context.Background()

	routes, err := c.SearchBusRoutes(ctx, SearchBusRoutesInput{City: "臺北市", Query: "307"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, routes)
	if routes.Count == 0 || routes.Routes[0].RouteName != "307" {
		t.Fatalf("want route 307 first")
	}

	arr, err := c.BusArrivals(ctx, BusArrivalsInput{City: "臺北市", RouteName: "307", StopName: "臺北車站"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, arr)
	if len(arr.Directions) == 0 {
		t.Fatal("no directions")
	}
	// The per-route paths may match partially (307 → 307區): check the
	// $filter kept only 307.
	stops, _ := c.busRouteStopsFor(ctx, busScope{City: cityByCode("Taipei")}, "307")
	for _, s := range stops {
		if s.RouteZh != "307" {
			t.Errorf("stop list has route %q", s.RouteZh)
		}
	}

	sched, err := c.BusSchedule(ctx, BusScheduleInput{City: "臺北市", RouteName: "307", StopName: "臺北車站", DepartAfter: "08:00", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, sched)
	if len(sched.Directions) == 0 {
		t.Error("no schedule")
	}
}

func TestLiveRail(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	date := time.Now().In(tdx.Taipei).AddDate(0, 0, 1).Format("2006-01-02")

	st, err := c.SearchRailStations(ctx, SearchRailStationsInput{System: "tra", Query: "臺北"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, st)

	tra, err := c.RailTimetable(ctx, RailTimetableInput{System: "tra", Origin: "臺北", Destination: "臺中", Date: date, DepartAfter: "08:00", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, tra)
	if tra.Count == 0 {
		t.Error("no TRA trains")
	}

	thsr, err := c.RailTimetable(ctx, RailTimetableInput{System: "thsr", Origin: "台北", Destination: "台中", Date: date, DepartAfter: "08:00", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, thsr)
	if thsr.Count == 0 {
		t.Error("no THSR trains")
	}

	fare, err := c.RailFare(ctx, RailFareInput{System: "thsr", Origin: "台北", Destination: "台中"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, fare)
	if fare.Count == 0 {
		t.Error("no fares")
	}

	board, err := c.RailLiveBoard(ctx, RailLiveBoardInput{System: "tra", Station: "臺北"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, board)

	metro, err := c.RailLiveBoard(ctx, RailLiveBoardInput{System: "metro", RailSystem: "TRTC", Station: "台北車站"})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, metro)
}

func TestLiveBike(t *testing.T) {
	c := live(t)
	out, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{City: "臺北市", Query: "捷運公館站", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, out)
	if out.Count == 0 || out.Stations[0].AvailableRent == nil {
		t.Error("no availability")
	}
	lat, lon := 25.0147, 121.5342
	near, err := c.BikeAvailability(context.Background(), BikeAvailabilityInput{Lat: &lat, Lon: &lon, RadiusM: 300, Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, near)
	if near.Count == 0 {
		t.Error("no nearby stations")
	}
}

func TestLiveBusByStops(t *testing.T) {
	c := live(t)
	out, err := c.SearchBusRoutes(context.Background(), SearchBusRoutesInput{City: "臺北市", FromStop: "捷運公館站", ToStop: "臺北車站", Scope: "city", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, out)
	if out.Count == 0 {
		t.Error("no routes from 捷運公館站 to 臺北車站")
	}
}

// TestLiveAlerts checks that each mode decodes. Alerts may be empty on a
// quiet day, so only TRA, which always reports its status, must have data.
func TestLiveAlerts(t *testing.T) {
	c := live(t)
	for _, in := range []ServiceAlertsInput{
		{Mode: "tra", IncludeNews: true},
		{Mode: "thsr"},
		{Mode: "metro", RailSystem: "TRTC"},
		{Mode: "bus", City: "臺北市", IncludeNews: true},
		{Mode: "ship"},
	} {
		out, err := c.ServiceAlerts(context.Background(), in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		logJSON(t, out)
		if in.Mode == "tra" && out.Status == "沒有進行中的通阻" {
			t.Error("TRA reported no status: the response may not have decoded")
		}
		if in.IncludeNews && len(out.News) == 0 {
			t.Logf("%s: no news", out.Scope)
		}
	}
}

func TestLiveCalendar(t *testing.T) {
	c := live(t)
	out, err := c.Calendar(context.Background(), CalendarInput{Year: 2027})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, out)
	if len(out.Holidays) == 0 || len(out.LongHolidays) == 0 {
		t.Error("no holidays: the response may not have decoded")
	}
}

func TestLiveNearby(t *testing.T) {
	c := live(t)
	lat, lon := 25.0478, 121.5170 // 臺北車站
	out, err := c.FindNearby(context.Background(), FindNearbyInput{Lat: &lat, Lon: &lon, RadiusM: 500, Types: NearbyTypes, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, out)
	for _, typ := range []string{placeBusStop, placeMetroStation, placeTRAStation, placeTHSRStation, placeBikeStation} {
		if out.TypeCounts[typ] == 0 {
			t.Errorf("no %s near 臺北車站", typ)
		}
	}
}

func TestLiveTourism(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, in := range []SearchTourismInput{
		{Category: "attraction", City: "臺北市", Keyword: "博物館", Limit: 5},
		{Category: "attraction", Keyword: "台灣", Limit: 5}, // 台/臺 or-filter
		{Category: "restaurant", City: "臺南市", Limit: 3},
		{Category: "hotel", City: "花蓮縣", Limit: 3},
		{Category: "event", City: "臺北市", Limit: 5},
	} {
		out, err := c.SearchTourism(ctx, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		logJSON(t, out)
		if out.Count == 0 {
			t.Errorf("%+v: no results", in)
		}
	}
}

func TestLiveFlights(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	dep, err := c.FlightStatus(ctx, FlightStatusInput{Airport: "松山", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, dep)
	arr, err := c.FlightStatus(ctx, FlightStatusInput{Airport: "桃園", Direction: "arrival", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, arr)
	if dep.Count == 0 || arr.Count == 0 {
		t.Fatalf("departures %d, arrivals %d", dep.Count, arr.Count)
	}
	no := dep.Flights[0].FlightNo
	one, err := c.FlightStatus(ctx, FlightStatusInput{FlightNo: no})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, one)
	if one.Count == 0 {
		t.Errorf("flight %s not found by number", no)
	}
}

func TestLiveQueryRaw(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, in := range []QueryRawInput{
		{Path: "/v2/Rail/Metro/StationExit/{RailSystem}", PathParams: map[string]string{"RailSystem": "TRTC"}, Filter: "StationID eq 'BL12'", Select: "ExitID,ExitName,StationID", Top: 5},
		{Path: "/v3/Rail/TRA/Station", Select: "StationID,StationName", Top: 3}, // v3 wraps rows in an object
		{Path: "/service/odata/V2/Tourism/Restaurant", Filter: "PostalAddress/City eq '嘉義市'", Top: 2},
		{Path: "/v2/Bus/Operator/City/{City}", PathParams: map[string]string{"City": "Taipei"}, Select: "OperatorID,OperatorName", Top: 3},
	} {
		out, err := c.QueryRaw(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", in.Path, err)
		}
		logJSON(t, out)
		if out.Bytes == 0 || out.Data == nil {
			t.Errorf("%s: empty", in.Path)
		}
	}
}

func TestLiveRailStationList(t *testing.T) {
	c := live(t)
	for _, system := range []string{"tra", "thsr"} {
		out, err := c.RailStations(context.Background(), system)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d stations, first %+v", system, out.Count, out.Stations[0])
		if out.Count < 10 {
			t.Errorf("%s: only %d stations", system, out.Count)
		}
	}
}

func TestLiveRailExt(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	seats, err := c.RailSeats(ctx, RailSeatsInput{System: "tra", Origin: "臺北", Destination: "高雄", Date: "tomorrow", DepartFrom: "08:00", DepartTo: "11:00", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, seats)
	if seats.Count == 0 {
		t.Error("no TRA seats")
	}
	if _, err := c.RailTimetable(ctx, RailTimetableInput{System: "thsr", Origin: "台北", Destination: "左營", Date: "tomorrow"}); err != nil {
		t.Fatal(err)
	}
	hs, err := c.RailSeats(ctx, RailSeatsInput{System: "thsr", Origin: "台北", Destination: "左營", Date: "tomorrow", DepartFrom: "08:00", DepartTo: "11:00", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	logJSON(t, hs)
	if hs.Count == 0 || hs.Trains[0].Departure == "" {
		t.Error("no THSR seats with times")
	}
	if seats.Count > 0 {
		pos, err := c.TrainPosition(ctx, TrainPositionInput{TrainNo: seats.Trains[0].TrainNo})
		if err != nil {
			t.Fatal(err)
		}
		logJSON(t, pos)
	}
	for _, in := range []MetroInfoInput{
		{RailSystem: "北捷", Info: "first_last", Station: "台北車站"},
		{RailSystem: "北捷", Info: "frequency", Station: "公館"},
		{RailSystem: "北捷", Info: "travel_time", Station: "台北車站", ToStation: "西門"},
		{RailSystem: "高捷", Info: "travel_time", Station: "左營", ToStation: "美麗島"},
	} {
		out, err := c.MetroInfo(ctx, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		logJSON(t, out)
		if len(out.FirstLast)+len(out.Frequency) == 0 && out.TravelTime == nil {
			t.Errorf("%+v: empty", in)
		}
	}
}

func TestLiveFlightSchedule(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, in := range []FlightScheduleInput{
		{Origin: "松山", Destination: "金門", IncludeMetar: true, Limit: 5},
		{Origin: "桃園", Destination: "NRT", Date: "tomorrow", Limit: 5},
	} {
		out, err := c.FlightSchedule(ctx, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		logJSON(t, out)
		if out.Count == 0 {
			t.Errorf("%+v: no flights", in)
		}
	}
}

func TestLiveTourismDetail(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, q := range []struct{ category, keyword, include string }{
		{"attraction", "故宮", "service_time"},
		{"attraction", "故宮", "fee"},
		{"hotel", "圓山大飯店", ""},
	} {
		found, err := c.SearchTourism(ctx, SearchTourismInput{Category: q.category, City: "Taipei", Keyword: q.keyword, Limit: 1})
		if err != nil || len(found.Places) == 0 {
			t.Fatalf("%s: search: %v %+v", q.keyword, err, found)
		}
		out, err := c.TourismDetail(ctx, TourismDetailInput{Category: q.category, ID: found.Places[0].ID, Include: q.include})
		if err != nil {
			t.Fatalf("%s: %v", q.keyword, err)
		}
		if out.Description == "" {
			t.Errorf("%s: no description", q.keyword)
		}
		out.Description = truncateRunes(out.Description, 30)
		logJSON(t, out)
		if out.Name == "" {
			t.Errorf("%s: no name", q.keyword)
		}
	}
}

func TestLiveFerrySchedule(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, in := range []FerryScheduleInput{
		{Area: "澎湖", Route: "七美", After: "00:00", Limit: 5},
		{Area: "高雄", Route: "旗津", After: "00:00", Limit: 5},
		{Area: "新北", After: "00:00", Limit: 5},
	} {
		out, err := c.FerrySchedule(ctx, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		logJSON(t, out)
		if out.Count == 0 && len(out.Frequencies) == 0 {
			t.Errorf("%+v: no sailings", in)
		}
	}
}

func TestLiveTaiwanTripBus(t *testing.T) {
	c := live(t)
	ctx := context.Background()
	for _, in := range []TaiwanTripBusInput{
		{Route: "太魯閣線", Limit: 5},
		{Route: "皇冠北海岸線", Stop: "野柳"},
	} {
		out, err := c.TaiwanTripBus(ctx, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		out.Price = truncateRunes(out.Price, 40)
		logJSON(t, out)
		if out.RouteUID == "" {
			t.Errorf("%+v: no route", in)
		}
	}
}
