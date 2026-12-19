package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	busv2 "github.com/minchao/go-tdx/basic/bus/v2"
)

// --- cached slim records ---

type busRoute struct {
	UID, ID        string
	NameZh, NameEn string
	DepZh, DepEn   string
	DestZh, DestEn string
	OperatorsZh    []string
	OperatorsEn    []string
	InterCity      bool
}

type busStop struct {
	UID, ID        string
	NameZh, NameEn string
	Seq            int
	Lat, Lon       float64
}

type busRouteStops struct {
	RouteUID, RouteID      string
	RouteZh, RouteEn       string
	SubRouteUID            string
	SubRouteZh, SubRouteEn string
	// Direction is -1 when the source does not say.
	Direction   int
	OperatorsZh []string
	OperatorsEn []string
	Stops       []busStop
}

type busETA struct {
	StopUID     string
	SubRouteUID string
	Direction   int
	Seconds     *int
	Status      int
	Plate       string
	NextBusTime string
	UpdateTime  string
}

// --- scope ---

type busScope struct {
	City      City
	InterCity bool
}

func (s busScope) key() string {
	if s.InterCity {
		return "InterCity"
	}
	return s.City.Code
}

func (s busScope) label() string {
	if s.InterCity {
		return "公路客運"
	}
	return s.City.Name
}

func resolveBusScope(city string, interCity bool) (busScope, error) {
	if interCity {
		return busScope{InterCity: true}, nil
	}
	c, err := ResolveCity(city)
	if err != nil {
		return busScope{}, fmt.Errorf("%w；公路客運請改用 intercity: true", err)
	}
	return busScope{City: c}, nil
}

// --- fetchers ---

func busRoutesKey(s busScope) string { return cacheKey("bus.routes", s.key()) }

