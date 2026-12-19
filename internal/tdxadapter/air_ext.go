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
	airv2 "github.com/minchao/go-tdx/basic/air/v2"
)

var iataCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

// flightEnd resolves an airport of tdx_get_flight_schedule: a Taiwan
// airport by name or code, or any airport by its IATA code.
func flightEnd(s, role string) (FlightPlace, bool, error) {
	if strings.TrimSpace(s) == "" {
		return FlightPlace{}, false, fmt.Errorf("請指定%s機場", role)
	}
	if a, err := ResolveAirport(s); err == nil {
		return FlightPlace(a), true, nil
	}
	if v := strings.TrimSpace(s); iataCode.MatchString(v) {
		return FlightPlace{IATA: strings.ToUpper(v)}, false, nil
	}
	return FlightPlace{}, false, fmt.Errorf("找不到%s機場「%s」：臺灣的機場可用名稱（例如 松山、金門），國外機場請用 IATA 代碼（例如 NRT、HKG）", role, s)
}

type scheduledFlight struct {
	FlightNo, Depart, Arrive, Terminal string
	Codeshares                         []string
	Start, End                         string  // validity, YYYY-MM-DD
	Days                               [7]bool // Sunday first
}

func flightScheduleKey(domestic bool, o, d string) string {
	return cacheKey("air.schedule", domestic, o, d)
}

