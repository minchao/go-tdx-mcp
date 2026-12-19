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

	tourism "github.com/minchao/go-tdx/tourism/opendata/v2"
)

// Tourism categories of tdx_search_tourism.
const (
	tourismAttraction = "attraction"
	tourismRestaurant = "restaurant"
	tourismHotel      = "hotel"
	tourismEvent      = "event"

	ttlTourism = 24 * time.Hour
	// eventRows is how many events are fetched, latest end first: the API
	// cannot compare dates in $filter, so ended events are dropped here.
	eventRows = 100
)

// TourismCategories lists the categories of tdx_search_tourism.
var TourismCategories = []string{tourismAttraction, tourismRestaurant, tourismHotel, tourismEvent}

type tourismPlace struct {
	ID, Name             string
	City, Town, Address  string
	Description, Phone   string
	ServiceTime, Website string
	Lat, Lon             float64
	Start, End           string // events, RFC 3339
	LowestPrice          int    // hotels
	CeilingPrice         int
}

func addressOf(a *tourism.PostalAddressType) (city, town, street string) {
	if a == nil {
		return "", "", ""
	}
	return deref(a.City), deref(a.Town), deref(a.StreetAddress)
}

func phoneOf(ts *[]tourism.TelephoneType) string {
	for _, t := range deref(ts) {
		if tel := strings.TrimSpace(deref(t.Tel)); tel != "" {
			return tel
		}
	}
	return ""
}

// tourismFilter builds the $filter: the name contains the keyword (both
// 台 and 臺 forms) and the postal city is the city's Chinese name, which
// the tourism API uses instead of the transport city codes.
func tourismFilter(nameField, keyword, city string) string {
	var parts []string
	if k := strings.TrimSpace(keyword); k != "" {
		forms := []string{k}
		for _, alt := range []string{strings.ReplaceAll(k, "台", "臺"), strings.ReplaceAll(k, "臺", "台")} {
			if !slices.Contains(forms, alt) {
				forms = append(forms, alt)
			}
		}
		var or []string
		for _, f := range forms {
			or = append(or, fmt.Sprintf("contains(%s,%s)", nameField, odataString(f)))
		}
		if len(or) == 1 {
			parts = append(parts, or[0])
		} else {
			parts = append(parts, "("+strings.Join(or, " or ")+")")
		}
	}
	if city != "" {
		parts = append(parts, "PostalAddress/City eq "+odataString(city))
	}
	return strings.Join(parts, " and ")
}

func tourismKey(category, city, keyword string, top int) string {
	return cacheKey("tourism", category, city, normName(keyword), top)
}

func (c *Client) tourismSearch(ctx context.Context, category, city, keyword string, top int) ([]tourismPlace, error) {
	return cachedFetch(ctx, c, tourismKey(category, city, keyword, top), ttlTourism, func(ctx context.Context) ([]tourismPlace, error) {
		var filter *string
		set := func(field string) {
			if f := tourismFilter(field, keyword, city); f != "" {
				filter = &f
			}
		}
		var out []tourismPlace
		switch category {
		case tourismAttraction:
			set("AttractionName")
			resp, err := c.tourism.Tourism0101WithResponse(ctx, &tourism.Tourism0101Params{Filter: filter, Top: &top})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range deref(resp.JSON200.Value) {
				ci, to, ad := addressOf(r.PostalAddress)
				out = append(out, tourismPlace{
					ID: deref(r.AttractionID), Name: deref(r.AttractionName), City: ci, Town: to, Address: ad,
					Description: deref(r.Description), Phone: phoneOf(r.Telephones), ServiceTime: deref(r.ServiceTimeInfo),
					Website: deref(r.WebsiteUrl), Lat: deref(r.PositionLat), Lon: deref(r.PositionLon),
				})
			}
		case tourismRestaurant:
			set("RestaurantName")
			resp, err := c.tourism.Tourism0201WithResponse(ctx, &tourism.Tourism0201Params{Filter: filter, Top: &top})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range deref(resp.JSON200.Value) {
				ci, to, ad := addressOf(r.PostalAddress)
				out = append(out, tourismPlace{
					ID: deref(r.RestaurantID), Name: deref(r.RestaurantName), City: ci, Town: to, Address: ad,
					Description: deref(r.Description), Phone: phoneOf(r.Telephones), ServiceTime: deref(r.ServiceTimeInfo),
					Website: deref(r.WebsiteUrl), Lat: deref(r.PositionLat), Lon: deref(r.PositionLon),
				})
			}
		case tourismHotel:
			set("HotelName")
			resp, err := c.tourism.Tourism0301WithResponse(ctx, &tourism.Tourism0301Params{Filter: filter, Top: &top})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range deref(resp.JSON200.Value) {
				ci, to, ad := addressOf(r.PostalAddress)
				out = append(out, tourismPlace{
					ID: deref(r.HotelID), Name: deref(r.HotelName), City: ci, Town: to, Address: ad,
					Description: deref(r.Description), Phone: phoneOf(r.Telephones), Website: deref(r.WebsiteUrl),
					Lat: deref(r.PositionLat), Lon: deref(r.PositionLon),
					LowestPrice: int(deref(r.LowestPrice)), CeilingPrice: int(deref(r.CeilingPrice)),
				})
			}
		case tourismEvent:
			set("EventName")
			order := "EndDateTime desc"
			resp, err := c.tourism.Tourism0701WithResponse(ctx, &tourism.Tourism0701Params{Filter: filter, Top: &top, Orderby: &order})
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			for _, r := range deref(resp.JSON200.Value) {
				ci, to, ad := addressOf(r.PostalAddress)
				out = append(out, tourismPlace{
					ID: deref(r.EventID), Name: deref(r.EventName), City: ci, Town: to, Address: ad,
					Description: deref(r.Description), Phone: phoneOf(r.Telephones), Website: deref(r.WebsiteUrl),
					Lat: deref(r.PositionLat), Lon: deref(r.PositionLon),
					Start: normTimePtr(r.StartDateTime), End: normTimePtr(r.EndDateTime),
				})
			}
		}
		return out, nil
	})
}

