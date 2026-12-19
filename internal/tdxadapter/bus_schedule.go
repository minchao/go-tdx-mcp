package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	busv2 "github.com/minchao/go-tdx/basic/bus/v2"
	commonv2 "github.com/minchao/go-tdx/basic/common/v2"
)

// --- cached slim records ---

type serviceDay struct {
	Known    bool
	Weekdays [7]bool // Sunday = 0
	Holiday  *bool   // NationalHolidays; nil when the source does not say
	Special  []specialDay
}

type specialDay struct {
	Dates      []string
	Start, End string
	// Status: 0 正常營運, 1 加班營運, 2 取消/停駛營運.
	Status int
}

type busTrip struct {
	TripID   string
	LowFloor bool
	Service  serviceDay
	Stops    []busStopTime // sorted by sequence
}

type busStopTime struct {
	StopUID, StopID string
	NameZh, NameEn  string
	Seq             int
	Arrival, Depart string
}

type busFrequency struct {
	Start, End       string
	MinHead, MaxHead int
	Service          serviceDay
}

type busSchedule struct {
	RouteUID, RouteID      string
	RouteZh, RouteEn       string
	SubRouteUID            string
	SubRouteZh, SubRouteEn string
	Direction              int
	Trips                  []busTrip
	Frequencies            []busFrequency
}

type calendarDay struct {
	Date    string // YYYY-MM-DD
	Weekday int    // Sunday = 0, from the date (DayOfWeek uses 7 for Sunday)
	Holiday bool   // IsHoliday: weekends included
	Workday bool
	Long    bool // part of a holiday of 3 days or more
	Event   string
}

func convertServiceDay(sd *busv2.PTXServiceDTOBusSpecificationV2EmbeddedServiceDay, sp *[]busv2.PTXServiceDTOBusSpecificationV2SpecialDay) serviceDay {
	var out serviceDay
	if sd != nil {
		out.Known = true
		out.Weekdays = [7]bool{sd.Sunday == 1, sd.Monday == 1, sd.Tuesday == 1, sd.Wednesday == 1, sd.Thursday == 1, sd.Friday == 1, sd.Saturday == 1}
		if sd.NationalHolidays != nil {
			v := *sd.NationalHolidays == 1
			out.Holiday = &v
		}
	}
	if sp != nil {
		for _, d := range *sp {
			s := specialDay{Status: int(deref(d.ServiceStatus))}
			if d.Dates != nil {
				s.Dates = *d.Dates
			}
			if d.DatePeriod != nil {
				s.Start, s.End = deref(d.DatePeriod.StartDate), deref(d.DatePeriod.EndDate)
			}
			out.Special = append(out.Special, s)
		}
	}
	return out
}

// runsOn reports whether the service runs on date, and the basis used.
func (sd serviceDay) runsOn(date time.Time, cal *calendarDay) (bool, string) {
	ds := date.Format("2006-01-02")
	for _, s := range sd.Special {
		hit := slices.ContainsFunc(s.Dates, func(d string) bool { return strings.HasPrefix(d, ds) })
		if !hit && s.Start != "" && s.End != "" {
			hit = s.Start[:min(10, len(s.Start))] <= ds && ds <= s.End[:min(10, len(s.End))]
		}
		if hit {
			return s.Status != 2, "special_day"
		}
	}
	if !sd.Known {
		return true, "unknown"
	}
	if cal != nil && cal.Holiday && cal.Event != "" && sd.Holiday != nil {
		return *sd.Holiday, "national_holiday"
	}
	return sd.Weekdays[date.Weekday()], "weekday"
}

// --- fetchers ---

func busScheduleKey(s busScope, route string) string { return cacheKey("bus.schedule", s.key(), route) }

