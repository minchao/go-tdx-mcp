package tdxadapter

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	tdx "github.com/minchao/go-tdx"
	shipv3 "github.com/minchao/go-tdx/basic/ship/v3"

	"github.com/minchao/go-tdx-mcp/internal/catalog"
)

const ferrySchedulePath = "/v3/Ship/GeneralSchedule/Domestic/City/{City}"

// FerryAreas lists the areas with ferry timetables in TDX, as City codes.
func FerryAreas() []string { return catalog.Enum(ferrySchedulePath, "City") }

type ferryStop struct {
	Port            string
	Arrival, Depart string
}

type ferryTrip struct {
	Service serviceDay
	Stops   []ferryStop
}

type ferryFrequency struct {
	Start, End       string
	MinHead, MaxHead int
	Service          serviceDay
}

type ferrySchedule struct {
	Route       string
	Direction   int
	Effective   string // YYYY-MM-DD
	Expire      string // YYYY-MM-DD, "" when open-ended
	Trips       []ferryTrip
	Frequencies []ferryFrequency
}

func shipServiceDay(sd *shipv3.PTXServiceDTOShipSpecificationV3ServiceDay) serviceDay {
	if sd == nil {
		return serviceDay{}
	}
	out := serviceDay{Known: true, Weekdays: [7]bool{sd.Sunday == 1, sd.Monday == 1, sd.Tuesday == 1, sd.Wednesday == 1, sd.Thursday == 1, sd.Friday == 1, sd.Saturday == 1}}
	if sd.NationalHolidays != nil {
		v := *sd.NationalHolidays == 1
		out.Holiday = &v
	}
	return out
}

// shipDate normalizes 2026/12/01 and 2026-12-01 to YYYY-MM-DD.
func shipDate(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "/", "-")
	return s[:min(10, len(s))]
}

func ferryScheduleKey(area string) string { return cacheKey("ship.schedule", area) }