func (c *Client) busRoutes(ctx context.Context, s busScope) ([]busRoute, error) {
	return cachedFetch(ctx, c, busRoutesKey(s), ttlReference, func(ctx context.Context) ([]busRoute, error) {
		var rows *[]busv2.PTXServiceDTOBusSpecificationV2BusRoute
		if s.InterCity {
			resp, err := c.bus.InterCityBusApiRoute2065WithResponse(ctx, &busv2.InterCityBusApiRoute2065Params{Format: busv2.InterCityBusApiRoute2065ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = resp.JSON200
		} else {
			resp, err := c.bus.CityBusApiRoute2035WithResponse(ctx, busv2.CityBusApiRoute2035ParamsCity(s.City.Code), &busv2.CityBusApiRoute2035Params{Format: busv2.CityBusApiRoute2035ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = resp.JSON200
		}
		out := make([]busRoute, 0, len(*rows))
		for _, r := range *rows {
			br := busRoute{
				UID: r.RouteUID, ID: r.RouteID,
				NameZh: r.RouteName.ZhTw, NameEn: deref(r.RouteName.En),
				DepZh: deref(r.DepartureStopNameZh), DepEn: deref(r.DepartureStopNameEn),
				DestZh: deref(r.DestinationStopNameZh), DestEn: deref(r.DestinationStopNameEn),
				InterCity: s.InterCity,
			}
			for _, op := range r.Operators {
				br.OperatorsZh = append(br.OperatorsZh, op.OperatorName.ZhTw)
				br.OperatorsEn = append(br.OperatorsEn, deref(op.OperatorName.En))
			}
			out = append(out, br)
		}
		return out, nil
	})
}

func convertStopOfRoute(rows []busv2.PTXServiceDTOBusSpecificationV2BusStopOfRoute) []busRouteStops {
	out := make([]busRouteStops, 0, len(rows))
	for _, r := range rows {
		rs := busRouteStops{
			RouteUID: r.RouteUID, RouteID: r.RouteID,
			RouteZh: r.RouteName.ZhTw, RouteEn: deref(r.RouteName.En),
			SubRouteUID: r.SubRouteUID,
			SubRouteZh:  r.SubRouteName.ZhTw, SubRouteEn: deref(r.SubRouteName.En),
			Direction: -1,
		}
		if r.Direction != nil {
			rs.Direction = int(*r.Direction)
		}
		if r.Operators != nil {
			for _, op := range *r.Operators {
				rs.OperatorsZh = append(rs.OperatorsZh, op.OperatorName.ZhTw)
				rs.OperatorsEn = append(rs.OperatorsEn, deref(op.OperatorName.En))
			}
		}
		for _, st := range r.Stops {
			rs.Stops = append(rs.Stops, busStop{
				UID: st.StopUID, ID: st.StopID,
				NameZh: st.StopName.ZhTw, NameEn: deref(st.StopName.En),
				Seq: int(st.StopSequence),
				Lat: deref(st.StopPosition.PositionLat), Lon: deref(st.StopPosition.PositionLon),
			})
		}
		slices.SortFunc(rs.Stops, func(a, b busStop) int { return a.Seq - b.Seq })
		out = append(out, rs)
	}
	return out
}

func busAllStopsKey(s busScope) string { return cacheKey("bus.stopofroute.all", s.key()) }

// busAllStops returns the stop sequences of every route in the scope.
func (c *Client) busAllStops(ctx context.Context, s busScope) ([]busRouteStops, error) {
	return cachedFetch(ctx, c, busAllStopsKey(s), ttlReference, func(ctx context.Context) ([]busRouteStops, error) {
		if s.InterCity {
			resp, err := c.bus.InterCityBusApiStopOfRoute2068WithResponse(ctx, &busv2.InterCityBusApiStopOfRoute2068Params{Format: busv2.InterCityBusApiStopOfRoute2068ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			return convertStopOfRoute(*resp.JSON200), nil
		}
		resp, err := c.bus.CityBusApiStopOfRoute2039WithResponse(ctx, busv2.CityBusApiStopOfRoute2039ParamsCity(s.City.Code), &busv2.CityBusApiStopOfRoute2039Params{Format: busv2.CityBusApiStopOfRoute2039ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		return convertStopOfRoute(*resp.JSON200), nil
	})
}

func routeNameFilter(name string) *string {
	f := "RouteName/Zh_tw eq " + odataString(name)
	return &f
}

// busRouteStopsKey returns the cache key that serves the stops of one
// route: the scope-wide list when it is cached, else the per-route list.
func (c *Client) busRouteStopsKey(s busScope, route string) string {
	if all := busAllStopsKey(s); c.cached(all) {
		return all
	}
	return cacheKey("bus.stopofroute", s.key(), route)
}

// busRouteStopsFor returns the stop sequences of the routes named route.
func (c *Client) busRouteStopsFor(ctx context.Context, s busScope, route string) ([]busRouteStops, error) {
	key := c.busRouteStopsKey(s, route)
	var rows []busRouteStops
	var err error
	if key == busAllStopsKey(s) {
		rows, err = c.busAllStops(ctx, s)
	} else {
		rows, err = cachedFetch(ctx, c, key, ttlReference, func(ctx context.Context) ([]busRouteStops, error) {
			if s.InterCity {
				resp, err := c.bus.InterCityBusApiStopOfRoute20681WithResponse(ctx, route, &busv2.InterCityBusApiStopOfRoute20681Params{Format: busv2.InterCityBusApiStopOfRoute20681ParamsFormatJSON, Filter: routeNameFilter(route)})
				if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
					return nil, err
				}
				return convertStopOfRoute(*resp.JSON200), nil
			}
			resp, err := c.bus.CityBusApiStopOfRoute20391WithResponse(ctx, busv2.CityBusApiStopOfRoute20391ParamsCity(s.City.Code), route, &busv2.CityBusApiStopOfRoute20391Params{Format: busv2.CityBusApiStopOfRoute20391ParamsFormatJSON, Filter: routeNameFilter(route)})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			return convertStopOfRoute(*resp.JSON200), nil
		})
	}
	if err != nil {
		return nil, err
	}
	var out []busRouteStops
	for _, r := range rows {
		if sameRouteName(r.RouteZh, r.RouteEn, route) {
			out = append(out, r)
		}
	}
	return out, nil
}

func sameRouteName(zh, en, q string) bool {
	k := normName(q)
	return normName(zh) == k || (en != "" && normName(en) == k)
}

func busETAKey(s busScope, route string) string { return cacheKey("bus.eta", s.key(), route) }

func (c *Client) busETAs(ctx context.Context, s busScope, route string) ([]busETA, error) {
	return cachedFetch(ctx, c, busETAKey(s, route), ttlRealtime, func(ctx context.Context) ([]busETA, error) {
		var rows []busv2.PTXServiceDTOBusSpecificationV2BusN1EstimateTime
		if s.InterCity {
			resp, err := c.bus.InterCityBusApiEstimatedTimeOfArrival20621WithResponse(ctx, route, &busv2.InterCityBusApiEstimatedTimeOfArrival20621Params{Format: busv2.InterCityBusApiEstimatedTimeOfArrival20621ParamsFormatJSON, Filter: routeNameFilter(route)})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		} else {
			resp, err := c.bus.CityBusApiEstimatedTimeOfArrival20321WithResponse(ctx, busv2.CityBusApiEstimatedTimeOfArrival20321ParamsCity(s.City.Code), route, &busv2.CityBusApiEstimatedTimeOfArrival20321Params{Format: busv2.CityBusApiEstimatedTimeOfArrival20321ParamsFormatJSON, Filter: routeNameFilter(route)})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			rows = *resp.JSON200
		}
		out := make([]busETA, 0, len(rows))
		for _, r := range rows {
			e := busETA{
				StopUID:     deref(r.StopUID),
				SubRouteUID: deref(r.SubRouteUID),
				Direction:   int(r.Direction),
				Status:      int(deref(r.StopStatus)),
				Plate:       deref(r.PlateNumb),
				NextBusTime: normTimePtr(r.NextBusTime),
				UpdateTime:  normTime(deref(r.SrcUpdateTime)),
			}
			if e.UpdateTime == "" {
				e.UpdateTime = normTime(r.UpdateTime)
			}
			if r.EstimateTime != nil {
				v := int(*r.EstimateTime)
				e.Seconds = &v
			}
			out = append(out, e)
		}
		return out, nil
	})
}

// --- labels ---

func directionLabel(d int) string {
	switch d {
	case 0:
		return "去程"
	case 1:
		return "返程"
	case 2:
		return "迴圈"
	case 10:
		return "循環線"
	case 255:
		return "未知"
	case -1:
		return "未區分"
	default:
		return fmt.Sprintf("方向 %d", d)
	}
}

func stopStatusLabel(s int) string {
	switch s {
	case 0:
		return "正常"
	case 1:
		return "尚未發車"
	case 2:
		return "交管不停靠"
	case 3:
		return "末班車已過"
	case 4:
		return "今日未營運"
	default:
		return fmt.Sprintf("狀態 %d", s)
	}
}

// --- tdx_search_bus_routes ---

// SearchBusRoutesInput is the input of tdx_search_bus_routes.
type SearchBusRoutesInput struct {
	City      string `json:"city,omitempty" jsonschema:"City or county, e.g. 臺北市, 台北, Taipei; omit when intercity is true"`
	InterCity bool   `json:"intercity,omitempty" jsonschema:"Search intercity (公路客運/國道客運) routes instead of city buses"`
	Query     string `json:"query,omitempty" jsonschema:"Route name or a terminal stop name, e.g. 307, 紅30, 捷運公館站"`
	FromStop  string `json:"from_stop,omitempty" jsonschema:"Find routes that stop at from_stop and later at to_stop (both required); do not combine with query"`
	ToStop    string `json:"to_stop,omitempty" jsonschema:"Destination stop name for the from_stop/to_stop search"`
	Scope     string `json:"scope,omitempty" jsonschema:"For the from_stop/to_stop search: city, intercity or both (default both; needs city unless intercity)"`
	Operator  string `json:"operator,omitempty" jsonschema:"Optional operator name filter for the from_stop/to_stop search, e.g. 彰化客運"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum results (default 20, max 50)"`
}

// BusRouteSummary is one route found by name.
type BusRouteSummary struct {
	RouteName   string   `json:"route_name"`
	RouteUID    string   `json:"route_uid"`
	Departure   string   `json:"departure,omitempty"`
	Destination string   `json:"destination,omitempty"`
	Operators   []string `json:"operators,omitempty"`
	InterCity   bool     `json:"intercity,omitempty"`
}

// BusStopRef is a stop on a matched route.
type BusStopRef struct {
	StopUID  string `json:"stop_uid"`
	Name     string `json:"name"`
	Sequence int    `json:"sequence"`
}

// BusODMatch is one route direction that serves from_stop before to_stop.
type BusODMatch struct {
	RouteName    string     `json:"route_name"`
	SubRouteName string     `json:"sub_route_name,omitempty"`
	Direction    int        `json:"direction"`
	DirectionTxt string     `json:"direction_label"`
	InterCity    bool       `json:"intercity"`
	City         string     `json:"city,omitempty"`
	Operators    []string   `json:"operators,omitempty"`
	From         BusStopRef `json:"from"`
	To           BusStopRef `json:"to"`
	StopsBetween int        `json:"stops_between"`
}

// SearchBusRoutesOutput is the output of tdx_search_bus_routes.
type SearchBusRoutesOutput struct {
	RetrievedAt string            `json:"retrieved_at"`
	Scope       string            `json:"scope"`
	Count       int               `json:"count"`
	Routes      []BusRouteSummary `json:"routes,omitempty"`
	Matches     []BusODMatch      `json:"matches,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
	Notes       []string          `json:"notes,omitempty"`
}

// SearchBusRoutes implements tdx_search_bus_routes.
func (c *Client) SearchBusRoutes(ctx context.Context, in SearchBusRoutesInput) (SearchBusRoutesOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return SearchBusRoutesOutput{}, err
	}
	od := in.FromStop != "" || in.ToStop != ""
	if od && in.Query != "" {
		return SearchBusRoutesOutput{}, errors.New("query 與 from_stop/to_stop 不能同時使用：依名稱查路線用 query，依起訖站牌查路線用 from_stop 與 to_stop")
	}
	if od {
		return c.searchBusRoutesByStops(ctx, in)
	}
	s, err := resolveBusScope(in.City, in.InterCity)
	if err != nil {
		return SearchBusRoutesOutput{}, err
	}
	routes, err := c.busRoutes(ctx, s)
	if err != nil {
		return SearchBusRoutesOutput{}, err
	}
	q := normName(in.Query)
	type scored struct {
		r     busRoute
		score int
	}
	var hits []scored
	for _, r := range routes {
		score := 0
		switch {
		case q == "":
			score = 1
		case normName(r.NameZh) == q || normName(r.NameEn) == q:
			score = 4
		case strings.HasPrefix(normName(r.NameZh), q):
			score = 3
		case strings.Contains(normName(r.NameZh), q) || (r.NameEn != "" && strings.Contains(normName(r.NameEn), q)):
			score = 2
		case strings.Contains(normName(r.DepZh), q) || strings.Contains(normName(r.DestZh), q):
			score = 1
		}
		if score > 0 {
			hits = append(hits, scored{r, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b scored) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.r.NameZh, b.r.NameZh)
	})
	limit := clampLimit(in.Limit, 20, 50)
	out := SearchBusRoutesOutput{RetrievedAt: c.retrievedAt(), Scope: s.label()}
	for _, h := range hits {
		ops := h.r.OperatorsZh
		out.Routes = append(out.Routes, BusRouteSummary{
			RouteName:   h.r.NameZh,
			RouteUID:    h.r.UID,
			Departure:   h.r.DepZh,
			Destination: h.r.DestZh,
			Operators:   ops,
			InterCity:   h.r.InterCity,
		})
	}
	if len(out.Routes) > limit {
		out.Routes = out.Routes[:limit]
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("共 %d 條符合，只列出前 %d 條；請用更完整的路線名稱", len(hits), limit))
	}
	out.Count = len(out.Routes)
	if out.Count == 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%s找不到符合「%s」的路線：可能是名稱不符，或路線屬於其他縣市或公路客運（intercity: true）", s.label(), in.Query))
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Routes) }, func(n int) { out.Routes = out.Routes[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}

func (c *Client) searchBusRoutesByStops(ctx context.Context, in SearchBusRoutesInput) (SearchBusRoutesOutput, error) {
	if in.FromStop == "" || in.ToStop == "" {
		return SearchBusRoutesOutput{}, errors.New("依起訖站牌查路線需要同時指定 from_stop 與 to_stop")
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = "both"
		if in.InterCity {
			scope = "intercity"
		}
	}
	var scopes []busScope
	switch scope {
	case "city", "both":
		if in.City == "" {
			if scope == "both" {
				return SearchBusRoutesOutput{}, errors.New("scope=both 需要指定 city；只查公路客運請用 scope=intercity")
			}
			return SearchBusRoutesOutput{}, errors.New("scope=city 需要指定 city")
		}
		cs, err := resolveBusScope(in.City, false)
		if err != nil {
			return SearchBusRoutesOutput{}, err
		}
		scopes = append(scopes, cs)
		if scope == "both" {
			scopes = append(scopes, busScope{InterCity: true})
		}
	case "intercity":
		scopes = append(scopes, busScope{InterCity: true})
	default:
		return SearchBusRoutesOutput{}, fmt.Errorf("scope %q 不正確：請用 city、intercity 或 both", in.Scope)
	}
	var keys []string
	for _, s := range scopes {
		keys = append(keys, busAllStopsKey(s))
	}
	if err := c.require(ctx, "請用 scope=city 或 scope=intercity 只查一種", keys...); err != nil {
		return SearchBusRoutesOutput{}, err
	}

	type entry struct {
		rs    busRouteStops
		scope busScope
	}
	var all []entry
	var labels []string
	for _, s := range scopes {
		rows, err := c.busAllStops(ctx, s)
		if err != nil {
			return SearchBusRoutesOutput{}, err
		}
		for _, r := range rows {
			all = append(all, entry{r, s})
		}
		labels = append(labels, s.label())
	}

	// Exact names win; fall back to substring matching only when no stop
	// matches exactly.
	fromKey, toKey := normName(in.FromStop), normName(in.ToStop)
	exact := func(key string) bool {
		for _, e := range all {
			for _, st := range e.rs.Stops {
				if normName(st.NameZh) == key || normName(st.NameEn) == key {
					return true
				}
			}
		}
		return false
	}
	fromExact, toExact := exact(fromKey), exact(toKey)
	match := func(st busStop, key string, ex bool) bool {
		if ex {
			return normName(st.NameZh) == key || normName(st.NameEn) == key
		}
		return strings.Contains(normName(st.NameZh), key)
	}
	opKey := normName(in.Operator)
	out := SearchBusRoutesOutput{RetrievedAt: c.retrievedAt(), Scope: strings.Join(labels, "、")}
	fromNames, toNames := map[string]bool{}, map[string]bool{}
	for _, e := range all {
		if opKey != "" && !slices.ContainsFunc(e.rs.OperatorsZh, func(o string) bool { return strings.Contains(normName(o), opKey) }) &&
			!slices.ContainsFunc(e.rs.OperatorsEn, func(o string) bool { return o != "" && strings.Contains(normName(o), opKey) }) {
			continue
		}
		for i, from := range e.rs.Stops {
			if !match(from, fromKey, fromExact) {
				continue
			}
			fromNames[from.NameZh] = true
			for _, to := range e.rs.Stops[i+1:] {
				if !match(to, toKey, toExact) {
					continue
				}
				toNames[to.NameZh] = true
				ops := e.rs.OperatorsZh
				m := BusODMatch{
					RouteName:    e.rs.RouteZh,
					SubRouteName: e.rs.SubRouteZh,
					Direction:    e.rs.Direction,
					DirectionTxt: directionLabel(e.rs.Direction),
					InterCity:    e.scope.InterCity,
					Operators:    ops,
					From:         BusStopRef{StopUID: from.UID, Name: from.NameZh, Sequence: from.Seq},
					To:           BusStopRef{StopUID: to.UID, Name: to.NameZh, Sequence: to.Seq},
					StopsBetween: to.Seq - from.Seq,
				}
				if !e.scope.InterCity {
					m.City = e.scope.City.Name
				}
				if m.SubRouteName == m.RouteName {
					m.SubRouteName = ""
				}
				out.Matches = append(out.Matches, m)
				break
			}
		}
	}
	slices.SortStableFunc(out.Matches, func(a, b BusODMatch) int { return a.StopsBetween - b.StopsBetween })
	limit := clampLimit(in.Limit, 20, 50)
	if len(out.Matches) > limit {
		out.Matches = out.Matches[:limit]
		out.Truncated = true
	}
	out.Count = len(out.Matches)
	if !fromExact {
		out.Notes = append(out.Notes, fmt.Sprintf("沒有站名完全等於「%s」的站牌，改用包含比對", in.FromStop))
	}
	if !toExact {
		out.Notes = append(out.Notes, fmt.Sprintf("沒有站名完全等於「%s」的站牌，改用包含比對", in.ToStop))
	}
	if out.Count == 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("找不到先經過「%s」再到「%s」的路線。from_stop 比對到的站名：%s；to_stop 比對到的站名：%s。請確認站名或改用其他 scope",
			in.FromStop, in.ToStop, orNone(sortedKeys(fromNames)), orNone(sortedKeys(toNames))))
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Matches) }, func(n int) { out.Matches = out.Matches[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "（無）"
	}
	return candidates(s, 10)
}

// --- tdx_get_bus_arrivals ---

// BusArrivalsInput is the input of tdx_get_bus_arrivals.
type BusArrivalsInput struct {
	City      string `json:"city,omitempty" jsonschema:"City or county, e.g. 臺北市, 台北, Taipei; omit when intercity is true"`
	InterCity bool   `json:"intercity,omitempty" jsonschema:"Intercity (公路客運) route instead of a city bus route"`
	RouteName string `json:"route_name" jsonschema:"Bus route name, e.g. 307, 紅30"`
	StopName  string `json:"stop_name,omitempty" jsonschema:"Optional stop name to focus on"`
	Direction *int   `json:"direction,omitempty" jsonschema:"0 = outbound (去程), 1 = return (返程), 2 = loop (迴圈)"`
}

// BusStopArrival is one stop with its estimated arrival.
type BusStopArrival struct {
	Sequence    int    `json:"sequence"`
	Name        string `json:"name"`
	StopUID     string `json:"stop_uid"`
	ETAMinutes  *int   `json:"eta_minutes"`
	Status      string `json:"status"`
	Plate       string `json:"plate,omitempty"`
	NextBusTime string `json:"next_bus_time,omitempty"`
}

// DirectionStops is one direction of a (sub)route.
type DirectionStops struct {
	SubRouteName string           `json:"sub_route_name,omitempty"`
	Direction    int              `json:"direction"`
	DirectionTxt string           `json:"direction_label"`
	From         string           `json:"from"`
	To           string           `json:"to"`
	Stops        []BusStopArrival `json:"stops"`
}

// BusArrivalsOutput is the output of tdx_get_bus_arrivals.
type BusArrivalsOutput struct {
	RetrievedAt string           `json:"retrieved_at"`
	UpdatedAt   string           `json:"updated_at,omitempty"`
	City        string           `json:"city"`
	RouteName   string           `json:"route_name"`
	Truncated   bool             `json:"truncated,omitempty"`
	Notes       []string         `json:"notes,omitempty"`
	Directions  []DirectionStops `json:"directions"`
}

// BusArrivals implements tdx_get_bus_arrivals.
func (c *Client) BusArrivals(ctx context.Context, in BusArrivalsInput) (BusArrivalsOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return BusArrivalsOutput{}, err
	}
	route := strings.TrimSpace(in.RouteName)
	if !validID(route) {
		return BusArrivalsOutput{}, errors.New("請指定 route_name（例如 307、紅30）")
	}
	s, err := resolveBusScope(in.City, in.InterCity)
	if err != nil {
		return BusArrivalsOutput{}, err
	}
	if err := c.require(ctx, "", c.busRouteStopsKey(s, route), busETAKey(s, route)); err != nil {
		return BusArrivalsOutput{}, err
	}
	stops, err := c.busRouteStopsFor(ctx, s, route)
	if err != nil {
		return BusArrivalsOutput{}, err
	}
	if len(stops) == 0 {
		return BusArrivalsOutput{}, c.routeNotFound(s, route)
	}
	etas, err := c.busETAs(ctx, s, route)
	if err != nil {
		return BusArrivalsOutput{}, err
	}
	byStop := map[string][]busETA{}
	updated := ""
	for _, e := range etas {
		byStop[e.StopUID] = append(byStop[e.StopUID], e)
		if e.UpdateTime > updated {
			updated = e.UpdateTime
		}
	}

	out := BusArrivalsOutput{RetrievedAt: c.retrievedAt(), UpdatedAt: updated, City: s.label(), RouteName: route}
	stopKey := normName(in.StopName)
	foundStop := false
	for _, rs := range stops {
		if in.Direction != nil && rs.Direction != *in.Direction {
			continue
		}
		d := DirectionStops{Direction: rs.Direction, DirectionTxt: directionLabel(rs.Direction)}
		if sub := rs.SubRouteZh; sub != rs.RouteZh {
			d.SubRouteName = sub
		}
		if n := len(rs.Stops); n > 0 {
			d.From = rs.Stops[0].NameZh
			d.To = rs.Stops[n-1].NameZh
		}
		for _, st := range rs.Stops {
			a := BusStopArrival{Sequence: st.Seq, Name: st.NameZh, StopUID: st.UID, Status: "無資料"}
			if e, ok := pickETA(byStop[st.UID], rs); ok {
				a.Status = stopStatusLabel(e.Status)
				if e.Plate != "-1" {
					a.Plate = e.Plate
				}
				a.NextBusTime = e.NextBusTime
				if e.Seconds != nil && (e.Status < 2 || e.Status > 4) && e.Plate != "-1" {
					m := *e.Seconds / 60
					a.ETAMinutes = &m
				}
			}
			d.Stops = append(d.Stops, a)
		}
		if stopKey != "" {
			idx := slices.IndexFunc(rs.Stops, func(st busStop) bool { return normName(st.NameZh) == stopKey || normName(st.NameEn) == stopKey })
			if idx < 0 {
				idx = slices.IndexFunc(rs.Stops, func(st busStop) bool { return strings.Contains(normName(st.NameZh), stopKey) })
			}
			if idx < 0 {
				continue
			}
			foundStop = true
			d.Stops = d.Stops[max(0, idx-3):min(len(d.Stops), idx+3)]
		}
		out.Directions = append(out.Directions, d)
	}
	if stopKey != "" && !foundStop {
		var names []string
		for _, st := range stops[0].Stops {
			names = append(names, st.NameZh)
		}
		return BusArrivalsOutput{}, fmt.Errorf("%s 路線沒有站牌「%s」；這條路線的站牌：%s", route, in.StopName, candidates(names, 60))
	}
	if len(out.Directions) == 0 && in.Direction != nil {
		return BusArrivalsOutput{}, fmt.Errorf("%s 路線沒有方向 %d 的資料", route, *in.Direction)
	}
	if len(etas) == 0 {
		out.Notes = append(out.Notes, "目前沒有預估到站資料：可能是非營運時段，或資料來源暫時沒有提供")
	}
	if stopKey != "" {
		out.Notes = append(out.Notes, "只列出指定站牌前 3 站到後 2 站")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Directions) }, func(n int) { out.Directions = out.Directions[:n] }, func() {
		out.Truncated = true
		out.Notes = append(out.Notes, "輸出太長：請指定 direction 或 stop_name")
	})
	return out, nil
}

// pickETA chooses the estimate of a stop: the one on the same sub-route,
// else the same direction, else any. The ETA direction is the vehicle's,
// so the StopOfRoute direction wins.
func pickETA(es []busETA, rs busRouteStops) (busETA, bool) {
	if len(es) == 0 {
		return busETA{}, false
	}
	for _, e := range es {
		if e.SubRouteUID != "" && e.SubRouteUID == rs.SubRouteUID {
			return e, true
		}
	}
	for _, e := range es {
		if e.Direction == rs.Direction {
			return e, true
		}
	}
	return es[0], true
}

// routeNotFound explains a missing route, listing candidates only from a
// cached route list so the error path does not spend more requests.
func (c *Client) routeNotFound(s busScope, route string) error {
	msg := fmt.Sprintf("%s找不到路線「%s」", s.label(), route)
	if v, ok := c.cacheGet(busRoutesKey(s)); ok {
		var names []string
		q := normName(route)
		for _, r := range v.([]busRoute) {
			if strings.Contains(normName(r.NameZh), q) || strings.Contains(q, normName(r.NameZh)) {
				names = append(names, r.NameZh)
			}
		}
		if len(names) > 0 {
			return fmt.Errorf("%s；相近的路線：%s", msg, candidates(names, 5))
		}
	}
	return fmt.Errorf("%s；請先用 tdx_search_bus_routes 確認路線名稱，公路客運請加 intercity: true", msg)
}

func (c *Client) cacheGet(key string) (any, bool) {
	if !c.cacheEnabled {
		return nil, false
	}
	return c.cache.Get(key)
}
