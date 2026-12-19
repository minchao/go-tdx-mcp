package tdxadapter

import (
	"cmp"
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

const ttlFIDS = 2 * time.Minute

// Airport is a Taiwan airport that has flight information (FIDS).
type Airport struct {
	IATA string `json:"iata"`
	Name string `json:"name"`
}

var airports = []struct {
	Airport
	aliases []string
}{
	{Airport{"TPE", "臺灣桃園國際機場"}, []string{"桃園", "桃園機場", "桃機", "桃園國際機場", "taoyuan"}},
	{Airport{"TSA", "臺北松山機場"}, []string{"松山", "松山機場", "臺北", "台北", "songshan"}},
	{Airport{"KHH", "高雄國際機場"}, []string{"高雄", "小港", "小港機場", "高雄機場", "kaohsiung"}},
	{Airport{"RMQ", "臺中國際機場"}, []string{"臺中", "台中", "清泉崗", "台中機場", "taichung"}},
	{Airport{"TNN", "臺南機場"}, []string{"臺南", "台南", "tainan"}},
	{Airport{"CYI", "嘉義機場"}, []string{"嘉義", "水上機場", "chiayi"}},
	{Airport{"HUN", "花蓮機場"}, []string{"花蓮", "hualien"}},
	{Airport{"TTT", "臺東豐年機場"}, []string{"臺東", "台東", "豐年", "taitung"}},
	{Airport{"MZG", "澎湖機場"}, []string{"澎湖", "馬公", "馬公機場", "penghu", "magong"}},
	{Airport{"KNH", "金門機場"}, []string{"金門", "尚義", "尚義機場", "kinmen"}},
	{Airport{"LZN", "馬祖南竿機場"}, []string{"南竿", "馬祖", "nangan"}},
	{Airport{"MFK", "馬祖北竿機場"}, []string{"北竿", "beigan"}},
	{Airport{"GNI", "綠島機場"}, []string{"綠島", "green island"}},
	{Airport{"KYD", "蘭嶼機場"}, []string{"蘭嶼", "orchid island"}},
	{Airport{"WOT", "望安機場"}, []string{"望安"}},
	{Airport{"CMJ", "七美機場"}, []string{"七美"}},
	{Airport{"HCN", "恆春機場"}, []string{"恆春", "恒春"}},
}

var airportIndex = func() map[string]Airport {
	m := map[string]Airport{}
	for _, a := range airports {
		m[normName(a.IATA)] = a.Airport
		m[normName(a.Name)] = a.Airport
		for _, al := range a.aliases {
			m[normName(al)] = a.Airport
		}
	}
	return m
}()

// ResolveAirport maps a Taiwan airport name or IATA code to the airport.
func ResolveAirport(name string) (Airport, error) {
	key := normName(name)
	if key == "" {
		return Airport{}, errors.New("請指定 airport（例如 桃園、松山、TPE）或 flight_no")
	}
	if a, ok := airportIndex[key]; ok {
		return a, nil
	}
	if a, ok := airportIndex[strings.TrimSuffix(strings.TrimSuffix(key, "機場"), "國際")]; ok {
		return a, nil
	}
	var names []string
	for _, a := range airports {
		names = append(names, a.Name+"("+a.IATA+")")
	}
	return Airport{}, fmt.Errorf("找不到臺灣的機場「%s」；TDX 只有國內機場的航班動態：%s", name, strings.Join(names, "、"))
}

// operatingFirst puts the likely operating flight number first. TDX does
// not mark it (CodeShare is always empty), but codeshare numbers are
// usually long, such as NH5824 for BR190: the shortest number wins.
func operatingFirst(main string, codeshares []string) (string, []string) {
	all := append([]string{main}, codeshares...)
	digits := func(no string) int { return len(strings.TrimLeft(no[min(2, len(no)):], "0")) }
	slices.SortStableFunc(all, func(a, b string) int { return digits(a) - digits(b) })
	if len(all) == 1 {
		return all[0], nil
	}
	return all[0], all[1:]
}

// --- fetchers ---

type flightRow struct {
	Date                   string // FlightDate, YYYY-MM-DD
	Airline, Number        string
	From, To               string // IATA
	Scheduled, Estimated   string // RFC 3339 or ""
	Actual                 string
	Remark                 string
	Terminal, Gate, AcType string
	CheckCounter, Baggage  string
	scheduledAt            time.Time
}

func localTime(s *string) (string, time.Time) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return "", time.Time{}
	}
	t, err := tdx.ParseTime(*s)
	if err != nil {
		return "", time.Time{}
	}
	return formatTime(t), t
}