// --- tdx_search_tourism ---

// SearchTourismInput is the input of tdx_search_tourism.
type SearchTourismInput struct {
	Category string `json:"category" jsonschema:"attraction (景點), restaurant (餐飲), hotel (旅宿) or event (活動)"`
	City     string `json:"city,omitempty" jsonschema:"City or county, e.g. 臺南市, Hualien"`
	Keyword  string `json:"keyword,omitempty" jsonschema:"Words in the name, e.g. 博物館, 夜市"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Maximum results (default 10, max 30)"`
}

// TourismPlace is one result.
type TourismPlace struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	City        string  `json:"city,omitempty"`
	Town        string  `json:"town,omitempty"`
	Address     string  `json:"address,omitempty"`
	Summary     string  `json:"summary,omitempty"`
	ServiceTime string  `json:"service_time,omitempty"`
	Phone       string  `json:"phone,omitempty"`
	Website     string  `json:"website,omitempty"`
	Start       string  `json:"start,omitempty"`
	End         string  `json:"end,omitempty"`
	PriceFrom   int     `json:"price_from,omitempty"`
	PriceTo     int     `json:"price_to,omitempty"`
	Lat         float64 `json:"lat,omitempty"`
	Lon         float64 `json:"lon,omitempty"`
}

// SearchTourismOutput is the output of tdx_search_tourism.
type SearchTourismOutput struct {
	RetrievedAt string         `json:"retrieved_at"`
	Category    string         `json:"category"`
	Count       int            `json:"count"`
	Places      []TourismPlace `json:"places"`
	Truncated   bool           `json:"truncated,omitempty"`
	Notes       []string       `json:"notes,omitempty"`
}

const (
	tourismSummaryRunes = 120
	serviceTimeRunes    = 80
)

// SearchTourism implements tdx_search_tourism.
func (c *Client) SearchTourism(ctx context.Context, in SearchTourismInput) (SearchTourismOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return SearchTourismOutput{}, err
	}
	category := strings.ToLower(strings.TrimSpace(in.Category))
	if !slices.Contains(TourismCategories, category) {
		return SearchTourismOutput{}, fmt.Errorf("category 必須是 %s", strings.Join(TourismCategories, "、"))
	}
	keyword := strings.TrimSpace(in.Keyword)
	if len([]rune(keyword)) > 30 {
		return SearchTourismOutput{}, errors.New("keyword 最多 30 個字")
	}
	var city string
	if strings.TrimSpace(in.City) != "" {
		ci, err := ResolveCity(in.City)
		if err != nil {
			return SearchTourismOutput{}, err
		}
		city = ci.Name
	}
	if city == "" && keyword == "" {
		return SearchTourismOutput{}, errors.New("請指定 city 或 keyword，全臺的資料太多")
	}
	limit := clampLimit(in.Limit, 10, 30)
	// One more row than asked shows whether there are more.
	top := limit + 1
	if category == tourismEvent {
		top = eventRows
	}
	if err := c.require(ctx, "", tourismKey(category, city, keyword, top)); err != nil {
		return SearchTourismOutput{}, err
	}
	places, err := c.tourismSearch(ctx, category, city, keyword, top)
	if err != nil {
		return SearchTourismOutput{}, err
	}

	out := SearchTourismOutput{RetrievedAt: c.retrievedAt(), Category: category, Places: []TourismPlace{}}
	if category == tourismEvent {
		now := c.now()
		before := len(places)
		places = slices.DeleteFunc(slices.Clone(places), func(p tourismPlace) bool { return ended(p.End, now) })
		// Soonest first: running events, then by start.
		slices.SortStableFunc(places, func(a, b tourismPlace) int { return cmp.Compare(a.Start, b.Start) })
		if before == eventRows && len(places) > 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("只檢查結束日最晚的 %d 個活動", eventRows))
		}
		out.Notes = append(out.Notes, "已略過已結束的活動")
	}
	if len(places) > limit {
		places = places[:limit]
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("只列出 %d 筆；可加 keyword 縮小範圍", limit))
	}
	for _, p := range places {
		out.Places = append(out.Places, TourismPlace{
			ID: p.ID, Name: p.Name, City: p.City, Town: p.Town, Address: p.Address,
			Summary:     truncateRunes(strings.Join(strings.Fields(p.Description), " "), tourismSummaryRunes),
			ServiceTime: truncateRunes(strings.Join(strings.Fields(p.ServiceTime), " "), serviceTimeRunes),
			Phone:       p.Phone, Website: p.Website, Start: p.Start, End: p.End,
			PriceFrom: p.LowestPrice, PriceTo: p.CeilingPrice, Lat: p.Lat, Lon: p.Lon,
		})
	}
	out.Count = len(out.Places)
	if out.Count == 0 {
		out.Notes = append(out.Notes, "找不到符合的資料；keyword 只比對名稱，可換個關鍵字或只用 city 查詢")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Places) }, func(n int) { out.Places = out.Places[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