func (c *Client) ferrySchedules(ctx context.Context, area string) ([]ferrySchedule, error) {
	return cachedFetch(ctx, c, ferryScheduleKey(area), ttlTimetable, func(ctx context.Context) ([]ferrySchedule, error) {
		resp, err := c.ship.ShipDomesticGeneralSchedule3244WithResponse(ctx, shipv3.ShipDomesticGeneralSchedule3244ParamsCity(area),
			&shipv3.ShipDomesticGeneralSchedule3244Params{Format: shipv3.ShipDomesticGeneralSchedule3244ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		var out []ferrySchedule
		for _, g := range deref(resp.JSON200.GeneralSchedules) {
			s := ferrySchedule{Route: strings.TrimSpace(deref(g.RouteName.ZhTw)), Direction: int(g.Direction),
				Effective: shipDate(g.EffectiveDate), Expire: shipDate(deref(g.ExpireDate))}
			if s.Route == "" {
				s.Route = g.RouteID
			}
			for _, t := range deref(g.TimeTables) {
				stops := slices.Clone(t.StopTimes)
				slices.SortFunc(stops, func(a, b shipv3.PTXServiceDTOShipSpecificationV3StopTime) int {
					return int(a.StopSequence - b.StopSequence)
				})
				trip := ferryTrip{Service: shipServiceDay(t.ServiceDay)}
				for _, st := range stops {
					trip.Stops = append(trip.Stops, ferryStop{Port: strings.TrimSpace(deref(st.PortName.ZhTw)), Arrival: st.ArrivalTime, Depart: st.DepartureTime})
				}
				if len(trip.Stops) >= 2 {
					s.Trips = append(s.Trips, trip)
				}
			}
			for _, f := range deref(g.Frequencies) {
				s.Frequencies = append(s.Frequencies, ferryFrequency{Start: f.StartTime, End: f.EndTime,
					MinHead: int(f.MinHeadwayMins), MaxHead: int(f.MaxHeadwayMins), Service: shipServiceDay(f.ServiceDay)})
			}
			out = append(out, s)
		}
		return out, nil
	})
}

// --- tdx_get_ferry_schedule ---

// FerryScheduleInput is the input of tdx_get_ferry_schedule.
type FerryScheduleInput struct {
	Area  string `json:"area" jsonschema:"Area with ferry timetables: Taipei, NewTaipei, Kaohsiung or PenghuCounty (Chinese names work)"`
	Route string `json:"route,omitempty" jsonschema:"Keyword in the route or a port name, e.g. 旗津, 七美, 淡水"`
	From  string `json:"from,omitempty" jsonschema:"Departure port keyword, e.g. 馬公"`
	To    string `json:"to,omitempty" jsonschema:"Arrival port keyword, e.g. 望安"`
	Date  string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, today or tomorrow (default today)"`
	After string `json:"after,omitempty" jsonschema:"Only sailings departing at or after HH:MM (default now when the date is today)"`
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum sailings (default 20, max 50)"`
}

// FerrySailing is one sailing.
type FerrySailing struct {
	Route     string   `json:"route"`
	From      string   `json:"from"`
	Departure string   `json:"departure"`
	To        string   `json:"to"`
	Arrival   string   `json:"arrival,omitempty"`
	Via       []string `json:"via,omitempty"`
}

// FerryFrequency is a period of a frequent ferry service.
type FerryFrequency struct {
	Route     string `json:"route"`
	Direction int    `json:"direction"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Headway   string `json:"headway"`
}

// FerryScheduleOutput is the output of tdx_get_ferry_schedule.
type FerryScheduleOutput struct {
	RetrievedAt  string           `json:"retrieved_at"`
	Area         string           `json:"area"`
	Date         string           `json:"date"`
	Weekday      string           `json:"weekday"`
	ServiceBasis string           `json:"service_basis"`
	Count        int              `json:"count"`
	Sailings     []FerrySailing   `json:"sailings"`
	Frequencies  []FerryFrequency `json:"frequencies,omitempty"`
	Truncated    bool             `json:"truncated,omitempty"`
	Routes       []string         `json:"routes,omitempty"`
	Notes        []string         `json:"notes,omitempty"`
}

// portIndex is the first stop at or after from whose port contains key.
func portIndex(stops []ferryStop, key string, from int) int {
	for i := from; i < len(stops); i++ {
		if strings.Contains(normName(stops[i].Port), key) {
			return i
		}
	}
	return -1
}

// FerrySchedule implements tdx_get_ferry_schedule.
func (c *Client) FerrySchedule(ctx context.Context, in FerryScheduleInput) (FerryScheduleOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return FerryScheduleOutput{}, err
	}
	areas := FerryAreas()
	city, err := ResolveCity(in.Area)
	if err != nil || !slices.Contains(areas, city.Code) {
		return FerryScheduleOutput{}, fmt.Errorf("TDX 只有這些地區的船班時刻：%s（綠島、蘭嶼、小琉球與金門、馬祖的國內航線沒有時刻資料，小三通未納入）", ferryAreaList(areas))
	}
	date, err := parseDate(in.Date, c.now())
	if err != nil {
		return FerryScheduleOutput{}, err
	}
	after, err := parseClock(in.After)
	if err != nil {
		return FerryScheduleOutput{}, err
	}
	now := c.now().In(tdx.Taipei)
	ds := date.Format(time.DateOnly)
	if after < 0 && ds == now.Format(time.DateOnly) {
		after = now.Hour()*60 + now.Minute()
	}
	if err := c.require(ctx, "", ferryScheduleKey(city.Code)); err != nil {
		return FerryScheduleOutput{}, err
	}
	scheds, err := c.ferrySchedules(ctx, city.Code)
	if err != nil {
		return FerryScheduleOutput{}, err
	}

	out := FerryScheduleOutput{RetrievedAt: c.retrievedAt(), Area: city.Name, Date: ds, Weekday: weekdayNames[date.Weekday()], ServiceBasis: "weekday", Sailings: []FerrySailing{}}
	var cal *calendarDay
	if c.cached(calendarKey(date.Year())) || remaining(ctx) > 0 {
		if days, err := c.calendar(ctx, date.Year()); err == nil {
			d := days[ds]
			cal = &d
		} else {
			out.Notes = append(out.Notes, "無法取得行事曆，未確認是否為國定假日")
		}
	} else {
		out.Notes = append(out.Notes, "未確認是否為國定假日：只依星期判斷班次")
	}
	if cal != nil && cal.Holiday && cal.Event != "" {
		out.ServiceBasis = "national_holiday"
		out.Notes = append(out.Notes, fmt.Sprintf("%s 是 %s，依國定假日班次", ds, cal.Event))
	}

	routeKey, fromKey, toKey := normName(in.Route), normName(in.From), normName(in.To)
	var routes []string
	for _, s := range scheds {
		if !slices.Contains(routes, s.Route) {
			routes = append(routes, s.Route)
		}
		if ds < s.Effective || (s.Expire != "" && ds > s.Expire) {
			continue
		}
		routeHit := routeKey == "" || strings.Contains(normName(s.Route), routeKey)
		for _, t := range s.Trips {
			if ok, _ := t.Service.runsOn(date, cal); !ok {
				continue
			}
			if !routeHit && !slices.ContainsFunc(t.Stops, func(st ferryStop) bool { return strings.Contains(normName(st.Port), routeKey) }) {
				continue
			}
			i, j := 0, len(t.Stops)-1
			if fromKey != "" {
				if i = portIndex(t.Stops, fromKey, 0); i < 0 || i == len(t.Stops)-1 {
					continue
				}
			}
			if toKey != "" {
				if j = portIndex(t.Stops, toKey, i+1); j < 0 {
					continue
				}
			}
			dep := firstNonEmpty(t.Stops[i].Depart, t.Stops[i].Arrival)
			if dep == "" || (after >= 0 && clockMinutes(dep) < after) {
				continue
			}
			sail := FerrySailing{Route: s.Route, From: t.Stops[i].Port, Departure: dep, To: t.Stops[j].Port, Arrival: firstNonEmpty(t.Stops[j].Arrival, t.Stops[j].Depart)}
			for _, st := range t.Stops[i+1 : j] {
				sail.Via = append(sail.Via, st.Port)
			}
			out.Sailings = append(out.Sailings, sail)
		}
		if routeHit && fromKey == "" && toKey == "" {
			for _, f := range s.Frequencies {
				if ok, _ := f.Service.runsOn(date, cal); !ok || (after >= 0 && clockMinutes(f.End) <= after) {
					continue
				}
				h := fmt.Sprintf("%d 分", f.MinHead)
				if f.MaxHead != f.MinHead {
					h = fmt.Sprintf("%d–%d 分", f.MinHead, f.MaxHead)
				}
				out.Frequencies = append(out.Frequencies, FerryFrequency{Route: s.Route, Direction: s.Direction, Start: f.Start, End: f.End, Headway: h})
			}
		}
	}
	slices.SortStableFunc(out.Sailings, func(a, b FerrySailing) int { return clockMinutes(a.Departure) - clockMinutes(b.Departure) })
	limit := clampLimit(in.Limit, 20, 50)
	if len(out.Sailings) > limit {
		out.Notes = append(out.Notes, fmt.Sprintf("共 %d 班，只列出前 %d 班", len(out.Sailings), limit))
		out.Sailings, out.Truncated = out.Sailings[:limit], true
	}
	if len(out.Frequencies) > limit {
		out.Notes = append(out.Notes, fmt.Sprintf("班距共 %d 段，只列出前 %d 段；可用 route 縮小範圍", len(out.Frequencies), limit))
		out.Frequencies, out.Truncated = out.Frequencies[:limit], true
	}
	out.Count = len(out.Sailings)
	if out.Count == 0 && len(out.Frequencies) == 0 {
		out.Routes = routes
		switch {
		case after >= 0:
			out.Notes = append(out.Notes, fmt.Sprintf("%s 之後沒有符合的船班；routes 是這個地區的航線", formatClock(after)))
		default:
			out.Notes = append(out.Notes, "沒有符合的船班；routes 是這個地區的航線")
		}
	}
	if len(out.Frequencies) > 0 {
		out.Notes = append(out.Notes, "frequencies 是固定班距的航線（例如渡輪），沒有逐班時刻")
	}
	out.Notes = append(out.Notes, "這是定期班表；海象不佳時可能停航，出發前請向業者確認")
	return out, nil
}

func ferryAreaList(codes []string) string {
	var names []string
	for _, code := range codes {
		names = append(names, cityByCode(code).Name)
	}
	return strings.Join(names, "、")
}