func (c *Client) busSchedules(ctx context.Context, s busScope, route string) ([]busSchedule, error) {
	rows, err := cachedFetch(ctx, c, busScheduleKey(s, route), ttlTimetable, func(ctx context.Context) ([]busSchedule, error) {
		var rows []busv2.PTXServiceDTOBusSpecificationV2BusSchedule
		if s.InterCity {
			resp, err := c.bus.InterCityBusApiSchedule20691WithResponse(ctx, route, &busv2.InterCityBusApiSchedule20691Params{Format: busv2.InterCityBusApiSchedule20691ParamsFormatJSON, Filter: routeNameFilter(route)})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		} else {
			resp, err := c.bus.CityBusApiSchedule20401WithResponse(ctx, busv2.CityBusApiSchedule20401ParamsCity(s.City.Code), route, &busv2.CityBusApiSchedule20401Params{Format: busv2.CityBusApiSchedule20401ParamsFormatJSON, Filter: routeNameFilter(route)})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		}
		out := make([]busSchedule, 0, len(rows))
		for _, r := range rows {
			bs := busSchedule{
				RouteUID: r.RouteUID, RouteID: r.RouteID,
				RouteZh: r.RouteName.ZhTw, RouteEn: deref(r.RouteName.En),
				SubRouteUID: r.SubRouteUID, SubRouteZh: r.SubRouteName.ZhTw, SubRouteEn: deref(r.SubRouteName.En),
				Direction: int(r.Direction),
			}
			if r.Timetables != nil {
				for _, t := range *r.Timetables {
					trip := busTrip{TripID: deref(t.TripID), LowFloor: deref(t.IsLowFloor), Service: convertServiceDay(t.ServiceDay, t.SpecialDays)}
					for _, st := range t.StopTimes {
						trip.Stops = append(trip.Stops, busStopTime{
							StopUID: st.StopUID, StopID: st.StopID,
							NameZh: st.StopName.ZhTw, NameEn: deref(st.StopName.En),
							Seq: int(st.StopSequence), Arrival: st.ArrivalTime, Depart: st.DepartureTime,
						})
					}
					slices.SortFunc(trip.Stops, func(a, b busStopTime) int { return a.Seq - b.Seq })
					bs.Trips = append(bs.Trips, trip)
				}
			}
			if r.Frequencys != nil {
				for _, f := range *r.Frequencys {
					bs.Frequencies = append(bs.Frequencies, busFrequency{
						Start: f.StartTime, End: f.EndTime,
						MinHead: int(f.MinHeadwayMins), MaxHead: int(f.MaxHeadwayMins),
						Service: convertServiceDay(f.ServiceDay, f.SpecialDays),
					})
				}
			}
			out = append(out, bs)
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	var out []busSchedule
	for _, r := range rows {
		if sameRouteName(r.RouteZh, r.RouteEn, route) {
			out = append(out, r)
		}
	}
	return out, nil
}

func calendarKey(year int) string { return cacheKey("common.calendar", year) }

func (c *Client) calendar(ctx context.Context, year int) (map[string]calendarDay, error) {
	return cachedFetch(ctx, c, calendarKey(year), ttlReference, func(ctx context.Context) (map[string]calendarDay, error) {
		resp, err := c.common.Calendar2167WithResponse(ctx, int32(year), &commonv2.Calendar2167Params{Format: commonv2.Calendar2167ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		out := make(map[string]calendarDay, len(*resp.JSON200))
		for _, d := range *resp.JSON200 {
			date := deref(d.CalendarDate)
			if len(date) < 10 {
				continue
			}
			day, err := time.Parse(time.DateOnly, date[:10])
			if err != nil {
				continue
			}
			out[date[:10]] = calendarDay{
				Date: date[:10], Weekday: int(day.Weekday()), Holiday: deref(d.IsHoliday) == 1,
				Workday: deref(d.IsWorkday) == 1, Long: deref(d.IsLongHoliday) == 1, Event: strings.TrimSpace(deref(d.EventName)),
			}
		}
		return out, nil
	})
}

// --- tdx_get_bus_schedule ---

// BusScheduleInput is the input of tdx_get_bus_schedule.
type BusScheduleInput struct {
	City        string `json:"city,omitempty" jsonschema:"City or county, e.g. 彰化縣, Taipei; omit when intercity is true"`
	InterCity   bool   `json:"intercity,omitempty" jsonschema:"Intercity (公路客運) route instead of a city bus route"`
	RouteName   string `json:"route_name" jsonschema:"Bus route name, e.g. 307, 紅30"`
	Direction   *int   `json:"direction,omitempty" jsonschema:"0 = outbound (去程), 1 = return (返程); omit for all directions"`
	StopName    string `json:"stop_name,omitempty" jsonschema:"Stop to show times for; omit for departures from the first stop"`
	Date        string `json:"date,omitempty" jsonschema:"today, tomorrow or YYYY-MM-DD (default today)"`
	DepartAfter string `json:"depart_after,omitempty" jsonschema:"Only trips leaving at or after HH:MM"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Maximum trips per direction (default 10, max 50)"`
}

// BusTripTime is one trip at the requested stop.
type BusTripTime struct {
	Time     string `json:"time"`
	LowFloor bool   `json:"low_floor,omitempty"`
}

// BusHeadway is a frequency-based service period.
type BusHeadway struct {
	Start      string `json:"start"`
	End        string `json:"end"`
	MinMinutes int    `json:"min_headway_minutes"`
	MaxMinutes int    `json:"max_headway_minutes"`
}

// BusDirectionSchedule is the schedule of one sub-route direction.
type BusDirectionSchedule struct {
	SubRouteName string        `json:"sub_route_name,omitempty"`
	Direction    int           `json:"direction"`
	DirectionTxt string        `json:"direction_label"`
	From         string        `json:"from,omitempty"`
	To           string        `json:"to,omitempty"`
	Stop         string        `json:"stop,omitempty"`
	Trips        []BusTripTime `json:"trips,omitempty"`
	Headways     []BusHeadway  `json:"headways,omitempty"`
}

// BusScheduleOutput is the output of tdx_get_bus_schedule.
type BusScheduleOutput struct {
	RetrievedAt  string                 `json:"retrieved_at"`
	City         string                 `json:"city"`
	RouteName    string                 `json:"route_name"`
	Date         string                 `json:"date"`
	ServiceBasis string                 `json:"service_basis"`
	Truncated    bool                   `json:"truncated,omitempty"`
	Notes        []string               `json:"notes,omitempty"`
	Directions   []BusDirectionSchedule `json:"directions"`
}

// BusSchedule implements tdx_get_bus_schedule.
func (c *Client) BusSchedule(ctx context.Context, in BusScheduleInput) (BusScheduleOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return BusScheduleOutput{}, err
	}
	route := strings.TrimSpace(in.RouteName)
	if !validID(route) {
		return BusScheduleOutput{}, errors.New("請指定 route_name（例如 307、紅30）")
	}
	s, err := resolveBusScope(in.City, in.InterCity)
	if err != nil {
		return BusScheduleOutput{}, err
	}
	date, err := parseDate(in.Date, c.now())
	if err != nil {
		return BusScheduleOutput{}, err
	}
	after, err := parseClock(in.DepartAfter)
	if err != nil {
		return BusScheduleOutput{}, err
	}
	if err := c.require(ctx, "", busScheduleKey(s, route)); err != nil {
		return BusScheduleOutput{}, err
	}
	scheds, err := c.busSchedules(ctx, s, route)
	if err != nil {
		return BusScheduleOutput{}, err
	}
	if len(scheds) == 0 {
		return BusScheduleOutput{}, c.routeNotFound(s, route)
	}
	if in.Direction != nil {
		scheds = slices.DeleteFunc(scheds, func(b busSchedule) bool { return b.Direction != *in.Direction })
		if len(scheds) == 0 {
			return BusScheduleOutput{}, fmt.Errorf("%s 路線沒有方向 %d 的班表", route, *in.Direction)
		}
	}

	var notes []string
	stopKey := normName(in.StopName)
	var cal *calendarDay
	year := date.Year()
	if c.cached(calendarKey(year)) || remaining(ctx) > 0 {
		days, err := c.calendar(ctx, year)
		if err == nil {
			d := days[date.Format("2006-01-02")]
			cal = &d
		} else {
			notes = append(notes, "無法取得行事曆，未確認是否為國定假日")
		}
	} else {
		notes = append(notes, "未確認是否為國定假日：只依星期判斷班次")
	}

	limit := clampLimit(in.Limit, 10, 50)
	out := BusScheduleOutput{RetrievedAt: c.retrievedAt(), City: s.label(), RouteName: route, Date: date.Format("2006-01-02"), ServiceBasis: "weekday"}
	if cal != nil && cal.Holiday && cal.Event != "" {
		out.ServiceBasis = "national_holiday"
		notes = append(notes, fmt.Sprintf("%s 是 %s，依國定假日班次", out.Date, cal.Event))
	}
	// Some timetables only have the first stop's times; those trips list
	// the first-stop departure instead of the requested stop.
	stopFound, firstOnly, sawTrip := stopKey == "", false, false
	for _, b := range scheds {
		d := BusDirectionSchedule{Direction: b.Direction, DirectionTxt: directionLabel(b.Direction)}
		if sub := b.SubRouteZh; sub != b.RouteZh {
			d.SubRouteName = sub
		}
		type tripAt struct {
			min int
			t   BusTripTime
		}
		var trips []tripAt
		for _, t := range b.Trips {
			if len(t.Stops) == 0 {
				continue
			}
			if ok, basis := t.Service.runsOn(date, cal); !ok {
				continue
			} else if basis == "unknown" && !slices.Contains(notes, "部分班次沒有營運日資料，視為每天行駛") {
				notes = append(notes, "部分班次沒有營運日資料，視為每天行駛")
			}
			sawTrip = true
			first := t.Stops[0]
			d.From = first.NameZh
			d.To = t.Stops[len(t.Stops)-1].NameZh
			at := tripAt{t: BusTripTime{LowFloor: t.LowFloor}}
			switch {
			case stopKey == "":
				at.min = clockMinutes(first.Depart)
				d.Stop = d.From
			case stopTimeIndex(t.Stops, stopKey) >= 0:
				st := t.Stops[stopTimeIndex(t.Stops, stopKey)]
				at.min = clockMinutes(firstNonEmpty(st.Depart, st.Arrival))
				d.Stop = st.NameZh
				stopFound = true
			case len(t.Stops) > 1:
				continue // a full timetable without the stop: not on this trip
			default:
				at.min = clockMinutes(first.Depart)
				d.Stop = d.From
				firstOnly = true
			}
			if at.min < 0 || (after >= 0 && at.min < after) {
				continue
			}
			at.t.Time = formatClock(at.min)
			trips = append(trips, at)
		}
		slices.SortStableFunc(trips, func(a, b tripAt) int { return a.min - b.min })
		if len(trips) > limit {
			trips = trips[:limit]
			out.Truncated = true
		}
		for _, t := range trips {
			d.Trips = append(d.Trips, t.t)
		}
		for _, f := range b.Frequencies {
			if ok, _ := f.Service.runsOn(date, cal); ok {
				d.Headways = append(d.Headways, BusHeadway{Start: f.Start, End: f.End, MinMinutes: f.MinHead, MaxMinutes: f.MaxHead})
			}
		}
		if len(d.Trips) == 0 && len(d.Headways) == 0 {
			continue
		}
		out.Directions = append(out.Directions, d)
	}
	// Headway-only routes have no trips to look the stop up in.
	if stopKey != "" && sawTrip && !stopFound && !firstOnly {
		return BusScheduleOutput{}, fmt.Errorf("%s 路線找不到站牌「%s」；請用 tdx_search_bus_routes 確認站名", route, in.StopName)
	}
	if firstOnly {
		notes = append(notes, fmt.Sprintf("班表只有起點發車時刻，沒有「%s」的時刻：列出的是起點發車時刻；要知道車輛何時到站，請用 tdx_get_bus_arrivals 查即時預估", in.StopName))
	}
	if len(out.Directions) == 0 {
		notes = append(notes, "這一天在指定時間之後沒有班次")
	}
	if slices.ContainsFunc(out.Directions, func(d BusDirectionSchedule) bool { return len(d.Headways) > 0 }) {
		notes = append(notes, "headways 是班距（每幾分鐘一班），沒有固定時刻")
	}
	out.Notes = notes
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Directions) }, func(n int) { out.Directions = out.Directions[:n] }, func() { out.Truncated = true })
	return out, nil
}

func stopTimeIndex(stops []busStopTime, key string) int {
	if i := slices.IndexFunc(stops, func(s busStopTime) bool { return normName(s.NameZh) == key || normName(s.NameEn) == key }); i >= 0 {
		return i
	}
	return slices.IndexFunc(stops, func(s busStopTime) bool { return strings.Contains(normName(s.NameZh), key) })
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