var trailingEnglish = regexp.MustCompile(`^(.*\p{Han}.*?)\s*[A-Za-z][A-Za-z /-]*$`)

// remarkZh keeps the Chinese part of a remark such as "出發DEPARTED".
func remarkZh(s string) string {
	s = strings.TrimSpace(s)
	if m := trailingEnglish.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1])
	}
	return s
}

func fidsKey(iata string, arrival bool) string { return cacheKey("air.fids", iata, arrival) }

func (c *Client) airportFIDS(ctx context.Context, iata string, arrival bool) ([]flightRow, error) {
	return cachedFetch(ctx, c, fidsKey(iata, arrival), ttlFIDS, func(ctx context.Context) ([]flightRow, error) {
		cargo := false
		var out []flightRow
		if arrival {
			resp, err := c.air.AirApiArrival20131WithResponse(ctx, iata, &airv2.AirApiArrival20131Params{IsCargo: &cargo, Format: airv2.AirApiArrival20131ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range *resp.JSON200 {
				f := flightRow{Date: r.FlightDate, Airline: deref(r.AirlineID), Number: r.FlightNumber, From: deref(r.DepartureAirportID), To: deref(r.ArrivalAirportID),
					Remark: remarkZh(deref(r.ArrivalRemark)), Terminal: deref(r.Terminal), Gate: deref(r.Gate), AcType: deref(r.AcType), Baggage: deref(r.BaggageClaim)}
				f.Scheduled, f.scheduledAt = localTime(r.ScheduleArrivalTime)
				f.Estimated, _ = localTime(r.EstimatedArrivalTime)
				f.Actual, _ = localTime(r.ActualArrivalTime)
				out = append(out, f)
			}
			return out, nil
		}
		resp, err := c.air.AirApiDeparture20121WithResponse(ctx, iata, &airv2.AirApiDeparture20121Params{IsCargo: &cargo, Format: airv2.AirApiDeparture20121ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		for _, r := range *resp.JSON200 {
			f := flightRow{Date: r.FlightDate, Airline: deref(r.AirlineID), Number: deref(r.FlightNumber), From: deref(r.DepartureAirportID), To: deref(r.ArrivalAirportID),
				Remark: remarkZh(deref(r.DepartureRemark)), Terminal: deref(r.Terminal), Gate: deref(r.Gate), AcType: deref(r.AcType), CheckCounter: deref(r.CheckCounter)}
			f.Scheduled, f.scheduledAt = localTime(r.ScheduleDepartureTime)
			f.Estimated, _ = localTime(r.EstimatedDepartureTime)
			f.Actual, _ = localTime(r.ActualDepartureTime)
			out = append(out, f)
		}
		return out, nil
	})
}

var flightNoPattern = regexp.MustCompile(`^([A-Z0-9]{2})\s*-?\s*0*([0-9]{1,4}[A-Z]?)$`)

// parseFlightNo splits "CI 0101" into the airline (CI) and number (101).
func parseFlightNo(s string) (string, string, bool) {
	m := flightNoPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(s)))
	if m == nil || !strings.ContainsAny(m[1], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		return "", "", false
	}
	return m[1], m[2], true
}

func flightKey(airline, number string) string { return cacheKey("air.flight", airline, number) }

// flightByNo uses FIDS/Flight with a $filter: the FIDS/Flight/{FlightNo}
// path returns nothing for every number format tried (2026-12).
func (c *Client) flightByNo(ctx context.Context, airline, number string) ([]flightRow, error) {
	return cachedFetch(ctx, c, flightKey(airline, number), ttlFIDS, func(ctx context.Context) ([]flightRow, error) {
		f := fmt.Sprintf("AirlineID eq %s and FlightNumber eq %s", odataString(airline), odataString(number))
		resp, err := c.air.AirApiFlight2014WithResponse(ctx, &airv2.AirApiFlight2014Params{Filter: &f, Format: airv2.AirApiFlight2014ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		var out []flightRow
		for _, r := range *resp.JSON200 {
			fr := flightRow{Date: r.FlightDate, Airline: deref(r.AirlineID), Number: deref(r.FlightNumber), From: deref(r.DepartureAirportID), To: r.ArrivalAirportID,
				Remark:   remarkZh(cmp.Or(deref(r.DepartureRemark), deref(r.ArrivalRemark), deref(r.FlightStatus))),
				Terminal: deref(r.DepartureTerminal), Gate: deref(r.DepartureGate), AcType: deref(r.AcType), CheckCounter: deref(r.CheckCounter), Baggage: deref(r.BaggageClaim)}
			fr.Scheduled, fr.scheduledAt = localTime(r.ScheduleDepartureTime)
			fr.Estimated, _ = localTime(r.EstimatedDepartureTime)
			fr.Actual, _ = localTime(r.ActualDepartureTime)
			out = append(out, fr)
		}
		return out, nil
	})
}

const airportNamesKey = "air.airports"

// airportNames maps IATA codes to Chinese names, for destinations abroad.
func (c *Client) airportNames(ctx context.Context) (map[string]string, error) {
	return cachedFetch(ctx, c, airportNamesKey, ttlReference, func(ctx context.Context) (map[string]string, error) {
		resp, err := c.air.AirApiAirport2010WithResponse(ctx, &airv2.AirApiAirport2010Params{Format: airv2.AirApiAirport2010ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		out := make(map[string]string, len(*resp.JSON200))
		for _, a := range *resp.JSON200 {
			if code, name := deref(a.AirportIATA), a.AirportName; code != "" && name != nil && deref(name.ZhTw) != "" {
				out[code] = deref(name.ZhTw)
			}
		}
		return out, nil
	})
}

// --- tdx_get_flight_status ---

// FlightStatusInput is the input of tdx_get_flight_status.
type FlightStatusInput struct {
	Airport   string `json:"airport,omitempty" jsonschema:"Taiwan airport name or IATA code, e.g. 桃園, 松山, KHH; omit when flight_no is given"`
	Direction string `json:"direction,omitempty" jsonschema:"departure or arrival (default departure)"`
	FlightNo  string `json:"flight_no,omitempty" jsonschema:"Flight number, e.g. CI101, BR 0189, JX12"`
	TimeFrom  string `json:"time_from,omitempty" jsonschema:"Only flights scheduled at or after HH:MM today (default one hour ago)"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum flights (default 15, max 50)"`
}

// FlightPlace is an airport in a flight.
type FlightPlace struct {
	IATA string `json:"iata"`
	Name string `json:"name,omitempty"`
}

// Flight is one flight in the output.
type Flight struct {
	FlightNo     string      `json:"flight_no"`
	Codeshares   []string    `json:"codeshares,omitempty"`
	Date         string      `json:"date"`
	From         FlightPlace `json:"from"`
	To           FlightPlace `json:"to"`
	Scheduled    string      `json:"scheduled"`
	Estimated    string      `json:"estimated,omitempty"`
	Actual       string      `json:"actual,omitempty"`
	Status       string      `json:"status,omitempty"`
	Terminal     string      `json:"terminal,omitempty"`
	Gate         string      `json:"gate,omitempty"`
	CheckCounter string      `json:"check_counter,omitempty"`
	BaggageClaim string      `json:"baggage_claim,omitempty"`
	Aircraft     string      `json:"aircraft,omitempty"`
}

// FlightStatusOutput is the output of tdx_get_flight_status.
type FlightStatusOutput struct {
	RetrievedAt string   `json:"retrieved_at"`
	Airport     *Airport `json:"airport,omitempty"`
	Direction   string   `json:"direction,omitempty"`
	Count       int      `json:"count"`
	Flights     []Flight `json:"flights"`
	Truncated   bool     `json:"truncated,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

// FlightStatus implements tdx_get_flight_status.
func (c *Client) FlightStatus(ctx context.Context, in FlightStatusInput) (FlightStatusOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return FlightStatusOutput{}, err
	}
	now := c.now().In(tdx.Taipei)
	out := FlightStatusOutput{RetrievedAt: c.retrievedAt(), Flights: []Flight{}}
	var rows []flightRow
	byNo := strings.TrimSpace(in.FlightNo) != ""
	if byNo {
		airline, number, ok := parseFlightNo(in.FlightNo)
		if !ok {
			return FlightStatusOutput{}, fmt.Errorf("flight_no「%s」格式不對：請用航空公司代碼加數字，例如 CI101、BR189", in.FlightNo)
		}
		if err := c.require(ctx, "", flightKey(airline, number)); err != nil {
			return FlightStatusOutput{}, err
		}
		if rows, err = c.flightByNo(ctx, airline, number); err != nil {
			return FlightStatusOutput{}, err
		}
	} else {
		ap, err := ResolveAirport(in.Airport)
		if err != nil {
			return FlightStatusOutput{}, err
		}
		dir := strings.ToLower(strings.TrimSpace(in.Direction))
		switch dir {
		case "", "departure":
			dir = "departure"
		case "arrival":
		default:
			return FlightStatusOutput{}, errors.New("direction 必須是 departure 或 arrival")
		}
		from, err := parseClock(in.TimeFrom)
		if err != nil {
			return FlightStatusOutput{}, err
		}
		if from < 0 {
			from = max(now.Hour()*60+now.Minute()-60, 0)
		}
		if err := c.require(ctx, "", fidsKey(ap.IATA, dir == "arrival")); err != nil {
			return FlightStatusOutput{}, err
		}
		all, err := c.airportFIDS(ctx, ap.IATA, dir == "arrival")
		if err != nil {
			return FlightStatusOutput{}, err
		}
		out.Airport, out.Direction = &ap, dir
		y, m, d := now.Date()
		since := time.Date(y, m, d, 0, 0, 0, 0, tdx.Taipei).Add(time.Duration(from) * time.Minute)
		for _, r := range all {
			if !r.scheduledAt.IsZero() && !r.scheduledAt.Before(since) {
				rows = append(rows, r)
			}
		}
		out.Notes = append(out.Notes, fmt.Sprintf("只列出今天 %s 之後表定的航班，依表定時間排序", formatClock(from)))
	}

	// Codeshares: one aircraft listed under several flight numbers shares
	// the route, the scheduled time and the gate.
	slices.SortStableFunc(rows, func(a, b flightRow) int { return a.scheduledAt.Compare(b.scheduledAt) })
	type group struct {
		key string
		f   Flight
	}
	var groups []group
	for _, r := range rows {
		r.Terminal, r.Gate = strings.TrimSpace(r.Terminal), strings.TrimSpace(r.Gate)
		r.CheckCounter, r.Baggage = strings.TrimSpace(r.CheckCounter), strings.TrimSpace(r.Baggage)
		key := strings.Join([]string{r.Date, r.From, r.To, r.Scheduled, r.Terminal, r.Gate}, "|")
		no := r.Airline + r.Number
		if i := slices.IndexFunc(groups, func(g group) bool { return g.key == key }); i >= 0 && !byNo {
			groups[i].f.Codeshares = append(groups[i].f.Codeshares, no)
			continue
		}
		groups = append(groups, group{key: key, f: Flight{
			FlightNo: no, Date: r.Date, From: FlightPlace{IATA: r.From}, To: FlightPlace{IATA: r.To},
			Scheduled: r.Scheduled, Estimated: r.Estimated, Actual: r.Actual, Status: r.Remark,
			Terminal: r.Terminal, Gate: r.Gate, CheckCounter: r.CheckCounter, BaggageClaim: r.Baggage, Aircraft: r.AcType,
		}})
	}
	limit := clampLimit(in.Limit, 15, 50)
	for _, g := range groups {
		g.f.FlightNo, g.f.Codeshares = operatingFirst(g.f.FlightNo, g.f.Codeshares)
		out.Flights = append(out.Flights, g.f)
	}
	if len(out.Flights) > limit {
		out.Flights = out.Flights[:limit]
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("共 %d 班，只列出前 %d 班；可用 time_from 往後查", len(groups), limit))
	}
	out.Count = len(out.Flights)
	if out.Count == 0 {
		if byNo {
			out.Notes = append(out.Notes, "找不到這個航班：TDX 只有國內機場今天前後的航班動態，請確認班號")
		} else {
			out.Notes = append(out.Notes, "這段時間沒有航班")
		}
	}

	// Airport names: Taiwan airports from the table, others from the
	// cached airport list when it is cached or the budget allows.
	names := map[string]string{}
	for _, a := range airports {
		names[a.IATA] = a.Name
	}
	if out.Count > 0 && (c.cached(airportNamesKey) || remaining(ctx) > 0) {
		if all, err := c.airportNames(ctx); err == nil {
			for k, v := range all {
				if _, ok := names[k]; !ok {
					names[k] = v
				}
			}
		}
	}
	missing := false
	for i := range out.Flights {
		f := &out.Flights[i]
		f.From.Name, f.To.Name = names[f.From.IATA], names[f.To.IATA]
		missing = missing || f.From.Name == "" || f.To.Name == ""
	}
	if missing {
		out.Notes = append(out.Notes, "部分機場只有 IATA 代碼")
	}
	if !byNo {
		out.Notes = append(out.Notes, "codeshares 是同一班飛機的共用班號；TDX 沒有標示實際營運的航空公司，flight_no 取數字最短的班號（共用班號通常是 4 位數的大號碼）")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Flights) }, func(n int) { out.Flights = out.Flights[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
