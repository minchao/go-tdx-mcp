package tdxadapter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tdx "github.com/minchao/go-tdx"
)

// TestRecorded runs the tools on responses recorded from the real API
// (TDX_RECORD=1, see integration_test.go) and asserts that the main arrays
// are not empty: a mismatch between the spec and the real format decodes
// to empty data without an error (§1.4).
func TestRecorded(t *testing.T) {
	root := filepath.Join("testdata", "recorded")
	if _, err := os.Stat(root); err != nil {
		t.Skip("no recorded fixtures")
	}
	f := newFakeTDXAt(t, root)
	c := newTestClient(t, f, func(o *Options) { o.CallBudget = 10 })
	ctx := context.Background()
	// need skips a subtest whose recordings are missing (not recorded yet,
	// or deleted to re-record).
	need := func(t *testing.T, paths ...string) {
		t.Helper()
		for _, p := range paths {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)+".json")); err != nil {
				t.Skipf("no recording of %s: run the integration tests with TDX_RECORD=1", p)
			}
		}
	}
	date := func(pattern string) string {
		m, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if len(m) == 0 {
			t.Fatalf("no recording matches %s", pattern)
		}
		return strings.TrimSuffix(filepath.Base(m[0]), ".json")
	}

	t.Run("bus routes", func(t *testing.T) {
		need(t, "basic/v2/Bus/Route/City/Taipei")
		out, err := c.SearchBusRoutes(ctx, SearchBusRoutesInput{City: "臺北市", Query: "307"})
		if err != nil || out.Count == 0 || out.Routes[0].RouteName != "307" {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("bus routes by stops", func(t *testing.T) {
		need(t, "basic/v2/Bus/StopOfRoute/City/Taipei")
		out, err := c.SearchBusRoutes(ctx, SearchBusRoutesInput{City: "臺北市", FromStop: "捷運公館站", ToStop: "臺北車站", Scope: "city"})
		if err != nil || out.Count == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("bus arrivals", func(t *testing.T) {
		need(t, "basic/v2/Bus/StopOfRoute/City/Taipei/307", "basic/v2/Bus/EstimatedTimeOfArrival/City/Taipei/307")
		out, err := c.BusArrivals(ctx, BusArrivalsInput{City: "臺北市", RouteName: "307"})
		if err != nil || len(out.Directions) == 0 || len(out.Directions[0].Stops) == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
		withETA := 0
		for _, d := range out.Directions {
			for _, s := range d.Stops {
				if s.Status != "無資料" {
					withETA++
				}
			}
		}
		if withETA == 0 {
			t.Error("no stop matched an estimate")
		}
	})
	t.Run("bus schedule headways", func(t *testing.T) {
		need(t, "basic/v2/Bus/Schedule/City/Taipei/307")
		out, err := c.BusSchedule(ctx, BusScheduleInput{City: "臺北市", RouteName: "307"})
		if err != nil || len(out.Directions) == 0 || len(out.Directions[0].Headways) == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("bus schedule first stop only", func(t *testing.T) {
		// Keelung 6034 only has the first stop's times.
		need(t, "basic/v2/Bus/Schedule/City/Keelung/6034")
		out, err := c.BusSchedule(ctx, BusScheduleInput{City: "基隆市", RouteName: "6034", StopName: "東勢坑二號橋"})
		if err != nil || len(out.Directions) == 0 || len(out.Directions[0].Trips) == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
		if !strings.Contains(strings.Join(out.Notes, ""), "tdx_get_bus_arrivals") {
			t.Errorf("notes = %v", out.Notes)
		}
	})
	t.Run("rail", func(t *testing.T) {
		need(t, "basic/v3/Rail/TRA/Station", "basic/v2/Rail/THSR/Station", "basic/v2/Rail/Metro/Station/TRTC")
		st, err := c.SearchRailStations(ctx, SearchRailStationsInput{System: "tra", Query: "臺北"})
		if err != nil || st.Count == 0 {
			t.Fatalf("stations = %+v, err = %v", st, err)
		}
		tra, err := c.RailTimetable(ctx, RailTimetableInput{System: "tra", Origin: "臺北", Destination: "臺中", Date: date("basic/v3/Rail/TRA/DailyTrainTimetable/OD/1000/to/3300/*.json")})
		if err != nil || tra.Count == 0 {
			t.Fatalf("tra = %+v, err = %v", tra, err)
		}
		thsr, err := c.RailTimetable(ctx, RailTimetableInput{System: "thsr", Origin: "台北", Destination: "台中", Date: date("basic/v2/Rail/THSR/DailyTimetable/OD/1000/to/1040/*.json")})
		if err != nil || thsr.Count == 0 {
			t.Fatalf("thsr = %+v, err = %v", thsr, err)
		}
		fare, err := c.RailFare(ctx, RailFareInput{System: "thsr", Origin: "台北", Destination: "台中"})
		if err != nil || fare.Count == 0 {
			t.Fatalf("fare = %+v, err = %v", fare, err)
		}
		board, err := c.RailLiveBoard(ctx, RailLiveBoardInput{System: "tra", Station: "臺北"})
		if err != nil || board.Count == 0 {
			t.Fatalf("tra board = %+v, err = %v", board, err)
		}
		metro, err := c.RailLiveBoard(ctx, RailLiveBoardInput{System: "metro", RailSystem: "TRTC", Station: "台北車站"})
		if err != nil || metro.Count == 0 {
			t.Fatalf("metro board = %+v, err = %v", metro, err)
		}
	})
	t.Run("alerts", func(t *testing.T) {
		need(t, "basic/v3/Rail/TRA/Alert", "basic/v3/Rail/TRA/News", "basic/v2/Bus/Alert/City/Taipei")
		tra, err := c.ServiceAlerts(ctx, ServiceAlertsInput{Mode: "tra", IncludeNews: true})
		if err != nil || tra.Status == "沒有進行中的通阻" || len(tra.News) == 0 {
			t.Fatalf("tra = %+v, err = %v", tra, err)
		}
		bus, err := c.ServiceAlerts(ctx, ServiceAlertsInput{Mode: "bus", City: "臺北市"})
		if err != nil || bus.Count == 0 || bus.Alerts[0].Title == "" {
			t.Fatalf("bus = %+v, err = %v", bus, err)
		}
	})
	t.Run("calendar", func(t *testing.T) {
		need(t, "basic/v2/Basic/Calendar/Year/2027")
		out, err := c.Calendar(ctx, CalendarInput{Year: 2027})
		if err != nil || len(out.Holidays) < 10 || len(out.LongHolidays) == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("nearby", func(t *testing.T) {
		need(t, "tourism/service/odata/V2/Tourism/Nearby")
		lat, lon := 25.0478, 121.5170
		out, err := c.FindNearby(ctx, FindNearbyInput{Lat: &lat, Lon: &lon, RadiusM: 500, Types: NearbyTypes, Limit: 50})
		if err != nil || out.TypeCounts["tra_station"] == 0 || out.TypeCounts["bus_stop"] == 0 {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("tourism", func(t *testing.T) {
		need(t, "tourism/service/odata/V2/Tourism/Attraction", "tourism/service/odata/V2/Tourism/Event")
		// Recordings are keyed by path: the last attraction query of
		// TestLiveTourism (keyword 台灣) is the one on disk.
		out, err := c.SearchTourism(ctx, SearchTourismInput{Category: "attraction", Keyword: "台灣", Limit: 5})
		if err != nil || out.Count == 0 || out.Places[0].City == "" {
			t.Fatalf("attraction = %+v, err = %v", out, err)
		}
		ev, err := c.SearchTourism(ctx, SearchTourismInput{Category: "event", City: "臺北市", Limit: 5})
		if err != nil || ev.Count == 0 {
			t.Fatalf("event = %+v, err = %v", ev, err)
		}
	})
	t.Run("flights", func(t *testing.T) {
		need(t, "basic/v2/Air/FIDS/Airport/Departure/TSA", "basic/v2/Air/FIDS/Airport/Arrival/TPE", "basic/v2/Air/FIDS/Flight", "basic/v2/Air/Airport")
		// Flights are filtered by time of day: run on the recording's day.
		var rows []struct{ FlightDate string }
		b, _ := os.ReadFile(filepath.Join(root, "basic", "v2", "Air", "FIDS", "Airport", "Departure", "TSA.json"))
		if err := json.Unmarshal(b, &rows); err != nil || len(rows) == 0 {
			t.Fatalf("recording: %v", err)
		}
		day, err := time.ParseInLocation(time.DateOnly, rows[0].FlightDate, tdx.Taipei)
		if err != nil {
			t.Fatal(err)
		}
		fc := newTestClient(t, f, func(o *Options) { o.CallBudget = 10 })
		fc.now = func() time.Time { return day.Add(12 * time.Hour) }
		for _, in := range []FlightStatusInput{{Airport: "松山", TimeFrom: "00:00"}, {Airport: "桃園", Direction: "arrival", TimeFrom: "00:00"}} {
			out, err := fc.FlightStatus(ctx, in)
			if err != nil || out.Count == 0 || out.Flights[0].Scheduled == "" || out.Flights[0].Status == "" {
				t.Fatalf("%+v: out = %+v, err = %v", in, out, err)
			}
		}
		one, err := fc.FlightStatus(ctx, FlightStatusInput{FlightNo: "BR190"})
		if err != nil || one.Count == 0 || one.Flights[0].To.Name == "" {
			t.Fatalf("flight = %+v, err = %v", one, err)
		}
	})
	t.Run("rail ext", func(t *testing.T) {
		need(t, "basic/v2/Rail/Metro/FirstLastTimetable/TRTC", "basic/v2/Rail/Metro/Frequency/TRTC", "basic/v2/Rail/Metro/S2STravelTime/KRTC", "basic/v2/Rail/Metro/Station/KRTC")
		for _, in := range []MetroInfoInput{
			{RailSystem: "TRTC", Info: "first_last", Station: "台北車站"},
			{RailSystem: "TRTC", Info: "frequency", Line: "G"},
			{RailSystem: "KRTC", Info: "travel_time", Station: "左營", ToStation: "美麗島"},
		} {
			out, err := c.MetroInfo(ctx, in)
			if err != nil || len(out.FirstLast)+len(out.Frequency) == 0 && out.TravelTime == nil {
				t.Fatalf("%+v: out = %+v, err = %v", in, out, err)
			}
		}
		day := date("basic/v3/Rail/TRA/AvailableSeatStatus/TrainDate/*")
		seats, err := c.RailSeats(ctx, RailSeatsInput{System: "tra", Origin: "臺北", Destination: "高雄", Date: day, DepartFrom: "08:00", DepartTo: "11:00"})
		if err != nil || seats.Count == 0 || seats.Trains[0].Standard == "" || seats.Trains[0].Fare == 0 {
			t.Fatalf("tra seats = %+v, err = %v", seats, err)
		}
		hs, err := c.RailSeats(ctx, RailSeatsInput{System: "thsr", Origin: "台北", Destination: "左營", Date: day, DepartFrom: "08:00", DepartTo: "11:00"})
		// The timetable recording is trimmed, so only some trains get times.
		if err != nil || hs.Count == 0 || !slices.ContainsFunc(hs.Trains, func(s RailSeat) bool { return s.Departure != "" }) {
			t.Fatalf("thsr seats = %+v, err = %v", hs, err)
		}
	})
	t.Run("flight schedule", func(t *testing.T) {
		need(t, "basic/v2/Air/GeneralSchedule/Domestic", "basic/v2/Air/METAR/Airport/TSA")
		// Run on the recording's day: the schedule is filtered by weekday.
		var metar []struct{ ObservationTime string }
		b, _ := os.ReadFile(filepath.Join(root, "basic", "v2", "Air", "METAR", "Airport", "TSA.json"))
		if err := json.Unmarshal(b, &metar); err != nil || len(metar) == 0 {
			t.Fatalf("recording: %v", err)
		}
		day := metar[0].ObservationTime[:10]
		out, err := c.FlightSchedule(ctx, FlightScheduleInput{Origin: "松山", Destination: "金門", Date: day, IncludeMetar: true})
		if err != nil || out.Count == 0 || out.Flights[0].Departure == "" || out.Metar == nil || out.Metar.Weather == "" {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("tourism detail", func(t *testing.T) {
		dir := filepath.Join(root, "tourism", "service", "odata", "V2", "Tourism", "Hotel")
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		if len(files) == 0 {
			t.Skip("no recording")
		}
		id := strings.TrimSuffix(filepath.Base(files[0]), ".json")
		out, err := c.TourismDetail(ctx, TourismDetailInput{Category: "hotel", ID: id})
		if err != nil || out.Name == "" || out.City == "" {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("ferry", func(t *testing.T) {
		need(t, "basic/v3/Ship/GeneralSchedule/Domestic/City/Kaohsiung")
		out, err := c.FerrySchedule(ctx, FerryScheduleInput{Area: "高雄", Route: "旗津", After: "00:00"})
		if err != nil || out.Count == 0 || out.Sailings[0].From == "" || out.Sailings[0].Departure == "" {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("taiwan trip bus", func(t *testing.T) {
		need(t, "basic/v2/Tourism/Bus/Route/TaiwanTrip", "basic/v2/Tourism/Bus/EstimatedTimeOfArrival/TaiwanTrip/太魯閣線")
		out, err := c.TaiwanTripBus(ctx, TaiwanTripBusInput{Route: "太魯閣"})
		if err != nil || out.RouteUID == "" || out.From == "" || (out.Count == 0 && len(out.Notes) == 0) {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	})
	t.Run("bike", func(t *testing.T) {
		need(t, "basic/v2/Bike/Station/City/Taipei", "advanced/v2/Bike/Station/NearBy")
		out, err := c.BikeAvailability(ctx, BikeAvailabilityInput{City: "臺北市", Query: "捷運公館站"})
		if err != nil || out.Count == 0 || out.Stations[0].AvailableRent == nil {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
		lat, lon := 25.0147, 121.5342
		near, err := c.BikeAvailability(ctx, BikeAvailabilityInput{Lat: &lat, Lon: &lon, RadiusM: 300})
		if err != nil || near.Count == 0 || near.Stations[0].AvailableRent == nil {
			t.Fatalf("near = %+v, err = %v", near, err)
		}
	})
}
