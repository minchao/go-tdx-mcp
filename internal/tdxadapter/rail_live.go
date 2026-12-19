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

// --- tdx_get_rail_live_board ---

// RailLiveBoardInput is the input of tdx_get_rail_live_board.
type RailLiveBoardInput struct {
	System     string `json:"system" jsonschema:"tra (臺鐵) or metro (捷運); THSR has no live board"`
	Station    string `json:"station" jsonschema:"Station name or ID"`
	RailSystem string `json:"rail_system,omitempty" jsonschema:"Metro system when system is metro, e.g. TRTC, 北捷, KRTC"`
}

// RailLiveTrain is one train or metro service on the board.
type RailLiveTrain struct {
	TrainNo          string `json:"train_no,omitempty"`
	TrainType        string `json:"train_type,omitempty"`
	Line             string `json:"line,omitempty"`
	Destination      string `json:"destination,omitempty"`
	Direction        string `json:"direction,omitempty"`
	ScheduledArrival string `json:"scheduled_arrival,omitempty"`
	ScheduledDepart  string `json:"scheduled_departure,omitempty"`
	DelayMinutes     *int   `json:"delay_minutes,omitempty"`
	ETAMinutes       *int   `json:"eta_minutes,omitempty"`
	Status           string `json:"status,omitempty"`
	Platform         string `json:"platform,omitempty"`
}

// RailLiveBoardOutput is the output of tdx_get_rail_live_board.
type RailLiveBoardOutput struct {
	RetrievedAt string          `json:"retrieved_at"`
	UpdatedAt   string          `json:"updated_at,omitempty"`
	System      string          `json:"system"`
	Station     RailStation     `json:"station"`
	Count       int             `json:"count"`
	Trains      []RailLiveTrain `json:"trains"`
	Truncated   bool            `json:"truncated,omitempty"`
	Notes       []string        `json:"notes,omitempty"`
}

type liveBoard struct {
	UpdatedAt string
	Trains    []liveRow
}

type liveRow struct {
	TrainNo, TypeZh, TypeEn string
	LineZh, LineEn          string
	DestZh, DestEn          string
	Direction               *int
	SchedArr, SchedDep      string
	Delay                   *int
	ETA                     *int
	Status                  string
	Platform                string
}

func liveBoardKey(t railTarget, ids []string) string {
	return cacheKey("rail.liveboard", t.key(), ids)
}

func (c *Client) railLiveBoard(ctx context.Context, t railTarget, ids []string) (liveBoard, error) {
	return cachedFetch(ctx, c, liveBoardKey(t, ids), ttlRealtime, func(ctx context.Context) (liveBoard, error) {
		var out liveBoard
		if t.System == systemTRA {
			resp, err := c.railV3.StationLiveBoardApiControllerGet32131WithResponse(ctx, ids[0], &railv3.StationLiveBoardApiControllerGet32131Params{Format: railv3.StationLiveBoardApiControllerGet32131ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return out, err
			}
			out.UpdatedAt = normTime(resp.JSON200.SrcUpdateTime)
			for _, b := range resp.JSON200.StationLiveBoards {
				r := liveRow{
					TrainNo: b.TrainNo, TypeZh: deref(b.TrainTypeName.ZhTw), TypeEn: deref(b.TrainTypeName.En),
					DestZh: deref(b.EndingStationName.ZhTw), DestEn: deref(b.EndingStationName.En),
					SchedArr: deref(b.ScheduleArrivalTime), SchedDep: deref(b.ScheduleDepartureTime),
					Platform: deref(b.Platform),
				}
				if b.Direction != nil {
					d := int(*b.Direction)
					r.Direction = &d
				}
				delay := int(b.DelayTime)
				r.Delay = &delay
				if b.RunningStatus != nil {
					r.Status = runningStatusLabel(int(*b.RunningStatus))
				}
				out.Trains = append(out.Trains, r)
			}
			return out, nil
		}
		var conds []string
		for _, id := range ids {
			conds = append(conds, "StationID eq "+odataString(id))
		}
		filter := strings.Join(conds, " or ")
		resp, err := c.railV2.MetroApiLiveBoard2103WithResponse(ctx, railv2.MetroApiLiveBoard2103ParamsRailSystem(t.Metro.Code), &railv2.MetroApiLiveBoard2103Params{Format: railv2.MetroApiLiveBoard2103ParamsFormatJSON, Filter: &filter})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return out, err
		}
		for _, b := range *resp.JSON200 {
			r := liveRow{
				LineZh: b.LineName.ZhTw, LineEn: deref(b.LineName.En),
				DestZh: b.DestinationStationName.ZhTw, DestEn: deref(b.DestinationStationName.En),
				Status: stopStatusLabel(int(b.ServiceStatus)),
			}
			if r.DestZh == "" {
				r.DestZh = b.TripHeadSign
			}
			if b.EstimateTime != nil {
				v := int(*b.EstimateTime)
				r.ETA = &v
			}
			if u := normTime(b.SrcUpdateTime); u > out.UpdatedAt {
				out.UpdatedAt = u
			}
			out.Trains = append(out.Trains, r)
		}
		return out, nil
	})
}

