package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	railv2 "github.com/minchao/go-tdx/basic/rail/v2"
	railv3 "github.com/minchao/go-tdx/basic/rail/v3"
)

const (
	systemTRA   = "tra"
	systemTHSR  = "thsr"
	systemMetro = "metro"
)

type railStation struct {
	ID       string
	Zh, En   string
	Lat, Lon float64
}

// railTarget is a resolved system: tra, thsr, or one metro system.
type railTarget struct {
	System string
	Metro  MetroSystem
}

func (t railTarget) key() string {
	if t.System == systemMetro {
		return "metro/" + t.Metro.Code
	}
	return t.System
}

func (t railTarget) label() string {
	switch t.System {
	case systemTRA:
		return "臺鐵"
	case systemTHSR:
		return "高鐵"
	default:
		return t.Metro.Name
	}
}

func resolveRailTarget(system, railSystem, endpoint string, allowed ...string) (railTarget, error) {
	sys := strings.ToLower(strings.TrimSpace(system))
	if !slices.Contains(allowed, sys) {
		return railTarget{}, fmt.Errorf("system 必須是 %s", strings.Join(allowed, "、"))
	}
	if sys != systemMetro {
		return railTarget{System: sys}, nil
	}
	m, err := ResolveMetroSystem(railSystem, endpoint)
	if err != nil {
		return railTarget{}, err
	}
	return railTarget{System: sys, Metro: m}, nil
}

func railStationsKey(t railTarget) string { return cacheKey("rail.stations", t.key()) }

