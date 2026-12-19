package tdxadapter

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	busv2 "github.com/minchao/go-tdx/basic/bus/v2"
	railv2 "github.com/minchao/go-tdx/basic/rail/v2"
	railv3 "github.com/minchao/go-tdx/basic/rail/v3"
	shipv3 "github.com/minchao/go-tdx/basic/ship/v3"
)

const (
	alertModeBus   = "bus"
	alertModeTRA   = "tra"
	alertModeTHSR  = "thsr"
	alertModeMetro = "metro"
	alertModeShip  = "ship"

	ttlAlert = 5 * time.Minute
)

// AlertModes lists the modes of tdx_get_service_alerts.
var AlertModes = []string{alertModeBus, alertModeTRA, alertModeTHSR, alertModeMetro, alertModeShip}

// Cities served by the bus Alert and News endpoints (spec enums).
var (
	busAlertCities = []string{"Taipei", "NewTaipei", "Taoyuan", "Taichung", "Kaohsiung", "Keelung", "Hsinchu", "HsinchuCounty", "MiaoliCounty", "ChanghuaCounty", "NantouCounty", "YunlinCounty", "ChiayiCounty", "Chiayi", "PingtungCounty", "YilanCounty", "HualienCounty", "TaitungCounty", "PenghuCounty"}
	busNewsCities  = []string{"Taipei", "NewTaipei", "Taoyuan", "Taichung", "Tainan", "Kaohsiung", "Keelung", "Hsinchu", "HsinchuCounty", "MiaoliCounty", "ChanghuaCounty", "NantouCounty", "YunlinCounty", "ChiayiCounty", "Chiayi", "PingtungCounty", "YilanCounty", "HualienCounty", "TaitungCounty", "PenghuCounty", "KinmenCounty"}
)

// --- cached slim records ---

// alertStatus is the operating status an alert reports.
type alertStatus int

const (
	statusUnknown alertStatus = iota
	statusNormal
	statusDisrupted
	statusStopped
)

func (s alertStatus) label() string {
	switch s {
	case statusNormal:
		return "正常營運"
	case statusDisrupted:
		return "有異常狀況"
	case statusStopped:
		return "營運停止"
	}
	return ""
}

// railStatus converts the 0/1/2 status of TRA, metro, ship and bus alerts.
func railStatus(v int32) alertStatus {
	switch v {
	case 0:
		return statusStopped
	case 1:
		return statusNormal
	case 2:
		return statusDisrupted
	}
	return statusUnknown
}

type alertItem struct {
	Title, Description string
	Status             alertStatus
	Level, Effect      string
	Cause, Direction   string
	Affected           []string
	Start, End         string // RFC 3339 or ""
	Published          string
	URL, Department    string
}

type alertList struct {
	UpdatedAt string
	Items     []alertItem
}

type newsItem struct {
	Title, Description string
	Published          string
	Start, End         string
	URL                string
}

// --- labels ---

func alertLevel(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 1:
		return "重度"
	case 2:
		return "中度"
	case 3:
		return "輕度"
	}
	return ""
}

func busAlertEffect(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 1:
		return "改道或站牌不停靠"
	case 2:
		return "班次增加"
	case 3:
		return "班次減少"
	case 4:
		return "班次取消"
	case 5:
		return "班次改變"
	case 6:
		return "站點異動"
	case 7:
		return "重大延遲"
	case 254:
		return "其他影響"
	}
	return ""
}

func shipAlertEffect(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 1:
		return "船舶改道"
	case 2:
		return "班次增加"
	case 3:
		return "班次減少"
	case 4:
		return "班次取消"
	case 5:
		return "班次改變"
	case 6:
		return "停靠站異動"
	case 7:
		return "重大延遲"
	case 254:
		return "其他影響"
	}
	return ""
}

func busAlertCause(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 1:
		return "事故"
	case 2:
		return "維護檢修"
	case 3:
		return "技術問題"
	case 4:
		return "施工"
	case 5:
		return "醫療緊急狀況"
	case 6:
		return "氣候"
	case 7:
		return "示威遊行"
	case 8:
		return "維安管制"
	case 9:
		return "假日或節慶"
	case 10:
		return "罷工"
	case 11:
		return "活動"
	case 254:
		return "其他"
	}
	return ""
}

// shipAlertCause drops the "0" that ship alerts give for no cause.
func shipAlertCause(v *string) string {
	if c := strings.TrimSpace(deref(v)); c != "0" {
		return c
	}
	return ""
}

