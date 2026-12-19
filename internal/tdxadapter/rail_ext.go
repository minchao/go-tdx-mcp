package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	tdx "github.com/minchao/go-tdx"
	railv2 "github.com/minchao/go-tdx/basic/rail/v2"
	railv3 "github.com/minchao/go-tdx/basic/rail/v3"
)

// --- tdx_get_train_position ---

var traTrainNo = regexp.MustCompile(`^0*([0-9]{1,4})$`)

// TrainPositionInput is the input of tdx_get_train_position.
type TrainPositionInput struct {
	TrainNo string `json:"train_no" jsonschema:"TRA train number, e.g. 152 (from tdx_get_rail_timetable)"`
}

// TrainPositionOutput is the output of tdx_get_train_position.
type TrainPositionOutput struct {
	RetrievedAt  string   `json:"retrieved_at"`
	TrainNo      string   `json:"train_no"`
	Running      bool     `json:"running"`
	TrainType    string   `json:"train_type,omitempty"`
	StationID    string   `json:"station_id,omitempty"`
	Station      string   `json:"station,omitempty"`
	Status       string   `json:"status,omitempty"`
	DelayMinutes int      `json:"delay_minutes"`
	UpdatedAt    string   `json:"updated_at,omitempty"`
	Notes        []string `json:"notes,omitempty"`
}

// trainStationStatus is TrainStationStatus: 0 進站中, 1 在站上, 2 已離站.
var trainStationStatus = map[int32]string{0: "進站中", 1: "停靠中", 2: "已離站"}

func trainPositionKey(no string) string { return cacheKey("rail.tra.position", no) }

// TrainPosition implements tdx_get_train_position.
func (c *Client) TrainPosition(ctx context.Context, in TrainPositionInput) (TrainPositionOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return TrainPositionOutput{}, err
	}
	m := traTrainNo.FindStringSubmatch(strings.TrimSpace(in.TrainNo))
	if m == nil {
		return TrainPositionOutput{}, fmt.Errorf("train_no「%s」格式不對：臺鐵車次是 1 到 4 位數字，例如 152", in.TrainNo)
	}
	no := m[1]
	type pos struct {
		Found                         bool
		Type, StationID, Station, Upd string
		Status                        string
		Delay                         int
	}
	p, err := cachedFetch(ctx, c, trainPositionKey(no), ttlRealtime, func(ctx context.Context) (pos, error) {
		resp, err := c.railV3.TrainLiveBoardApiControllerGet32141WithResponse(ctx, no, &railv3.TrainLiveBoardApiControllerGet32141Params{Format: railv3.TrainLiveBoardApiControllerGet32141ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return pos{}, err
		}
		for _, b := range resp.JSON200.TrainLiveBoards {
			if deref(b.TrainNo) != no {
				continue
			}
			p := pos{Found: true, Type: deref(b.TrainTypeName.ZhTw), StationID: deref(b.StationID), Station: deref(b.StationName.ZhTw),
				Delay: int(b.DelayTime), Upd: normTime(b.UpdateTime)}
			if b.TrainStationStatus != nil {
				p.Status = trainStationStatus[*b.TrainStationStatus]
			}
			return p, nil
		}
		return pos{}, nil
	})
	if err != nil {
		return TrainPositionOutput{}, err
	}
	out := TrainPositionOutput{RetrievedAt: c.retrievedAt(), TrainNo: no, Running: p.Found}
	if !p.Found {
		out.Notes = append(out.Notes, "目前沒有這班車的位置：可能尚未發車、已經到站，或今天沒有行駛；可用 tdx_get_rail_timetable 確認班次")
		return out, nil
	}
	out.TrainType, out.StationID, out.Station, out.Status, out.DelayMinutes, out.UpdatedAt = p.Type, p.StationID, p.Station, p.Status, p.Delay, p.Upd
	out.Notes = append(out.Notes, "位置以車站為單位：status 是列車相對於 station 的狀態；delay_minutes 是目前的延誤分鐘數")
	return out, nil
}

// --- tdx_get_rail_seat_availability ---