func (c *Client) railStations(ctx context.Context, t railTarget) ([]railStation, error) {
	return cachedFetch(ctx, c, railStationsKey(t), ttlReference, func(ctx context.Context) ([]railStation, error) {
		var out []railStation
		switch t.System {
		case systemTRA:
			resp, err := c.railV3.StationApiControllerGet3201WithResponse(ctx, &railv3.StationApiControllerGet3201Params{Format: railv3.StationApiControllerGet3201ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, s := range resp.JSON200.Stations {
				out = append(out, railStation{ID: s.StationID, Zh: deref(s.StationName.ZhTw), En: deref(s.StationName.En), Lat: deref(s.StationPosition.PositionLat), Lon: deref(s.StationPosition.PositionLon)})
			}
		case systemTHSR:
			resp, err := c.railV2.THSRApiStation2120WithResponse(ctx, &railv2.THSRApiStation2120Params{Format: railv2.THSRApiStation2120ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, s := range *resp.JSON200 {
				st := railStation{ID: s.StationID, Zh: s.StationName.ZhTw, En: deref(s.StationName.En)}
				if s.StationPosition != nil {
					st.Lat, st.Lon = deref(s.StationPosition.PositionLat), deref(s.StationPosition.PositionLon)
				}
				out = append(out, st)
			}
		default:
			resp, err := c.railV2.MetroApiStation2092WithResponse(ctx, railv2.MetroApiStation2092ParamsRailSystem(t.Metro.Code), &railv2.MetroApiStation2092Params{Format: railv2.MetroApiStation2092ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, s := range *resp.JSON200 {
				st := railStation{ID: s.StationID, Zh: s.StationName.ZhTw, En: deref(s.StationName.En)}
				if s.StationPosition != nil {
					st.Lat, st.Lon = deref(s.StationPosition.PositionLat), deref(s.StationPosition.PositionLon)
				}
				out = append(out, st)
			}
		}
		return out, nil
	})
}

// normStation folds a station name: 「臺鐵臺北車站」 and 「台北」 match.
func normStation(s string) string {
	k := normName(s)
	for _, p := range []string{"臺鐵", "高鐵", "捷運"} {
		k = strings.TrimPrefix(k, p)
	}
	k = strings.TrimSuffix(k, "車站")
	if strings.HasSuffix(k, "站") && len([]rune(k)) > 1 {
		k = strings.TrimSuffix(k, "站")
	}
	return k
}

// findStations matches a station ID or name. Several IDs can share one
// name (metro transfer stations).
func findStations(stations []railStation, query string) ([]railStation, []string) {
	q := strings.TrimSpace(query)
	for _, s := range stations {
		if strings.EqualFold(s.ID, q) {
			return []railStation{s}, nil
		}
	}
	k := normStation(q)
	var exact []railStation
	for _, s := range stations {
		if normStation(s.Zh) == k || (s.En != "" && normStation(s.En) == k) {
			exact = append(exact, s)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	var partial []railStation
	names := map[string]bool{}
	for _, s := range stations {
		if k != "" && (strings.Contains(normStation(s.Zh), k) || strings.Contains(normStation(s.En), k)) {
			partial = append(partial, s)
			names[s.Zh] = true
		}
	}
	if len(names) == 1 {
		return partial, nil
	}
	return nil, sortedKeys(names)
}

func (c *Client) resolveStation(ctx context.Context, t railTarget, query, role string) ([]railStation, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("請指定%s車站", role)
	}
	stations, err := c.railStations(ctx, t)
	if err != nil {
		return nil, err
	}
	found, cands := findStations(stations, query)
	if len(found) > 0 {
		return found, nil
	}
	if len(cands) > 0 {
		return nil, fmt.Errorf("%s車站「%s」有多個可能：%s；請指定完整站名", t.label(), query, candidates(cands, 10))
	}
	return nil, fmt.Errorf("找不到%s車站「%s」：請用 tdx_search_rail_stations 查詢正確站名（不同系統的轉乘站名稱可能不同，例如臺鐵新左營與高鐵左營）", t.label(), query)
}

// stationKeysNeeded reports whether the station list must be fetched.
func (c *Client) stationKeysNeeded(t railTarget) int {
	return c.missing(railStationsKey(t))
}

// --- tdx_search_rail_stations ---

// SearchRailStationsInput is the input of tdx_search_rail_stations.
type SearchRailStationsInput struct {
	System     string `json:"system" jsonschema:"tra (臺鐵), thsr (高鐵) or metro (捷運)"`
	RailSystem string `json:"rail_system,omitempty" jsonschema:"Metro system, required when system is metro, e.g. TRTC, 北捷, KRTC, 高捷, TYMC, 機場捷運"`
	Query      string `json:"query,omitempty" jsonschema:"Station name or ID to search; omit to list all stations"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum results (default 30, max 300)"`
}

// RailStation is one station in the output.
type RailStation struct {
	StationID  string  `json:"station_id"`
	Name       string  `json:"name"`
	RailSystem string  `json:"rail_system,omitempty"`
	Lat        float64 `json:"lat,omitempty"`
	Lon        float64 `json:"lon,omitempty"`
}

// SearchRailStationsOutput is the output of tdx_search_rail_stations.
type SearchRailStationsOutput struct {
	RetrievedAt string        `json:"retrieved_at"`
	System      string        `json:"system"`
	Count       int           `json:"count"`
	Stations    []RailStation `json:"stations"`
	Truncated   bool          `json:"truncated,omitempty"`
	Notes       []string      `json:"notes,omitempty"`
}

// SearchRailStations implements tdx_search_rail_stations.
func (c *Client) SearchRailStations(ctx context.Context, in SearchRailStationsInput) (SearchRailStationsOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return SearchRailStationsOutput{}, err
	}
	// Metro needs rail_system: listing every system would take one request
	// per system, more than the call budget allows.
	t, err := resolveRailTarget(in.System, in.RailSystem, "Station", systemTRA, systemTHSR, systemMetro)
	if err != nil {
		return SearchRailStationsOutput{}, err
	}
	stations, err := c.railStations(ctx, t)
	if err != nil {
		return SearchRailStationsOutput{}, err
	}
	limit := clampLimit(in.Limit, 30, 300)
	out := SearchRailStationsOutput{RetrievedAt: c.retrievedAt(), System: t.label()}
	found := stations
	if strings.TrimSpace(in.Query) != "" {
		found, _ = findStations(stations, in.Query)
		if found == nil {
			k := normStation(in.Query)
			for _, s := range stations {
				if strings.Contains(normStation(s.Zh), k) || strings.Contains(normStation(s.En), k) {
					found = append(found, s)
				}
			}
		}
	}
	total := len(found)
	for _, s := range found {
		rs := RailStation{StationID: s.ID, Name: s.Zh, Lat: s.Lat, Lon: s.Lon}
		if t.System == systemMetro {
			rs.RailSystem = t.Metro.Code
		}
		out.Stations = append(out.Stations, rs)
	}
	if len(out.Stations) > limit {
		out.Stations = out.Stations[:limit]
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("共 %d 站，只列出前 %d 站；請用 query 縮小範圍", total, limit))
	}
	out.Count = len(out.Stations)
	if out.Count == 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%s找不到「%s」：不同系統的站名不同（例如臺鐵新左營、高鐵左營），請換系統或換關鍵字", out.System, in.Query))
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Stations) }, func(n int) { out.Stations = out.Stations[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}

// --- tdx_get_rail_timetable ---

// RailTimetableInput is the input of tdx_get_rail_timetable.
type RailTimetableInput struct {
	System      string   `json:"system" jsonschema:"tra (臺鐵) or thsr (高鐵)"`
	Origin      string   `json:"origin" jsonschema:"Origin station name or ID, e.g. 彰化, 臺北, 1000"`
	Destination string   `json:"destination" jsonschema:"Destination station name or ID"`
	Date        string   `json:"date,omitempty" jsonschema:"today, tomorrow or YYYY-MM-DD (default today)"`
	DepartAfter string   `json:"depart_after,omitempty" jsonschema:"Only trains leaving at or after HH:MM"`
	Limit       int      `json:"limit,omitempty" jsonschema:"Maximum trains (default 10, max 50)"`
	TrainTypes  []string `json:"train_types,omitempty" jsonschema:"TRA only: keep these train types, e.g. 自強, 區間, 莒光, 普悠瑪"`
}

// RailTrain is one train between the origin and the destination.
type RailTrain struct {
	TrainNo         string `json:"train_no"`
	TrainType       string `json:"train_type,omitempty"`
	Departure       string `json:"departure"`
	Arrival         string `json:"arrival"`
	DurationMinutes int    `json:"duration_minutes"`
	EndingStation   string `json:"ending_station,omitempty"`
	Note            string `json:"note,omitempty"`
}

// RailTimetableOutput is the output of tdx_get_rail_timetable.
type RailTimetableOutput struct {
	RetrievedAt string      `json:"retrieved_at"`
	System      string      `json:"system"`
	Origin      RailStation `json:"origin"`
	Destination RailStation `json:"destination"`
	Date        string      `json:"date"`
	Count       int         `json:"count"`
	Trains      []RailTrain `json:"trains"`
	Truncated   bool        `json:"truncated,omitempty"`
	Notes       []string    `json:"notes,omitempty"`
}

type railTrip struct {
	TrainNo, TypeZh, TypeEn string
	Depart, Arrive          string
	EndZh, EndEn            string
	Note                    string
}

func railTimetableKey(t railTarget, o, d, date string) string {
	return cacheKey("rail.timetable", t.key(), o, d, date)
}

func (c *Client) railTimetable(ctx context.Context, t railTarget, o, d, date string) ([]railTrip, error) {
	return cachedFetch(ctx, c, railTimetableKey(t, o, d, date), ttlTimetable, func(ctx context.Context) ([]railTrip, error) {
		var out []railTrip
		if t.System == systemTRA {
			resp, err := c.railV3.DailyTrainTimeTableApiControllerGet32114WithResponse(ctx, o, d, date, &railv3.DailyTrainTimeTableApiControllerGet32114Params{Format: railv3.DailyTrainTimeTableApiControllerGet32114ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, tt := range deref(resp.JSON200.TrainTimetables) {
				trip := railTrip{
					TrainNo: tt.TrainInfo.TrainNo,
					TypeZh:  deref(tt.TrainInfo.TrainTypeName.ZhTw), TypeEn: deref(tt.TrainInfo.TrainTypeName.En),
					EndZh: deref(tt.TrainInfo.EndingStationName.ZhTw), EndEn: deref(tt.TrainInfo.EndingStationName.En),
					Note: deref(tt.TrainInfo.Note),
				}
				for _, st := range tt.StopTimes {
					switch st.StationID {
					case o:
						trip.Depart = deref(st.DepartureTime)
					case d:
						trip.Arrive = firstNonEmpty(deref(st.ArrivalTime), deref(st.DepartureTime))
					}
				}
				out = append(out, trip)
			}
			return out, nil
		}
		resp, err := c.railV2.THSRApiODDailyTimetable2126WithResponse(ctx, o, d, date, &railv2.THSRApiODDailyTimetable2126Params{Format: railv2.THSRApiODDailyTimetable2126ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		for _, tt := range *resp.JSON200 {
			trip := railTrip{
				TrainNo: tt.DailyTrainInfo.TrainNo,
				Depart:  tt.OriginStopTime.DepartureTime,
				Arrive:  firstNonEmpty(deref(tt.DestinationStopTime.ArrivalTime), tt.DestinationStopTime.DepartureTime),
			}
			if n := tt.DailyTrainInfo.EndingStationName; n != nil {
				trip.EndZh, trip.EndEn = n.ZhTw, deref(n.En)
			}
			if n := tt.DailyTrainInfo.Note; n != nil {
				trip.Note = n.ZhTw
			}
			out = append(out, trip)
		}
		return out, nil
	})
}

// requireOD plans the requests of an origin-destination query: the station
// list (when not cached) and the OD data itself.
func (c *Client) requireOD(ctx context.Context, t railTarget, odKey func(o, d string) string, origin, dest string) error {
	need := c.stationKeysNeeded(t)
	if need == 0 {
		if v, ok := c.cacheGet(railStationsKey(t)); ok {
			o, _ := findStations(v.([]railStation), origin)
			d, _ := findStations(v.([]railStation), dest)
			if len(o) > 0 && len(d) > 0 {
				return c.require(ctx, "", odKey(o[0].ID, d[0].ID))
			}
		}
	}
	if need+1 > remaining(ctx) {
		return &BudgetError{Need: need + 1, Limit: c.callBudget}
	}
	return nil
}

func toRailStation(s railStation, t railTarget) RailStation {
	rs := RailStation{StationID: s.ID, Name: s.Zh, Lat: s.Lat, Lon: s.Lon}
	if t.System == systemMetro {
		rs.RailSystem = t.Metro.Code
	}
	return rs
}

// RailTimetable implements tdx_get_rail_timetable.
func (c *Client) RailTimetable(ctx context.Context, in RailTimetableInput) (RailTimetableOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return RailTimetableOutput{}, err
	}
	t, err := resolveRailTarget(in.System, "", "", systemTRA, systemTHSR)
	if err != nil {
		return RailTimetableOutput{}, fmt.Errorf("%w（捷運請用 tdx_get_rail_live_board）", err)
	}
	date, err := parseDate(in.Date, c.now())
	if err != nil {
		return RailTimetableOutput{}, err
	}
	after, err := parseClock(in.DepartAfter)
	if err != nil {
		return RailTimetableOutput{}, err
	}
	ds := date.Format("2006-01-02")
	if err := c.requireOD(ctx, t, func(o, d string) string { return railTimetableKey(t, o, d, ds) }, in.Origin, in.Destination); err != nil {
		return RailTimetableOutput{}, err
	}
	os, err := c.resolveStation(ctx, t, in.Origin, "起站")
	if err != nil {
		return RailTimetableOutput{}, err
	}
	dsn, err := c.resolveStation(ctx, t, in.Destination, "訖站")
	if err != nil {
		return RailTimetableOutput{}, err
	}
	o, d := os[0], dsn[0]
	if o.ID == d.ID {
		return RailTimetableOutput{}, errors.New("起站與訖站相同")
	}
	trips, err := c.railTimetable(ctx, t, o.ID, d.ID, ds)
	if err != nil {
		return RailTimetableOutput{}, err
	}

	var types []string
	for _, tt := range in.TrainTypes {
		if k := normName(tt); k != "" {
			types = append(types, k)
		}
	}
	type sorted struct {
		dep int
		t   RailTrain
	}
	var list []sorted
	for _, tr := range trips {
		dep, arr := clockMinutes(tr.Depart), clockMinutes(tr.Arrive)
		if dep < 0 || arr < 0 || (after >= 0 && dep < after) {
			continue
		}
		if len(types) > 0 && t.System == systemTRA && !slices.ContainsFunc(types, func(k string) bool {
			return strings.Contains(normName(tr.TypeZh), k) || strings.Contains(normName(tr.TypeEn), k)
		}) {
			continue
		}
		dur := arr - dep
		if dur < 0 {
			dur += 24 * 60
		}
		list = append(list, sorted{dep, RailTrain{
			TrainNo: tr.TrainNo, TrainType: tr.TypeZh,
			Departure: formatClock(dep), Arrival: formatClock(arr), DurationMinutes: dur,
			EndingStation: tr.EndZh, Note: tr.Note,
		}})
	}
	slices.SortStableFunc(list, func(a, b sorted) int { return a.dep - b.dep })
	limit := clampLimit(in.Limit, 10, 50)
	out := RailTimetableOutput{
		RetrievedAt: c.retrievedAt(), System: t.label(), Date: ds,
		Origin: toRailStation(o, t), Destination: toRailStation(d, t),
	}
	for i, s := range list {
		if i == limit {
			out.Truncated = true
			out.Notes = append(out.Notes, fmt.Sprintf("共 %d 班，只列出前 %d 班；可用 depart_after 查較晚的班次", len(list), limit))
			break
		}
		out.Trains = append(out.Trains, s.t)
	}
	out.Count = len(out.Trains)
	if len(trips) == 0 {
		out.Notes = append(out.Notes, "TDX 沒有這一天的時刻表：日期可能超出提供範圍，或兩站之間沒有直達班次")
	} else if out.Count == 0 {
		out.Notes = append(out.Notes, "沒有符合條件的班次：請放寬 depart_after 或 train_types")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Trains) }, func(n int) { out.Trains = out.Trains[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