// flightSchedule fetches the scheduled flights of one airport pair with a
// server-side $filter: the international schedule has thousands of rows.
func (c *Client) flightSchedule(ctx context.Context, domestic bool, o, d string) ([]scheduledFlight, error) {
	return cachedFetch(ctx, c, flightScheduleKey(domestic, o, d), ttlTimetable, func(ctx context.Context) ([]scheduledFlight, error) {
		filter := fmt.Sprintf("DepartureAirportID eq %s and ArrivalAirportID eq %s", odataString(o), odataString(d))
		var rows []airv2.PTXServiceDTOAirSpecificationV2GeneralFlightSchedule
		if domestic {
			resp, err := c.air.AirApiDomestic2017WithResponse(ctx, &airv2.AirApiDomestic2017Params{Filter: &filter, Format: airv2.AirApiDomestic2017ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		} else {
			resp, err := c.air.AirApiInternational2018WithResponse(ctx, &airv2.AirApiInternational2018Params{Filter: &filter, Format: airv2.AirApiInternational2018ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		}
		out := make([]scheduledFlight, 0, len(rows))
		for _, r := range rows {
			f := scheduledFlight{FlightNo: deref(r.FlightNumber), Depart: deref(r.DepartureTime), Arrive: deref(r.ArrivalTime),
				Terminal: strings.TrimSpace(deref(r.Terminal)), Start: r.ScheduleStartDate, End: r.ScheduleEndDate,
				Days: [7]bool{r.Sunday, r.Monday, r.Tuesday, r.Wednesday, r.Thursday, r.Friday, r.Saturday}}
			if !strings.HasPrefix(f.FlightNo, r.AirlineID) {
				f.FlightNo = r.AirlineID + f.FlightNo
			}
			out = append(out, f)
		}
		return out, nil
	})
}

func metarKey(iata string) string { return cacheKey("air.metar", iata) }

// Metar is the latest weather observation at a Taiwan airport.
type Metar struct {
	Airport     string `json:"airport"`
	ObservedAt  string `json:"observed_at"`
	Weather     string `json:"weather,omitempty"`
	Temperature string `json:"temperature,omitempty"`
	Wind        string `json:"wind,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
	Ceiling     string `json:"ceiling,omitempty"`
	Raw         string `json:"raw,omitempty"`
}

func (c *Client) metar(ctx context.Context, iata string) (*Metar, error) {
	return cachedFetch(ctx, c, metarKey(iata), ttlRealtime*10, func(ctx context.Context) (*Metar, error) {
		resp, err := c.air.AirApiMETAR20161WithResponse(ctx, iata, &airv2.AirApiMETAR20161Params{Format: airv2.AirApiMETAR20161ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		if len(*resp.JSON200) == 0 {
			return nil, nil
		}
		r := (*resp.JSON200)[0]
		m := &Metar{Airport: iata, ObservedAt: normTime(r.ObservationTime), Temperature: deref(r.Temperature),
			Visibility: deref(r.Visibility), Ceiling: deref(r.Ceiling), Raw: deref(r.MetarText)}
		if r.WeatherDescription != nil {
			m.Weather = deref(r.WeatherDescription.ZhTw)
		}
		if dir, spd := deref(r.WindDirection), deref(r.WindSpeed); dir != "" || spd != "" {
			m.Wind = strings.TrimSpace(dir + " " + spd)
		}
		return m, nil
	})
}

// --- tdx_get_flight_schedule ---

// FlightScheduleInput is the input of tdx_get_flight_schedule.
type FlightScheduleInput struct {
	Origin       string `json:"origin" jsonschema:"Departure airport: a Taiwan airport name (松山, 金門) or any IATA code (NRT)"`
	Destination  string `json:"destination" jsonschema:"Arrival airport, as origin"`
	Date         string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, today or tomorrow (default today)"`
	IncludeMetar bool   `json:"include_metar,omitempty" jsonschema:"Also give the latest weather (METAR) at the Taiwan airport of the pair"`
	Limit        int    `json:"limit,omitempty" jsonschema:"Maximum flights (default 30, max 50)"`
}

// ScheduledFlight is one flight of the schedule.
type ScheduledFlight struct {
	FlightNo   string   `json:"flight_no"`
	Codeshares []string `json:"codeshares,omitempty"`
	Departure  string   `json:"departure"`
	Arrival    string   `json:"arrival"`
	Terminal   string   `json:"terminal,omitempty"`
}

// FlightScheduleOutput is the output of tdx_get_flight_schedule.
type FlightScheduleOutput struct {
	RetrievedAt string            `json:"retrieved_at"`
	Date        string            `json:"date"`
	Weekday     string            `json:"weekday"`
	Origin      FlightPlace       `json:"origin"`
	Destination FlightPlace       `json:"destination"`
	Count       int               `json:"count"`
	Flights     []ScheduledFlight `json:"flights"`
	Truncated   bool              `json:"truncated,omitempty"`
	Metar       *Metar            `json:"metar,omitempty"`
	Notes       []string          `json:"notes,omitempty"`
}

// FlightSchedule implements tdx_get_flight_schedule.
func (c *Client) FlightSchedule(ctx context.Context, in FlightScheduleInput) (FlightScheduleOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return FlightScheduleOutput{}, err
	}
	o, oTW, err := flightEnd(in.Origin, "出發")
	if err != nil {
		return FlightScheduleOutput{}, err
	}
	d, dTW, err := flightEnd(in.Destination, "抵達")
	if err != nil {
		return FlightScheduleOutput{}, err
	}
	if !oTW && !dTW {
		return FlightScheduleOutput{}, errors.New("TDX 只有臺灣出發或抵達的航班：origin 或 destination 至少一個要是臺灣的機場")
	}
	if o.IATA == d.IATA {
		return FlightScheduleOutput{}, errors.New("出發與抵達機場相同")
	}
	date, err := parseDate(in.Date, c.now())
	if err != nil {
		return FlightScheduleOutput{}, err
	}
	domestic := oTW && dTW
	keys := []string{flightScheduleKey(domestic, o.IATA, d.IATA)}
	metarAt := ""
	if in.IncludeMetar {
		metarAt = o.IATA
		if !oTW {
			metarAt = d.IATA
		}
		keys = append(keys, metarKey(metarAt))
	}
	if err := c.require(ctx, "include_metar 會多用 1 支", keys...); err != nil {
		return FlightScheduleOutput{}, err
	}
	rows, err := c.flightSchedule(ctx, domestic, o.IATA, d.IATA)
	if err != nil {
		return FlightScheduleOutput{}, err
	}

	ds := date.In(tdx.Taipei).Format(time.DateOnly)
	wd := date.In(tdx.Taipei).Weekday()
	out := FlightScheduleOutput{RetrievedAt: c.retrievedAt(), Date: ds, Weekday: "星期" + weekdayZh[wd], Origin: o, Destination: d, Flights: []ScheduledFlight{}}
	// The schedule repeats a flight once per validity period and weekday
	// set; keep the rows valid on the date, one per flight number, and
	// merge codeshares (same times and terminal).
	seen := map[string]bool{}
	type group struct {
		key string
		f   ScheduledFlight
	}
	var groups []group
	valid := slices.DeleteFunc(slices.Clone(rows), func(f scheduledFlight) bool {
		return !f.Days[wd] || (f.Start != "" && ds < f.Start) || (f.End != "" && ds > f.End)
	})
	slices.SortStableFunc(valid, func(a, b scheduledFlight) int { return strings.Compare(a.Depart, b.Depart) })
	for _, f := range valid {
		if seen[f.FlightNo] {
			continue
		}
		seen[f.FlightNo] = true
		key := f.Depart + "|" + f.Arrive + "|" + f.Terminal
		if i := slices.IndexFunc(groups, func(g group) bool { return g.key == key }); i >= 0 {
			groups[i].f.Codeshares = append(groups[i].f.Codeshares, f.FlightNo)
			continue
		}
		groups = append(groups, group{key, ScheduledFlight{FlightNo: f.FlightNo, Departure: f.Depart, Arrival: f.Arrive, Terminal: f.Terminal}})
	}
	limit := clampLimit(in.Limit, 30, 50)
	for _, g := range groups {
		if len(out.Flights) == limit {
			out.Truncated = true
			out.Notes = append(out.Notes, fmt.Sprintf("共 %d 班，只列出前 %d 班", len(groups), limit))
			break
		}
		g.f.FlightNo, g.f.Codeshares = operatingFirst(g.f.FlightNo, g.f.Codeshares)
		out.Flights = append(out.Flights, g.f)
	}
	out.Count = len(out.Flights)
	switch {
	case len(rows) == 0:
		out.Notes = append(out.Notes, "TDX 沒有這兩個機場之間的定期航班")
	case out.Count == 0:
		out.Notes = append(out.Notes, "這一天沒有定期航班；定期班表只涵蓋近期，可換個日期查詢")
	default:
		out.Notes = append(out.Notes, "這是定期班表（時間為當地時間）；當天的延誤與取消請用 tdx_get_flight_status 查詢")
	}
	if len(groups) > 0 && slices.ContainsFunc(groups, func(g group) bool { return len(g.f.Codeshares) > 0 }) {
		out.Notes = append(out.Notes, "codeshares 是同一班飛機的共用班號；TDX 沒有標示實際營運的航空公司，flight_no 取數字最短的班號（共用班號通常是 4 位數的大號碼）")
	}
	if metarAt != "" {
		if m, err := c.metar(ctx, metarAt); err != nil {
			out.Notes = append(out.Notes, "機場天氣查詢失敗："+err.Error())
		} else {
			out.Metar = m
		}
	}
	// Name the foreign airport when the airport list is cached or the
	// budget allows.
	if !domestic && (c.cached(airportNamesKey) || remaining(ctx) > 0) {
		if names, err := c.airportNames(ctx); err == nil {
			for _, p := range []*FlightPlace{&out.Origin, &out.Destination} {
				if p.Name == "" {
					p.Name = names[p.IATA]
				}
			}
		}
	}
	return out, nil
}