// RailSeatsInput is the input of tdx_get_rail_seat_availability.
type RailSeatsInput struct {
	System      string `json:"system" jsonschema:"tra (臺鐵) or thsr (高鐵)"`
	Origin      string `json:"origin" jsonschema:"Origin station name or station_id"`
	Destination string `json:"destination" jsonschema:"Destination station name or station_id"`
	Date        string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, today or tomorrow (default today)"`
	DepartFrom  string `json:"depart_from,omitempty" jsonschema:"Earliest departure HH:MM (default now when today)"`
	DepartTo    string `json:"depart_to,omitempty" jsonschema:"Latest departure HH:MM (default four hours after depart_from)"`
	TrainNo     string `json:"train_no,omitempty" jsonschema:"Only this train"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Maximum trains (default 10, max 30)"`
}

// RailSeat is the seat status of one train.
type RailSeat struct {
	TrainNo   string `json:"train_no"`
	Departure string `json:"departure,omitempty"`
	Arrival   string `json:"arrival,omitempty"`
	Standard  string `json:"standard"`
	Business  string `json:"business,omitempty"`
	Fare      int    `json:"fare,omitempty"` // TRA adult fare
}

// RailSeatsOutput is the output of tdx_get_rail_seat_availability.
type RailSeatsOutput struct {
	RetrievedAt string      `json:"retrieved_at"`
	System      string      `json:"system"`
	Date        string      `json:"date"`
	Origin      RailStation `json:"origin"`
	Destination RailStation `json:"destination"`
	Count       int         `json:"count"`
	Trains      []RailSeat  `json:"trains"`
	Truncated   bool        `json:"truncated,omitempty"`
	Notes       []string    `json:"notes,omitempty"`
}

// seatStatus maps the O/L/X codes of both systems.
var seatStatus = map[string]string{"O": "尚有座位", "L": "座位有限", "X": "已售完"}

func seatText(code string) string {
	if s, ok := seatStatus[strings.TrimSpace(code)]; ok {
		return s
	}
	return code
}

type seatRow struct {
	TrainNo, Depart, Arrive, Standard, Business string
	Fare                                        int
}

func railSeatsKey(t railTarget, o, d, date, from, to string) string {
	return cacheKey("rail.seats", t.key(), o, d, date, from, to)
}