func runningStatusLabel(s int) string {
	switch s {
	case 0:
		return "準點"
	case 1:
		return "誤點"
	case 2:
		return "取消"
	default:
		return fmt.Sprintf("狀態 %d", s)
	}
}

func traDirectionLabel(d *int) string {
	if d == nil {
		return ""
	}
	switch *d {
	case 0:
		return "順行"
	case 1:
		return "逆行"
	default:
		return fmt.Sprintf("方向 %d", *d)
	}
}

// RailLiveBoard implements tdx_get_rail_live_board.
func (c *Client) RailLiveBoard(ctx context.Context, in RailLiveBoardInput) (RailLiveBoardOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return RailLiveBoardOutput{}, err
	}
	if strings.EqualFold(strings.TrimSpace(in.System), systemTHSR) {
		return RailLiveBoardOutput{}, errors.New("高鐵沒有即時到離站資料；請改用 tdx_get_rail_timetable 查時刻表")
	}
	t, err := resolveRailTarget(in.System, in.RailSystem, "LiveBoard", systemTRA, systemMetro)
	if err != nil {
		return RailLiveBoardOutput{}, err
	}
	need := c.stationKeysNeeded(t) + 1
	if v, ok := c.cacheGet(railStationsKey(t)); ok {
		if found, _ := findStations(v.([]railStation), in.Station); len(found) > 0 {
			need = c.missing(liveBoardKey(t, stationIDs(found)))
		}
	}
	if need > remaining(ctx) {
		return RailLiveBoardOutput{}, &BudgetError{Need: need, Limit: c.callBudget}
	}
	found, err := c.resolveStation(ctx, t, in.Station, "")
	if err != nil {
		return RailLiveBoardOutput{}, err
	}
	ids := stationIDs(found)
	if t.System == systemTRA {
		ids = ids[:1]
	}
	board, err := c.railLiveBoard(ctx, t, ids)
	if err != nil {
		return RailLiveBoardOutput{}, err
	}
	out := RailLiveBoardOutput{RetrievedAt: c.retrievedAt(), UpdatedAt: board.UpdatedAt, System: t.label(), Station: toRailStation(found[0], t)}
	if len(ids) > 1 {
		out.Station.StationID = strings.Join(ids, ",")
	}
	rows := slices.Clone(board.Trains)
	slices.SortStableFunc(rows, func(a, b liveRow) int {
		if a.ETA != nil && b.ETA != nil {
			return *a.ETA - *b.ETA
		}
		return strings.Compare(firstNonEmpty(a.SchedDep, a.SchedArr), firstNonEmpty(b.SchedDep, b.SchedArr))
	})
	for _, r := range rows {
		out.Trains = append(out.Trains, RailLiveTrain{
			TrainNo: r.TrainNo, TrainType: r.TypeZh,
			Line: r.LineZh, Destination: r.DestZh,
			Direction:        traDirectionLabel(r.Direction),
			ScheduledArrival: r.SchedArr, ScheduledDepart: r.SchedDep,
			DelayMinutes: r.Delay, ETAMinutes: r.ETA, Status: r.Status, Platform: r.Platform,
		})
	}
	out.Count = len(out.Trains)
	if out.Count == 0 {
		out.Notes = append(out.Notes, "目前沒有即將到離站的列車：可能是非營運時段")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Trains) }, func(n int) { out.Trains = out.Trains[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}

func stationIDs(s []railStation) []string {
	ids := make([]string, len(s))
	for i, st := range s {
		ids[i] = st.ID
	}
	return ids
}

// --- tdx_get_rail_fare ---

// RailFareInput is the input of tdx_get_rail_fare.
type RailFareInput struct {
	System      string `json:"system" jsonschema:"tra (臺鐵), thsr (高鐵) or metro (捷運)"`
	RailSystem  string `json:"rail_system,omitempty" jsonschema:"Metro system when system is metro, e.g. TRTC, 北捷"`
	Origin      string `json:"origin" jsonschema:"Origin station name or ID"`
	Destination string `json:"destination" jsonschema:"Destination station name or ID"`
}

// RailFare is one fare.
type RailFare struct {
	TrainType  string `json:"train_type,omitempty"`
	TicketType string `json:"ticket_type"`
	FareClass  string `json:"fare_class"`
	CabinClass string `json:"cabin_class,omitempty"`
	Price      int    `json:"price"`
}

// RailFareOutput is the output of tdx_get_rail_fare.
type RailFareOutput struct {
	RetrievedAt string      `json:"retrieved_at"`
	System      string      `json:"system"`
	Origin      RailStation `json:"origin"`
	Destination RailStation `json:"destination"`
	Currency    string      `json:"currency"`
	Count       int         `json:"count"`
	Fares       []RailFare  `json:"fares"`
	Truncated   bool        `json:"truncated,omitempty"`
	Notes       []string    `json:"notes,omitempty"`
}

type fareRow struct {
	TrainType            int
	Ticket, Class, Cabin int
	Price                int
}

func railFareKey(t railTarget, o, d string) string { return cacheKey("rail.fare", t.key(), o, d) }

func (c *Client) railFares(ctx context.Context, t railTarget, o, d string) ([]fareRow, error) {
	return cachedFetch(ctx, c, railFareKey(t, o, d), ttlFare, func(ctx context.Context) ([]fareRow, error) {
		var out []fareRow
		switch t.System {
		case systemTRA:
			resp, err := c.railV3.ODFareApiControllerApiControllerGet32071WithResponse(ctx, o, d, &railv3.ODFareApiControllerApiControllerGet32071Params{Format: railv3.ODFareApiControllerApiControllerGet32071ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, od := range resp.JSON200.ODFares {
				for _, f := range od.Fares {
					out = append(out, fareRow{TrainType: int(od.TrainType), Ticket: int(f.TicketType), Class: int(f.FareClass), Cabin: int(f.CabinClass), Price: int(f.Price)})
				}
			}
		case systemTHSR:
			resp, err := c.railV2.THSRApiODFare21211WithResponse(ctx, o, d, &railv2.THSRApiODFare21211Params{Format: railv2.THSRApiODFare21211ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, od := range *resp.JSON200 {
				for _, f := range od.Fares {
					out = append(out, fareRow{Ticket: int(f.TicketType), Class: int(f.FareClass), Cabin: int(f.CabinClass), Price: int(f.Price)})
				}
			}
		default:
			filter := "OriginStationID eq " + odataString(o) + " and DestinationStationID eq " + odataString(d)
			resp, err := c.railV2.MetroApiODFare2102WithResponse(ctx, railv2.MetroApiODFare2102ParamsRailSystem(t.Metro.Code), &railv2.MetroApiODFare2102Params{Format: railv2.MetroApiODFare2102ParamsFormatJSON, Filter: &filter})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, od := range *resp.JSON200 {
				for _, f := range od.Fares {
					out = append(out, fareRow{TrainType: int(deref(od.TrainType)), Ticket: int(f.TicketType), Class: int(f.FareClass), Price: int(f.Price)})
				}
			}
		}
		return out, nil
	})
}

var ticketTypes = map[int]string{1: "一般票（單程）", 2: "來回票", 3: "電子票證", 4: "回數票", 5: "定期票（30 天）", 6: "定期票（60 天）", 7: "早鳥票", 8: "團體票"}

var fareClasses = map[int]string{1: "成人", 2: "學生", 3: "孩童", 4: "敬老", 5: "愛心", 6: "愛心孩童", 7: "愛心優待／愛心陪伴"}

// fareClasses8 holds classes 8 and 9, which differ between systems.
var fareClasses8 = map[string]map[int]string{
	systemTRA:   {8: "團體", 9: "軍警"},
	systemTHSR:  {8: "軍警", 9: "法定優待（孩童、敬老、愛心）"},
	systemMetro: {8: "團體"},
}

var cabinClasses = map[int]string{1: "標準車廂", 2: "商務車廂", 3: "自由座"}

var traTrainTypes = map[int]string{1: "太魯閣", 2: "普悠瑪", 3: "自強", 4: "莒光", 5: "復興", 6: "區間", 7: "普快", 10: "區間快"}

var metroTrainTypes = map[int]string{1: "普通車", 2: "直達車"}

func label(m map[int]string, v int) string {
	if s, ok := m[v]; ok {
		return s
	}
	return fmt.Sprintf("代碼 %d", v)
}

// RailFare implements tdx_get_rail_fare.
func (c *Client) RailFare(ctx context.Context, in RailFareInput) (RailFareOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return RailFareOutput{}, err
	}
	t, err := resolveRailTarget(in.System, in.RailSystem, "ODFare", systemTRA, systemTHSR, systemMetro)
	if err != nil {
		return RailFareOutput{}, err
	}
	if err := c.requireOD(ctx, t, func(o, d string) string { return railFareKey(t, o, d) }, in.Origin, in.Destination); err != nil {
		return RailFareOutput{}, err
	}
	os, err := c.resolveStation(ctx, t, in.Origin, "起站")
	if err != nil {
		return RailFareOutput{}, err
	}
	ds, err := c.resolveStation(ctx, t, in.Destination, "訖站")
	if err != nil {
		return RailFareOutput{}, err
	}
	o, d := os[0], ds[0]
	rows, err := c.railFares(ctx, t, o.ID, d.ID)
	if err != nil {
		return RailFareOutput{}, err
	}
	out := RailFareOutput{RetrievedAt: c.retrievedAt(), System: t.label(), Origin: toRailStation(o, t), Destination: toRailStation(d, t), Currency: "TWD"}
	skipped := false
	for _, r := range rows {
		// Commuter passes and multi-ride tickets rarely answer "how much is
		// it"; leave them out to keep the output short.
		if r.Ticket >= 4 && r.Ticket <= 6 {
			skipped = true
			continue
		}
		f := RailFare{TicketType: label(ticketTypes, r.Ticket), Price: r.Price}
		if s, ok := fareClasses8[t.System][r.Class]; ok {
			f.FareClass = s
		} else {
			f.FareClass = label(fareClasses, r.Class)
		}
		switch t.System {
		case systemTRA:
			f.TrainType = label(traTrainTypes, r.TrainType)
		case systemTHSR:
			f.CabinClass = label(cabinClasses, r.Cabin)
		case systemMetro:
			if r.TrainType > 0 {
				f.TrainType = label(metroTrainTypes, r.TrainType)
			}
		}
		out.Fares = append(out.Fares, f)
	}
	out.Count = len(out.Fares)
	if skipped {
		out.Notes = append(out.Notes, "未列出回數票與定期票")
	}
	if len(rows) == 0 {
		out.Notes = append(out.Notes, "TDX 沒有這兩站之間的票價資料")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Fares) }, func(n int) { out.Fares = out.Fares[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
