package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	busv2 "github.com/minchao/go-tdx/basic/bus/v2"
	ttv2 "github.com/minchao/go-tdx/basic/tourism/v2"

	"github.com/minchao/go-tdx-mcp/internal/catalog"
)

// --- cached slim records ---

type taiwanTripRoute struct {
	UID, City   string
	Name        string
	From, To    string
	Operators   []string
	Price       string
	Headsigns   map[int]string
	First, Last string
}

type taiwanTripETA struct {
	Stop        string
	Direction   int
	Seconds     *int
	Status      int
	NextBusTime string
}

const taiwanTripRoutesKey = "tourism.bus.routes"

func (c *Client) taiwanTripRoutes(ctx context.Context) ([]taiwanTripRoute, error) {
	return cachedFetch(ctx, c, taiwanTripRoutesKey, ttlReference, func(ctx context.Context) ([]taiwanTripRoute, error) {
		resp, err := c.ttBus.TaiwanTripBusApiRoute2263WithResponse(ctx, &ttv2.TaiwanTripBusApiRoute2263Params{Format: ttv2.TaiwanTripBusApiRoute2263ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		var out []taiwanTripRoute
		for _, r := range *resp.JSON200 {
			t := taiwanTripRoute{UID: r.RouteUID, City: deref(r.City), From: deref(r.DepartureStopNameZh), To: deref(r.DestinationStopNameZh),
				Price: clean(r.TicketPriceDescriptionZh), Headsigns: map[int]string{}}
			for _, o := range r.Operators {
				if n := o.OperatorName.ZhTw; n != "" && !slices.Contains(t.Operators, n) {
					t.Operators = append(t.Operators, n)
				}
			}
			for _, s := range deref(r.SubRoutes) {
				if t.Name == "" {
					t.Name = strings.TrimSpace(s.TaiwanTripName.ZhTw)
				}
				if h := deref(s.Headsign); h != "" && t.Headsigns[int(s.Direction)] == "" {
					t.Headsigns[int(s.Direction)] = h
				}
				if t.First == "" {
					t.First, t.Last = deref(s.FirstBusTime), deref(s.LastBusTime)
				}
			}
			if t.Name != "" {
				out = append(out, t)
			}
		}
		return out, nil
	})
}

func taiwanTripETAKey(name string) string { return cacheKey("tourism.bus.eta", name) }
func taiwanTripCityETAKey(uid string) string {
	return cacheKey("tourism.bus.city_eta", uid)
}

func (c *Client) taiwanTripETAs(ctx context.Context, name, uid string) ([]taiwanTripETA, error) {
	return cachedFetch(ctx, c, taiwanTripETAKey(name), ttlRealtime, func(ctx context.Context) ([]taiwanTripETA, error) {
		resp, err := c.ttBus.TaiwanTripBusApiEstimatedTimeOfArrival22621WithResponse(ctx, name, &ttv2.TaiwanTripBusApiEstimatedTimeOfArrival22621Params{Format: ttv2.TaiwanTripBusApiEstimatedTimeOfArrival22621ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		var out []taiwanTripETA
		for _, r := range *resp.JSON200 {
			if deref(r.RouteUID) != uid {
				continue
			}
			e := taiwanTripETA{Direction: int(r.Direction), Status: int(deref(r.StopStatus)), NextBusTime: normTimePtr(r.NextBusTime)}
			if r.StopName != nil {
				e.Stop = r.StopName.ZhTw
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

// taiwanTripCityETAs reads the arrivals of the route from the city bus
// data: some Taiwan Trip routes, such as New Taipei's, have no data in
// the Taiwan Trip arrivals.
func (c *Client) taiwanTripCityETAs(ctx context.Context, city, uid string) ([]taiwanTripETA, error) {
	return cachedFetch(ctx, c, taiwanTripCityETAKey(uid), ttlRealtime, func(ctx context.Context) ([]taiwanTripETA, error) {
		filter := "RouteUID eq " + odataString(uid)
		resp, err := c.bus.CityBusApiEstimatedTimeOfArrival2032WithResponse(ctx, busv2.CityBusApiEstimatedTimeOfArrival2032ParamsCity(city),
			&busv2.CityBusApiEstimatedTimeOfArrival2032Params{Filter: &filter, Format: busv2.CityBusApiEstimatedTimeOfArrival2032ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		var out []taiwanTripETA
		for _, r := range *resp.JSON200 {
			e := taiwanTripETA{Direction: int(r.Direction), Status: int(deref(r.StopStatus)), NextBusTime: normTimePtr(r.NextBusTime)}
			if r.StopName != nil {
				e.Stop = r.StopName.ZhTw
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

// --- tdx_get_taiwan_trip_bus ---

// TaiwanTripBusInput is the input of tdx_get_taiwan_trip_bus.
type TaiwanTripBusInput struct {
	Route string `json:"route" jsonschema:"Taiwan Trip (台灣好行) route name or part of it, e.g. 太魯閣, 皇冠北海岸線, 日月潭"`
	Stop  string `json:"stop,omitempty" jsonschema:"Stop name keyword; omit to list the stops a bus is approaching"`
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum arrivals (default 15, max 50)"`
}

// TaiwanTripArrival is the arrival estimate at one stop.
type TaiwanTripArrival struct {
	Stop        string `json:"stop"`
	Direction   string `json:"direction"`
	Minutes     *int   `json:"minutes,omitempty"`
	Status      string `json:"status"`
	NextBusTime string `json:"next_bus_time,omitempty"`
}

// TaiwanTripBusOutput is the output of tdx_get_taiwan_trip_bus.
type TaiwanTripBusOutput struct {
	RetrievedAt string              `json:"retrieved_at"`
	Route       string              `json:"route"`
	RouteUID    string              `json:"route_uid"`
	City        string              `json:"city,omitempty"`
	From        string              `json:"from,omitempty"`
	To          string              `json:"to,omitempty"`
	Operators   []string            `json:"operators,omitempty"`
	FirstBus    string              `json:"first_bus,omitempty"`
	LastBus     string              `json:"last_bus,omitempty"`
	Price       string              `json:"price,omitempty"`
	Count       int                 `json:"count"`
	Arrivals    []TaiwanTripArrival `json:"arrivals"`
	Truncated   bool                `json:"truncated,omitempty"`
	Notes       []string            `json:"notes,omitempty"`
}

const taiwanTripPriceRunes = 300

// FindTaiwanTripRoute picks the route whose name contains key; an exact
// name wins over partial matches.
func findTaiwanTripRoute(routes []taiwanTripRoute, key string) (taiwanTripRoute, error) {
	k := normName(key)
	if k == "" {
		return taiwanTripRoute{}, errors.New("請指定台灣好行路線名稱，例如 太魯閣線")
	}
	var hits []taiwanTripRoute
	for _, r := range routes {
		n := normName(r.Name)
		if n == k {
			return r, nil
		}
		if strings.Contains(n, k) {
			hits = append(hits, r)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return taiwanTripRoute{}, fmt.Errorf("找不到台灣好行路線「%s」", key)
	}
	var names []string
	for _, r := range hits[:min(15, len(hits))] {
		names = append(names, r.Name)
	}
	return taiwanTripRoute{}, fmt.Errorf("「%s」符合多條台灣好行路線，請指定完整名稱：%s", key, strings.Join(names, "、"))
}

// TaiwanTripBus implements tdx_get_taiwan_trip_bus.
func (c *Client) TaiwanTripBus(ctx context.Context, in TaiwanTripBusInput) (TaiwanTripBusOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return TaiwanTripBusOutput{}, err
	}
	if strings.TrimSpace(in.Route) == "" {
		return TaiwanTripBusOutput{}, errors.New("請指定台灣好行路線名稱，例如 太魯閣線")
	}
	// The route list is needed first; the arrivals key depends on it.
	if err := c.require(ctx, "", taiwanTripRoutesKey); err != nil {
		return TaiwanTripBusOutput{}, err
	}
	routes, err := c.taiwanTripRoutes(ctx)
	if err != nil {
		return TaiwanTripBusOutput{}, err
	}
	r, err := findTaiwanTripRoute(routes, in.Route)
	if err != nil {
		return TaiwanTripBusOutput{}, err
	}
	if err := c.require(ctx, "", taiwanTripETAKey(r.Name)); err != nil {
		return TaiwanTripBusOutput{}, err
	}
	etas, err := c.taiwanTripETAs(ctx, r.Name, r.UID)
	if err != nil {
		return TaiwanTripBusOutput{}, err
	}
	out := TaiwanTripBusOutput{RetrievedAt: c.retrievedAt(), Route: r.Name, RouteUID: r.UID, From: r.From, To: r.To,
		Operators: r.Operators, FirstBus: r.First, LastBus: r.Last, Price: truncateRunes(r.Price, taiwanTripPriceRunes), Arrivals: []TaiwanTripArrival{}}
	if city := cityByCode(r.City); city.Name != r.City {
		out.City = city.Name
	}
	if len(etas) == 0 && slices.Contains(catalog.Enum("/v2/Bus/EstimatedTimeOfArrival/City/{City}", "City"), r.City) {
		if c.cached(taiwanTripCityETAKey(r.UID)) || remaining(ctx) > 0 {
			if etas, err = c.taiwanTripCityETAs(ctx, r.City, r.UID); err != nil {
				out.Notes = append(out.Notes, "市區公車到站資料查詢失敗："+err.Error())
			}
		} else {
			out.Notes = append(out.Notes, "台灣好行沒有這條路線的到站資料；可改用 tdx_get_bus_arrival 查市區公車")
		}
	}

	stopKey := normName(in.Stop)
	var rows []taiwanTripETA
	for _, e := range etas {
		if stopKey != "" && !strings.Contains(normName(e.Stop), stopKey) {
			continue
		}
		if stopKey == "" && e.Seconds == nil {
			continue
		}
		rows = append(rows, e)
	}
	slices.SortStableFunc(rows, func(a, b taiwanTripETA) int {
		switch {
		case a.Seconds != nil && b.Seconds != nil:
			return *a.Seconds - *b.Seconds
		case a.Seconds != nil:
			return -1
		case b.Seconds != nil:
			return 1
		}
		return a.Direction - b.Direction
	})
	limit := clampLimit(in.Limit, 15, 50)
	if len(rows) > limit {
		out.Notes = append(out.Notes, fmt.Sprintf("共 %d 筆，只列出前 %d 筆", len(rows), limit))
		rows, out.Truncated = rows[:limit], true
	}
	for _, e := range rows {
		a := TaiwanTripArrival{Stop: e.Stop, Direction: r.Headsigns[e.Direction], Status: stopStatusLabel(e.Status), NextBusTime: e.NextBusTime}
		if a.Direction == "" {
			a.Direction = directionLabel(e.Direction)
		}
		if e.Seconds != nil {
			m := *e.Seconds / 60
			a.Minutes = &m
			a.Status = "預估到站"
		}
		out.Arrivals = append(out.Arrivals, a)
	}
	out.Count = len(out.Arrivals)
	switch {
	case len(etas) == 0:
		out.Notes = append(out.Notes, "目前沒有這條路線的到站資料")
	case stopKey != "" && out.Count == 0:
		out.Notes = append(out.Notes, fmt.Sprintf("這條路線沒有站名含「%s」的站牌", in.Stop))
	case out.Count == 0:
		status := map[string]int{}
		for _, e := range etas {
			status[stopStatusLabel(e.Status)]++
		}
		var parts []string
		for _, s := range []string{"尚未發車", "末班車已過", "今日未營運", "交管不停靠"} {
			if status[s] > 0 {
				parts = append(parts, fmt.Sprintf("%s %d 站", s, status[s]))
			}
		}
		out.Notes = append(out.Notes, "目前沒有車輛即將到站："+strings.Join(parts, "、"))
	}
	return out, nil
}