// railSeats fetches the seats. TRA takes a departure window (HHMM); THSR
// returns the whole day without times.
func (c *Client) railSeats(ctx context.Context, t railTarget, o, d, date, from, to string) ([]seatRow, error) {
	return cachedFetch(ctx, c, railSeatsKey(t, o, d, date, from, to), ttlRealtime*4, func(ctx context.Context) ([]seatRow, error) {
		var out []seatRow
		if t.System == systemTRA {
			resp, err := c.railV3.TRAApiAvailableSeatStatusDepartureTime3223WithResponse(ctx, date, o, d,
				strings.ReplaceAll(from, ":", ""), strings.ReplaceAll(to, ":", ""), &railv3.TRAApiAvailableSeatStatusDepartureTime3223Params{Format: railv3.TRAApiAvailableSeatStatusDepartureTime3223ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, s := range resp.JSON200.AvailableSeatStatuses {
				out = append(out, seatRow{TrainNo: s.TrainNo, Depart: s.DepartureTime, Arrive: s.ArrivalTime,
					Standard: s.StandardSeatStatus, Business: deref(s.BusinessSeatStatus), Fare: int(deref(s.ODFare.Adult))})
			}
			return out, nil
		}
		resp, err := c.railV2.THSRApiAvailableSeatStatusOD21361WithResponse(ctx, o, d, date, &railv2.THSRApiAvailableSeatStatusOD21361Params{Format: railv2.THSRApiAvailableSeatStatusOD21361ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		for _, s := range resp.JSON200.AvailableSeats {
			out = append(out, seatRow{TrainNo: s.TrainNo, Standard: s.StandardSeatStatus, Business: s.BusinessSeatStatus})
		}
		return out, nil
	})
}

// RailSeats implements tdx_get_rail_seat_availability.
func (c *Client) RailSeats(ctx context.Context, in RailSeatsInput) (RailSeatsOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return RailSeatsOutput{}, err
	}
	t, err := resolveRailTarget(in.System, "", "", systemTRA, systemTHSR)
	if err != nil {
		return RailSeatsOutput{}, fmt.Errorf("%w（捷運沒有對號座）", err)
	}
	now := c.now().In(tdx.Taipei)
	date, err := parseDate(in.Date, now)
	if err != nil {
		return RailSeatsOutput{}, err
	}
	ds := date.Format(time.DateOnly)
	today := now.Format(time.DateOnly)
	from, err := parseClock(in.DepartFrom)
	if err != nil {
		return RailSeatsOutput{}, err
	}
	if from < 0 {
		from = 0
		if ds == today {
			from = now.Hour()*60 + now.Minute()
		}
	}
	to, err := parseClock(in.DepartTo)
	if err != nil {
		return RailSeatsOutput{}, err
	}
	if to < 0 {
		to = from + 4*60
	}
	from, to = min(from, 23*60+59), min(to, 23*60+59)
	if to < from {
		return RailSeatsOutput{}, errors.New("depart_to 不能早於 depart_from")
	}
	trainNo := strings.TrimLeft(strings.TrimSpace(in.TrainNo), "0")
	if trainNo != "" && in.DepartFrom == "" && in.DepartTo == "" {
		from, to = 0, 23*60+59 // a train number alone searches the whole day
	}
	fs, ts := formatClock(from), formatClock(to)
	// The window is part of the TRA request only; THSR is one request a day.
	keyFrom, keyTo := fs, ts
	if t.System == systemTHSR {
		keyFrom, keyTo = "", ""
	}
	if err := c.requireOD(ctx, t, func(o, d string) string { return railSeatsKey(t, o, d, ds, keyFrom, keyTo) }, in.Origin, in.Destination); err != nil {
		return RailSeatsOutput{}, err
	}
	os, err := c.resolveStation(ctx, t, in.Origin, "起站")
	if err != nil {
		return RailSeatsOutput{}, err
	}
	dsn, err := c.resolveStation(ctx, t, in.Destination, "訖站")
	if err != nil {
		return RailSeatsOutput{}, err
	}
	o, d := os[0], dsn[0]
	if o.ID == d.ID {
		return RailSeatsOutput{}, errors.New("起站與訖站相同")
	}
	rows, err := c.railSeats(ctx, t, o.ID, d.ID, ds, keyFrom, keyTo)
	if err != nil {
		return RailSeatsOutput{}, err
	}
	out := RailSeatsOutput{RetrievedAt: c.retrievedAt(), System: t.label(), Date: ds, Origin: toRailStation(o, t), Destination: toRailStation(d, t), Trains: []RailSeat{}}

	// THSR seats carry no times: add them from the timetable when it is
	// cached or the budget allows, then filter by the window.
	if t.System == systemTHSR {
		ttKey := railTimetableKey(t, o.ID, d.ID, ds)
		if c.cached(ttKey) || remaining(ctx) > 0 {
			if trips, err := c.railTimetable(ctx, t, o.ID, d.ID, ds); err == nil {
				times := map[string]railTrip{}
				for _, tr := range trips {
					times[strings.TrimLeft(tr.TrainNo, "0")] = tr
				}
				for i := range rows {
					if tr, ok := times[strings.TrimLeft(rows[i].TrainNo, "0")]; ok {
						rows[i].Depart, rows[i].Arrive = tr.Depart, tr.Arrive
					}
				}
			}
		}
	}
	// With times, keep the trains in the window; a train without a time
	// (missing from the timetable) cannot be placed and is left out.
	timed := slices.ContainsFunc(rows, func(r seatRow) bool { return clockMinutes(r.Depart) >= 0 })
	var list []seatRow
	for _, r := range rows {
		if trainNo != "" {
			if strings.TrimLeft(r.TrainNo, "0") == trainNo {
				list = append(list, r)
			}
			continue
		}
		if dep := clockMinutes(r.Depart); timed && (dep < from || dep > to) {
			continue
		}
		list = append(list, r)
	}
	slices.SortStableFunc(list, func(a, b seatRow) int { return strings.Compare(a.Depart, b.Depart) })
	limit := clampLimit(in.Limit, 10, 30)
	for _, r := range list {
		if len(out.Trains) == limit {
			out.Truncated = true
			out.Notes = append(out.Notes, fmt.Sprintf("共 %d 班，只列出前 %d 班；可縮小 depart_from 到 depart_to 的範圍", len(list), limit))
			break
		}
		out.Trains = append(out.Trains, RailSeat{TrainNo: r.TrainNo, Departure: clockText(r.Depart), Arrival: clockText(r.Arrive),
			Standard: seatText(r.Standard), Business: seatText(r.Business), Fare: r.Fare})
	}
	out.Count = len(out.Trains)
	if trainNo == "" && timed {
		out.Notes = append(out.Notes, fmt.Sprintf("只列出 %s 到 %s 之間出發的班次", fs, ts))
	}
	if t.System == systemTHSR && !timed && len(rows) > 0 {
		out.Notes = append(out.Notes, "高鐵的座位資料沒有時刻，而這次的請求額度不夠再查時刻表；列出全天班次，時刻請用 tdx_get_rail_timetable 查（查過之後再查座位就會有時刻）")
	}
	if len(rows) == 0 {
		out.Notes = append(out.Notes, "TDX 沒有這一天的座位資料：通常只提供今天與近期的班次")
	}
	out.Notes = append(out.Notes, "座位狀態是 TDX 的即時快照，訂票時以售票系統為準")
	return out, nil
}

// clockText trims a time to HH:MM.
func clockText(s string) string {
	if m := clockMinutes(s); m >= 0 {
		return formatClock(m)
	}
	return ""
}

// --- tdx_get_metro_service_info ---

// Metro service info kinds and the endpoint each needs.
var metroInfoEndpoint = map[string]string{
	"first_last":  "FirstLastTimetable",
	"frequency":   "Frequency",
	"travel_time": "S2STravelTime",
}

// MetroInfoKinds lists the info values of tdx_get_metro_service_info.
var MetroInfoKinds = []string{"first_last", "frequency", "travel_time"}

// MetroInfoInput is the input of tdx_get_metro_service_info.
type MetroInfoInput struct {
	RailSystem string `json:"rail_system" jsonschema:"Metro system, e.g. TRTC, 北捷, KRTC, 高捷"`
	Info       string `json:"info" jsonschema:"first_last (首末班車, needs station), frequency (班距) or travel_time (行車時間, needs station and to_station)"`
	Station    string `json:"station,omitempty" jsonschema:"Station name or station_id; for travel_time the origin"`
	ToStation  string `json:"to_station,omitempty" jsonschema:"Destination station for travel_time"`
	Line       string `json:"line,omitempty" jsonschema:"LineID to filter frequency, e.g. BL, R, G"`
}

// MetroFirstLast is the first and last train of one direction.
type MetroFirstLast struct {
	StationID string `json:"station_id"`
	Line      string `json:"line"`
	Toward    string `json:"toward"`
	First     string `json:"first"`
	Last      string `json:"last"`
	Days      string `json:"days"`
}

// MetroHeadway is the headway of one period.
type MetroHeadway struct {
	Period  string `json:"period"`
	Minutes string `json:"minutes"`
	Peak    bool   `json:"peak,omitempty"`
}

// MetroFrequency is the headways of one route on some days.
type MetroFrequency struct {
	Line      string         `json:"line"`
	Route     string         `json:"route"`
	Days      string         `json:"days"`
	Operation string         `json:"operation,omitempty"`
	Headways  []MetroHeadway `json:"headways"`
}

// MetroTravel is the in-train time between two stations of one line.
type MetroTravel struct {
	Line    string `json:"line"`
	Route   string `json:"route"`
	Minutes int    `json:"minutes"`
	Stops   int    `json:"stops"`
}

// MetroInfoOutput is the output of tdx_get_metro_service_info.
type MetroInfoOutput struct {
	RetrievedAt string           `json:"retrieved_at"`
	RailSystem  MetroSystem      `json:"rail_system"`
	Info        string           `json:"info"`
	Station     *RailStation     `json:"station,omitempty"`
	ToStation   *RailStation     `json:"to_station,omitempty"`
	FirstLast   []MetroFirstLast `json:"first_last,omitempty"`
	Frequency   []MetroFrequency `json:"frequency,omitempty"`
	TravelTime  *MetroTravel     `json:"travel_time,omitempty"`
	Notes       []string         `json:"notes,omitempty"`
}

func serviceDays(d railv2.PTXServiceDTORailSpecificationV2MetroSubClassServiceDay) string {
	days := []bool{d.Sunday, d.Monday, d.Tuesday, d.Wednesday, d.Thursday, d.Friday, d.Saturday}
	if tag := strings.TrimSpace(deref(d.ServiceTag)); tag != "" {
		return tag
	}
	var on []string
	for i, ok := range days {
		if ok {
			on = append(on, weekdayZh[i])
		}
	}
	s := "週" + strings.Join(on, "、")
	if len(on) == 7 {
		s = "每天"
	}
	if d.NationalHolidays && len(on) < 7 {
		s += "與國定假日"
	}
	return s
}

var (
	weekdayZh     = []string{"日", "一", "二", "三", "四", "五", "六"}
	lineOfStation = regexp.MustCompile(`^[A-Z]+`)
)

func metroInfoKey(info, code string) string { return cacheKey("rail.metro."+info, code) }

type metroInfoData struct {
	firstLast []railv2.PTXServiceDTORailSpecificationV2MetroFirstLastTimetable
	frequency []railv2.PTXServiceDTORailSpecificationV2MetroFrequency
	travel    []railv2.PTXServiceDTORailSpecificationV2MetroS2STravelTime
}

// metroInfo fetches one endpoint for a whole system (reference data).
func (c *Client) metroInfo(ctx context.Context, info, code string) (metroInfoData, error) {
	return cachedFetch(ctx, c, metroInfoKey(info, code), ttlReference, func(ctx context.Context) (metroInfoData, error) {
		var out metroInfoData
		switch info {
		case "first_last":
			resp, err := c.railV2.MetroApiFirstLastTimetable2099WithResponse(ctx, railv2.MetroApiFirstLastTimetable2099ParamsRailSystem(code), &railv2.MetroApiFirstLastTimetable2099Params{Format: railv2.MetroApiFirstLastTimetable2099ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return out, err
			}
			out.firstLast = *resp.JSON200
		case "frequency":
			resp, err := c.railV2.MetroApiFrequency2100WithResponse(ctx, railv2.MetroApiFrequency2100ParamsRailSystem(code), &railv2.MetroApiFrequency2100Params{Format: railv2.MetroApiFrequency2100ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return out, err
			}
			out.frequency = *resp.JSON200
		default:
			resp, err := c.railV2.MetroApiS2STravelTime2101WithResponse(ctx, railv2.MetroApiS2STravelTime2101ParamsRailSystem(code), &railv2.MetroApiS2STravelTime2101Params{Format: railv2.MetroApiS2STravelTime2101ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return out, err
			}
			out.travel = *resp.JSON200
		}
		return out, nil
	})
}

// MetroInfo implements tdx_get_metro_service_info.
func (c *Client) MetroInfo(ctx context.Context, in MetroInfoInput) (MetroInfoOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return MetroInfoOutput{}, err
	}
	info := strings.ToLower(strings.TrimSpace(in.Info))
	endpoint, ok := metroInfoEndpoint[info]
	if !ok {
		return MetroInfoOutput{}, fmt.Errorf("info 必須是 %s", strings.Join(MetroInfoKinds, "、"))
	}
	t, err := resolveRailTarget(systemMetro, in.RailSystem, endpoint, systemMetro)
	if err != nil {
		return MetroInfoOutput{}, err
	}
	needStation := info != "frequency" || strings.TrimSpace(in.Station) != ""
	if info == "first_last" && strings.TrimSpace(in.Station) == "" {
		return MetroInfoOutput{}, errors.New("first_last 需要 station")
	}
	if info == "travel_time" && (strings.TrimSpace(in.Station) == "" || strings.TrimSpace(in.ToStation) == "") {
		return MetroInfoOutput{}, errors.New("travel_time 需要 station 與 to_station")
	}
	keys := []string{metroInfoKey(info, t.Metro.Code)}
	if needStation {
		keys = append(keys, railStationsKey(t))
	}
	if err := c.require(ctx, "", keys...); err != nil {
		return MetroInfoOutput{}, err
	}
	out := MetroInfoOutput{RetrievedAt: c.retrievedAt(), RailSystem: t.Metro, Info: info}
	var from, to []railStation
	if needStation {
		if from, err = c.resolveStation(ctx, t, in.Station, ""); err != nil {
			return MetroInfoOutput{}, err
		}
		rs := toRailStation(from[0], t)
		out.Station = &rs
	}
	if info == "travel_time" {
		if to, err = c.resolveStation(ctx, t, in.ToStation, "目的"); err != nil {
			return MetroInfoOutput{}, err
		}
		rs := toRailStation(to[0], t)
		out.ToStation = &rs
	}
	data, err := c.metroInfo(ctx, info, t.Metro.Code)
	if err != nil {
		return MetroInfoOutput{}, err
	}
	ids := func(ss []railStation) []string {
		var out []string
		for _, s := range ss {
			out = append(out, s.ID)
		}
		return out
	}

	switch info {
	case "first_last":
		for _, r := range data.firstLast {
			if !slices.Contains(ids(from), r.StationID) {
				continue
			}
			toward := strings.TrimPrefix(deref(r.TripHeadSign), "往")
			if toward == "" {
				toward = r.DestinationStationName.ZhTw
			}
			out.FirstLast = append(out.FirstLast, MetroFirstLast{StationID: r.StationID, Line: r.LineID, Toward: toward,
				First: r.FirstTrainTime, Last: r.LastTrainTime, Days: serviceDays(r.ServiceDay)})
		}
		if len(out.FirstLast) == 0 {
			out.Notes = append(out.Notes, "TDX 沒有這個車站的首末班車資料")
		}
	case "frequency":
		lines := map[string]bool{}
		if l := strings.ToUpper(strings.TrimSpace(in.Line)); l != "" {
			lines[l] = true
		}
		for _, id := range ids(from) {
			lines[lineOfStation.FindString(id)] = true // BL12 → BL, A1 → A
		}
		for _, r := range data.frequency {
			if len(lines) > 0 && !lines[strings.ToUpper(r.LineID)] {
				continue
			}
			f := MetroFrequency{Line: r.LineID, Route: r.RouteID, Days: serviceDays(r.ServiceDay)}
			if op := r.OperationTime; op.StartTime != "" {
				f.Operation = op.StartTime + "–" + op.EndTime
			}
			hs := slices.Clone(r.Headways)
			slices.SortFunc(hs, func(a, b railv2.PTXServiceDTORailSpecificationV2MetroSubClassHeadway) int {
				return strings.Compare(a.StartTime, b.StartTime)
			})
			for _, h := range hs {
				mins := fmt.Sprint(h.MinHeadwayMins)
				if h.MaxHeadwayMins != h.MinHeadwayMins {
					mins = fmt.Sprintf("%d–%d", h.MinHeadwayMins, h.MaxHeadwayMins)
				}
				f.Headways = append(f.Headways, MetroHeadway{Period: h.StartTime + "–" + h.EndTime, Minutes: mins, Peak: h.PeakFlag == "1"})
			}
			out.Frequency = append(out.Frequency, f)
		}
		if len(out.Frequency) == 0 {
			out.Notes = append(out.Notes, "找不到符合的班距資料；line 請用 LineID，例如 BL、R")
		} else {
			out.Notes = append(out.Notes, "minutes 是班距（每幾分鐘一班）；peak 為尖峰時段")
		}
	default:
		best := -1
		for _, r := range data.travel {
			tt := r.TravelTimes
			for i := range tt {
				if !slices.Contains(ids(from), tt[i].FromStationID) {
					continue
				}
				secs := 0
				for j := i; j < len(tt); j++ {
					secs += int(tt[j].RunTime)
					if j > i {
						secs += int(deref(tt[j].StopTime))
					}
					if k := slices.IndexFunc(to, func(s railStation) bool { return s.ID == tt[j].ToStationID }); k >= 0 {
						if m := (secs + 59) / 60; best < 0 || m < best {
							best = m
							out.TravelTime = &MetroTravel{Line: r.LineID, Route: r.RouteID, Minutes: m, Stops: j - i + 1}
							// A transfer station has one ID per line: show the
							// ones this line uses.
							fs, ts := toRailStation(from[slices.IndexFunc(from, func(s railStation) bool { return s.ID == tt[i].FromStationID })], t), toRailStation(to[k], t)
							out.Station, out.ToStation = &fs, &ts
						}
						break
					}
				}
			}
		}
		if out.TravelTime == nil {
			out.Notes = append(out.Notes, "兩站不在同一條路線上，或 TDX 沒有這段資料：需要轉乘時請分段查詢")
		} else {
			out.Notes = append(out.Notes, "minutes 是車上時間（行駛加中途停站），不含候車與轉乘；stops 是經過的站間數")
		}
	}
	return out, nil
}