// railDirection labels the direction of a TRA or THSR alert.
func railDirection(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 0:
		return "南下"
	case 1:
		return "北上"
	case 2:
		return "雙向"
	}
	return ""
}

func metroDirection(v *int32) string {
	if v == nil {
		return ""
	}
	switch *v {
	case 0:
		return "去程"
	case 1:
		return "返程"
	}
	return ""
}

// addName appends a non-empty, not yet listed name.
func addName(names []string, name string) []string {
	name = strings.TrimSpace(name)
	if name == "" || slices.Contains(names, name) {
		return names
	}
	return append(names, name)
}

func section(from, to *string) string {
	f, t := strings.TrimSpace(deref(from)), strings.TrimSpace(deref(to))
	switch {
	case f != "" && t != "" && f != t:
		return f + "－" + t
	case f != "":
		return f
	}
	return t
}

// --- fetchers ---

// alertScope is what one mode is queried for: a bus scope, a metro
// system, or nothing (TRA, THSR, ship are national).
type alertScope struct {
	Mode  string
	Bus   busScope
	Metro MetroSystem
}

func (s alertScope) key() string {
	switch s.Mode {
	case alertModeBus:
		return s.Mode + ":" + s.Bus.key()
	case alertModeMetro:
		return s.Mode + ":" + s.Metro.Code
	}
	return s.Mode
}

func (s alertScope) label() string {
	switch s.Mode {
	case alertModeBus:
		return s.Bus.label() + "公車"
	case alertModeTRA:
		return "臺鐵"
	case alertModeTHSR:
		return "高鐵"
	case alertModeMetro:
		return s.Metro.Name
	}
	return "航運"
}

func alertsKey(s alertScope) string { return cacheKey("alerts", s.key()) }
func newsKey(s alertScope) string   { return cacheKey("news", s.key()) }

func (c *Client) alerts(ctx context.Context, s alertScope) (alertList, error) {
	return cachedFetch(ctx, c, alertsKey(s), ttlAlert, func(ctx context.Context) (alertList, error) {
		switch s.Mode {
		case alertModeBus:
			return c.busAlerts(ctx, s.Bus)
		case alertModeTRA:
			return c.traAlerts(ctx)
		case alertModeTHSR:
			return c.thsrAlerts(ctx)
		case alertModeMetro:
			return c.metroAlerts(ctx, s.Metro)
		}
		return c.shipAlerts(ctx)
	})
}

func (c *Client) busAlerts(ctx context.Context, s busScope) (alertList, error) {
	var rows []busv2.PTXServiceDTOBusSpecificationV2BusAlert
	if s.InterCity {
		resp, err := c.bus.InterCityBusApiAlert2079WithResponse(ctx, &busv2.InterCityBusApiAlert2079Params{Format: busv2.InterCityBusApiAlert2079ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return alertList{}, err
		}
		rows = *resp.JSON200
	} else {
		resp, err := c.bus.CityBusApiAlert2053WithResponse(ctx, busv2.CityBusApiAlert2053ParamsCity(s.City.Code), &busv2.CityBusApiAlert2053Params{Format: busv2.CityBusApiAlert2053ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return alertList{}, err
		}
		rows = *resp.JSON200
	}
	var out alertList
	for _, r := range rows {
		it := alertItem{
			Title: r.Title, Description: r.Description, Effect: busAlertEffect(r.Effect), Cause: busAlertCause(r.Cause),
			Start: normTime(r.StartTime), End: normTime(r.EndTime), Published: normTimePtr(r.PublishTime),
			URL: deref(r.AlertURL), Department: r.Department,
		}
		if r.Status != nil {
			it.Status = railStatus(*r.Status)
		}
		if r.Scope.Routes != nil {
			for _, rt := range *r.Scope.Routes {
				if rt.RouteName != nil {
					it.Affected = addName(it.Affected, rt.RouteName.ZhTw)
				}
			}
		}
		if r.Scope.Operators != nil {
			for _, op := range *r.Scope.Operators {
				if op.OperatorName != nil {
					it.Affected = addName(it.Affected, op.OperatorName.ZhTw)
				}
			}
		}
		out.Items = append(out.Items, it)
		out.UpdatedAt = max(out.UpdatedAt, normTimePtr(r.SrcUpdateTime))
	}
	return out, nil
}

func (c *Client) traAlerts(ctx context.Context) (alertList, error) {
	resp, err := c.railV3.AlertApiControllerGet3218WithResponse(ctx, &railv3.AlertApiControllerGet3218Params{Format: railv3.AlertApiControllerGet3218ParamsFormatJSON})
	if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
		return alertList{}, err
	}
	out := alertList{UpdatedAt: normTime(resp.JSON200.SrcUpdateTime)}
	for _, r := range resp.JSON200.Alerts {
		it := alertItem{
			Title: r.Title, Description: r.Description, Status: railStatus(r.Status), Level: alertLevel(r.Level),
			Effect: deref(r.Effect), Cause: deref(r.Reason), Direction: railDirection(r.Direction),
			Start: normTimePtr(r.StartTime), End: normTimePtr(r.EndTime), Published: normTimePtr(r.PublishTime), URL: deref(r.AlertURL),
		}
		if sc := r.Scope; sc != nil {
			if sc.Lines != nil {
				for _, l := range *sc.Lines {
					it.Affected = addName(it.Affected, deref(l.LineName))
				}
			}
			if sc.LineSections != nil {
				for _, l := range *sc.LineSections {
					it.Affected = addName(it.Affected, section(l.StartingStationName, l.EndingStationName))
				}
			}
			if sc.Stations != nil {
				for _, st := range *sc.Stations {
					it.Affected = addName(it.Affected, deref(st.StationName))
				}
			}
			if sc.Trains != nil {
				for _, tr := range *sc.Trains {
					if no := deref(tr.TrainNo); no != "" {
						it.Affected = addName(it.Affected, no+" 次")
					}
				}
			}
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (c *Client) thsrAlerts(ctx context.Context) (alertList, error) {
	resp, err := c.railV2.THSRApiAlertInfo2127WithResponse(ctx, &railv2.THSRApiAlertInfo2127Params{Format: railv2.THSRApiAlertInfo2127ParamsFormatJSON})
	if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
		return alertList{}, err
	}
	var out alertList
	for _, r := range *resp.JSON200 {
		// THSR uses a symbol: empty = normal, ▲ = disrupted, X = stopped.
		st := statusNormal
		switch strings.TrimSpace(r.Status) {
		case "▲":
			st = statusDisrupted
		case "X", "x", "Ｘ":
			st = statusStopped
		}
		it := alertItem{
			Title: r.Title, Description: deref(r.Description), Status: st, Level: alertLevel(r.Level),
			Effect: deref(r.Effect), Cause: deref(r.Reason), Direction: railDirection(r.Direction),
			Start: normTimePtr(r.StartTime), End: normTimePtr(r.EndTime), Published: normTimePtr(r.PublishTime), URL: deref(r.AlertURL),
		}
		if r.Scope != nil && r.Scope.LineSections != nil {
			for _, l := range *r.Scope.LineSections {
				it.Affected = addName(it.Affected, section(l.StartingStationName, l.EndingStationName))
			}
		}
		out.Items = append(out.Items, it)
		out.UpdatedAt = max(out.UpdatedAt, normTime(r.SrcUpdateTime))
	}
	return out, nil
}

func (c *Client) metroAlerts(ctx context.Context, m MetroSystem) (alertList, error) {
	resp, err := c.railV2.MetroApiAlert2107WithResponse(ctx, railv2.MetroApiAlert2107ParamsRailSystem(m.Code), &railv2.MetroApiAlert2107Params{Format: railv2.MetroApiAlert2107ParamsFormatJSON})
	if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
		return alertList{}, err
	}
	out := alertList{UpdatedAt: normTime(resp.JSON200.SrcUpdateTime)}
	for _, r := range resp.JSON200.Alerts {
		it := alertItem{
			Title: r.Title, Description: r.Description, Status: railStatus(r.Status), Level: alertLevel(r.Level),
			Effect: deref(r.Effect), Cause: deref(r.Reason), Direction: metroDirection(r.Direction),
			Start: normTimePtr(r.StartTime), End: normTimePtr(r.EndTime), Published: normTimePtr(r.PublishTime), URL: deref(r.AlertURL),
		}
		for _, l := range r.Scope.Lines {
			it.Affected = addName(it.Affected, deref(l.LineName))
		}
		for _, l := range r.Scope.LineSections {
			it.Affected = addName(it.Affected, section(l.StartingStationName, l.EndingStationName))
		}
		for _, st := range r.Scope.Stations {
			it.Affected = addName(it.Affected, deref(st.StationName))
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (c *Client) shipAlerts(ctx context.Context) (alertList, error) {
	resp, err := c.ship.ShipInternationalAlert3254WithResponse(ctx, &shipv3.ShipInternationalAlert3254Params{Format: shipv3.ShipInternationalAlert3254ParamsFormatJSON})
	if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
		return alertList{}, err
	}
	out := alertList{UpdatedAt: normTime(resp.JSON200.SrcUpdateTime)}
	for _, r := range resp.JSON200.Alerts {
		it := alertItem{
			Title: r.Title, Description: r.Description, Status: railStatus(r.Status), Level: alertLevel(r.Level),
			Effect: shipAlertEffect(r.Effect), Cause: shipAlertCause(r.Cause),
			Start: normTime(r.StartTime), End: normTime(r.EndTime), Published: normTime(r.PublishTime),
			URL: deref(r.AlertURL), Department: r.Department,
		}
		if sc := r.Scope; sc != nil {
			if sc.Routes != nil {
				for _, rt := range *sc.Routes {
					if rt.RouteName != nil {
						it.Affected = addName(it.Affected, deref(rt.RouteName.ZhTw))
					}
				}
			}
			if sc.Ports != nil {
				for _, p := range *sc.Ports {
					if p.PortName != nil {
						it.Affected = addName(it.Affected, deref(p.PortName.ZhTw))
					}
				}
			}
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (c *Client) news(ctx context.Context, s alertScope) ([]newsItem, error) {
	return cachedFetch(ctx, c, newsKey(s), ttlAlert, func(ctx context.Context) ([]newsItem, error) {
		var out []newsItem
		add := func(title, desc, published string, start, end *string, url string) {
			out = append(out, newsItem{Title: title, Description: desc, Published: normTime(published), Start: normTimePtr(start), End: normTimePtr(end), URL: url})
		}
		switch s.Mode {
		case alertModeBus:
			var rows []busv2.PTXServiceDTOBusSpecificationV2BusNews
			if s.Bus.InterCity {
				resp, err := c.bus.InterCityBusApiNews2070WithResponse(ctx, &busv2.InterCityBusApiNews2070Params{Format: busv2.InterCityBusApiNews2070ParamsFormatJSON})
				if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
					return nil, err
				}
				rows = *resp.JSON200
			} else {
				resp, err := c.bus.CityBusApiNews2044WithResponse(ctx, busv2.CityBusApiNews2044ParamsCity(s.Bus.City.Code), &busv2.CityBusApiNews2044Params{Format: busv2.CityBusApiNews2044ParamsFormatJSON})
				if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
					return nil, err
				}
				rows = *resp.JSON200
			}
			for _, r := range rows {
				add(r.Title, r.Description, r.PublishTime, &r.StartTime, &r.EndTime, deref(r.NewsURL))
			}
		case alertModeTRA:
			resp, err := c.railV3.NewsApiControllerGet3217WithResponse(ctx, &railv3.NewsApiControllerGet3217Params{Format: railv3.NewsApiControllerGet3217ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range resp.JSON200.Newses {
				add(r.Title, r.Description, r.PublishTime, r.StartTime, r.EndTime, deref(r.NewsURL))
			}
		case alertModeTHSR:
			resp, err := c.railV2.THSRApiNews2128WithResponse(ctx, &railv2.THSRApiNews2128Params{Format: railv2.THSRApiNews2128ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range *resp.JSON200 {
				add(r.Title, r.Description, r.PublishTime, &r.StartTime, r.EndTime, r.NewsUrl)
			}
		case alertModeMetro:
			resp, err := c.railV2.MetroApiNews2106WithResponse(ctx, railv2.MetroApiNews2106ParamsRailSystem(s.Metro.Code), &railv2.MetroApiNews2106Params{Format: railv2.MetroApiNews2106ParamsFormatJSON})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range resp.JSON200.Newses {
				add(r.Title, r.Description, r.PublishTime, r.StartTime, r.EndTime, deref(r.NewsURL))
			}
		}
		return out, nil
	})
}

// --- tdx_get_service_alerts ---

// ServiceAlertsInput is the input of tdx_get_service_alerts.
type ServiceAlertsInput struct {
	Mode        string `json:"mode" jsonschema:"bus, tra (臺鐵), thsr (高鐵), metro (捷運) or ship (航運)"`
	City        string `json:"city,omitempty" jsonschema:"City or county for bus alerts, e.g. 臺北市; omit when intercity is true"`
	InterCity   bool   `json:"intercity,omitempty" jsonschema:"Intercity (公路客運) bus alerts instead of a city's"`
	RailSystem  string `json:"rail_system,omitempty" jsonschema:"Metro system, required when mode is metro, e.g. TRTC, 北捷, KRTC, 高捷"`
	IncludeNews bool   `json:"include_news,omitempty" jsonschema:"Also list operator news (one more TDX request); not available for ship"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Maximum alerts (default 10, max 30); news are limited to 5"`
}

// ServiceAlert is one disruption notice.
type ServiceAlert struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status,omitempty"`
	Level       string   `json:"level,omitempty"`
	Effect      string   `json:"effect,omitempty"`
	Cause       string   `json:"cause,omitempty"`
	Direction   string   `json:"direction,omitempty"`
	Affected    []string `json:"affected,omitempty"`
	Upcoming    bool     `json:"upcoming,omitempty"`
	Start       string   `json:"start,omitempty"`
	End         string   `json:"end,omitempty"`
	Published   string   `json:"published,omitempty"`
	URL         string   `json:"url,omitempty"`
}

// ServiceNews is one operator news item.
type ServiceNews struct {
	Title     string `json:"title"`
	Summary   string `json:"summary,omitempty"`
	Published string `json:"published,omitempty"`
	End       string `json:"end,omitempty"`
	URL       string `json:"url,omitempty"`
}

// ServiceAlertsOutput is the output of tdx_get_service_alerts.
type ServiceAlertsOutput struct {
	RetrievedAt string         `json:"retrieved_at"`
	UpdatedAt   string         `json:"updated_at,omitempty"`
	Scope       string         `json:"scope"`
	Status      string         `json:"status"`
	Count       int            `json:"count"`
	Alerts      []ServiceAlert `json:"alerts"`
	News        []ServiceNews  `json:"news,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
	Notes       []string       `json:"notes,omitempty"`
}

const (
	alertDescRunes = 400
	newsDescRunes  = 150
	newsLimit      = 5
)

func resolveAlertScope(in ServiceAlertsInput) (alertScope, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	s := alertScope{Mode: mode}
	switch mode {
	case alertModeTRA, alertModeTHSR, alertModeShip:
		return s, nil
	case alertModeBus:
		b, err := resolveBusScope(in.City, in.InterCity)
		if err != nil {
			return s, err
		}
		if !b.InterCity && !slices.Contains(busAlertCities, b.City.Code) {
			return s, fmt.Errorf("TDX 沒有%s的公車通阻資料", b.City.Name)
		}
		s.Bus = b
		return s, nil
	case alertModeMetro:
		m, err := ResolveMetroSystem(in.RailSystem, "Alert")
		if err != nil {
			return s, err
		}
		s.Metro = m
		return s, nil
	}
	return s, fmt.Errorf("mode 必須是 %s", strings.Join(AlertModes, "、"))
}

// newsAvailable reports whether the scope has a News endpoint.
func newsAvailable(s alertScope) bool {
	switch s.Mode {
	case alertModeShip:
		return false
	case alertModeBus:
		return s.Bus.InterCity || slices.Contains(busNewsCities, s.Bus.City.Code)
	case alertModeMetro:
		return slices.Contains(metroEndpoint("News"), s.Metro.Code)
	}
	return true
}

// ended reports whether an RFC 3339 end time is before now.
func ended(end string, now time.Time) bool {
	if end == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, end)
	return err == nil && t.Before(now)
}

// upcoming reports whether an RFC 3339 start time is after now.
func upcoming(start string, now time.Time) bool {
	if start == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, start)
	return err == nil && t.After(now)
}

// ServiceAlerts implements tdx_get_service_alerts.
func (c *Client) ServiceAlerts(ctx context.Context, in ServiceAlertsInput) (ServiceAlertsOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return ServiceAlertsOutput{}, err
	}
	if strings.TrimSpace(in.Mode) == "" {
		return ServiceAlertsOutput{}, fmt.Errorf("請指定 mode（%s）", strings.Join(AlertModes, "、"))
	}
	s, err := resolveAlertScope(in)
	if err != nil {
		return ServiceAlertsOutput{}, err
	}
	var notes []string
	withNews := in.IncludeNews && newsAvailable(s)
	if in.IncludeNews && !withNews {
		notes = append(notes, fmt.Sprintf("TDX 沒有%s的最新消息", s.label()))
	}
	keys := []string{alertsKey(s)}
	if withNews {
		keys = append(keys, newsKey(s))
	}
	if err := c.require(ctx, "請不要加 include_news", keys...); err != nil {
		return ServiceAlertsOutput{}, err
	}
	list, err := c.alerts(ctx, s)
	if err != nil {
		return ServiceAlertsOutput{}, err
	}

	now := c.now()
	out := ServiceAlertsOutput{RetrievedAt: c.retrievedAt(), UpdatedAt: list.UpdatedAt, Scope: s.label()}
	// The overall status only counts alerts in effect now; upcoming ones
	// (e.g. road closures announced for New Year's Eve) are listed after.
	worst, expired, active, later := statusUnknown, 0, 0, 0
	var items []alertItem
	for _, it := range list.Items {
		if ended(it.End, now) {
			expired++
			continue
		}
		up := upcoming(it.Start, now)
		if !up {
			worst = max(worst, it.Status)
		}
		// "全線營運正常" entries only report the status.
		if it.Status == statusNormal && it.Effect == "" && len(it.Affected) == 0 {
			continue
		}
		if up {
			later++
		} else {
			active++
		}
		items = append(items, it)
	}
	isUp := func(it alertItem) bool { return upcoming(it.Start, now) }
	slices.SortStableFunc(items, func(a, b alertItem) int {
		if ua, ub := isUp(a), isUp(b); ua != ub {
			if ua {
				return 1
			}
			return -1
		}
		if a.Status != b.Status {
			return cmp.Compare(b.Status, a.Status)
		}
		if isUp(a) {
			return cmp.Compare(a.Start, b.Start)
		}
		return cmp.Compare(cmp.Or(b.Published, b.Start), cmp.Or(a.Published, a.Start))
	})
	switch {
	case worst == statusUnknown && active == 0:
		out.Status = "沒有進行中的通阻"
	case worst == statusUnknown || worst == statusNormal && active > 0:
		out.Status = "有通阻公告"
	default:
		out.Status = worst.label()
	}
	if later > 0 {
		notes = append(notes, fmt.Sprintf("另有 %d 則尚未生效的通阻（upcoming: true），排在進行中的通阻之後", later))
	}
	limit := clampLimit(in.Limit, 10, 30)
	for _, it := range items {
		out.Alerts = append(out.Alerts, ServiceAlert{
			Title: it.Title, Description: truncateRunes(strings.TrimSpace(it.Description), alertDescRunes),
			Status: it.Status.label(), Level: it.Level, Effect: it.Effect, Cause: it.Cause, Direction: it.Direction,
			Affected: it.Affected, Upcoming: isUp(it), Start: it.Start, End: it.End, Published: it.Published, URL: it.URL,
		})
	}
	if len(out.Alerts) > limit {
		out.Alerts = out.Alerts[:limit]
		out.Truncated = true
		notes = append(notes, fmt.Sprintf("共 %d 則通阻，只列出前 %d 則", len(items), limit))
	}
	if out.Alerts == nil {
		out.Alerts = []ServiceAlert{}
	}
	out.Count = len(out.Alerts)
	if expired > 0 {
		notes = append(notes, fmt.Sprintf("已略過 %d 則已結束的通阻", expired))
	}

	if withNews {
		news, err := c.news(ctx, s)
		if err != nil {
			var be *BudgetError
			if errors.As(err, &be) {
				notes = append(notes, "超過這次呼叫的額度，沒有查最新消息")
			} else {
				notes = append(notes, "無法取得最新消息："+err.Error())
			}
		}
		news = slices.DeleteFunc(slices.Clone(news), func(n newsItem) bool { return ended(n.End, now) })
		slices.SortStableFunc(news, func(a, b newsItem) int { return cmp.Compare(b.Published, a.Published) })
		for _, n := range news[:min(len(news), newsLimit)] {
			out.News = append(out.News, ServiceNews{Title: n.Title, Summary: truncateRunes(strings.TrimSpace(n.Description), newsDescRunes), Published: n.Published, End: n.End, URL: n.URL})
		}
	}
	out.Notes = notes
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Alerts) }, func(n int) { out.Alerts = out.Alerts[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
