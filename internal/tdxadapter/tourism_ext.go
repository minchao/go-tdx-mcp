package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	tourism "github.com/minchao/go-tdx/tourism/opendata/v2"
)

const tourismDetailRunes = 800

// TourismDetailInput is the input of tdx_get_tourism_detail.
type TourismDetailInput struct {
	Category string `json:"category" jsonschema:"attraction, restaurant, hotel or event"`
	ID       string `json:"id" jsonschema:"ID from tdx_search_tourism or tdx_find_nearby, e.g. Attraction_376420000A_000313"`
	Include  string `json:"include,omitempty" jsonschema:"Optional structured data: service_time (attraction, restaurant) or fee (attraction); one more request"`
}

// TourismPeriod is one structured opening period.
type TourismPeriod struct {
	Name  string   `json:"name,omitempty"`
	Days  []string `json:"days,omitempty"`
	Start string   `json:"start,omitempty"`
	End   string   `json:"end,omitempty"`
	Note  string   `json:"note,omitempty"`
}

// TourismFee is one admission fee.
type TourismFee struct {
	Name  string `json:"name,omitempty"`
	Price *int   `json:"price,omitempty"`
	Note  string `json:"note,omitempty"`
}

// TourismDetailOutput is the output of tdx_get_tourism_detail.
type TourismDetailOutput struct {
	RetrievedAt  string          `json:"retrieved_at"`
	Category     string          `json:"category"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	City         string          `json:"city,omitempty"`
	Town         string          `json:"town,omitempty"`
	Address      string          `json:"address,omitempty"`
	Description  string          `json:"description,omitempty"`
	ServiceTime  string          `json:"service_time,omitempty"`
	Fee          string          `json:"fee,omitempty"`
	Traffic      string          `json:"traffic,omitempty"`
	Parking      string          `json:"parking,omitempty"`
	Phone        string          `json:"phone,omitempty"`
	Website      string          `json:"website,omitempty"`
	VisitMinutes int             `json:"visit_minutes,omitempty"`
	Start        string          `json:"start,omitempty"`
	End          string          `json:"end,omitempty"`
	PriceFrom    int             `json:"price_from,omitempty"`
	PriceTo      int             `json:"price_to,omitempty"`
	Stars        int             `json:"stars,omitempty"`
	CheckIn      string          `json:"check_in,omitempty"`
	CheckOut     string          `json:"check_out,omitempty"`
	Lat          float64         `json:"lat,omitempty"`
	Lon          float64         `json:"lon,omitempty"`
	ServiceTimes []TourismPeriod `json:"service_times,omitempty"`
	Fees         []TourismFee    `json:"fees,omitempty"`
	Notes        []string        `json:"notes,omitempty"`
}

// TourismIncludes lists the include values of tdx_get_tourism_detail.
var TourismIncludes = []string{"service_time", "fee"}

func tourismDetailKey(category, id string) string { return cacheKey("tourism.detail", category, id) }
func tourismExtraKey(category, id, include string) string {
	return cacheKey("tourism."+include, category, id)
}

func clean(s *string) string { return strings.Join(strings.Fields(deref(s)), " ") }

// notFound turns TDX's 404 for an unknown ID into a nil result.
func notFound(resp *http.Response) bool { return resp != nil && resp.StatusCode == http.StatusNotFound }

func (c *Client) tourismDetail(ctx context.Context, category, id string) (*TourismDetailOutput, error) {
	return cachedFetch(ctx, c, tourismDetailKey(category, id), ttlTourism, func(ctx context.Context) (*TourismDetailOutput, error) {
		o := &TourismDetailOutput{Category: category, ID: id}
		addr := func(a *tourism.PostalAddressType) { o.City, o.Town, o.Address = addressOf(a) }
		switch category {
		case tourismAttraction:
			resp, err := c.tourism.Tourism0102WithResponse(ctx, id, &tourism.Tourism0102Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			r := resp.JSON200
			o.Name, o.Description, o.ServiceTime, o.Fee = deref(r.AttractionName), clean(r.Description), clean(r.ServiceTimeInfo), clean(r.FeeInfo)
			o.Traffic, o.Parking, o.Phone, o.Website = clean(r.TrafficInfo), clean(r.ParkingInfo), phoneOf(r.Telephones), deref(r.WebsiteUrl)
			o.VisitMinutes, o.Lat, o.Lon = int(deref(r.VisitDuration)), deref(r.PositionLat), deref(r.PositionLon)
			addr(r.PostalAddress)
		case tourismRestaurant:
			resp, err := c.tourism.Tourism0202WithResponse(ctx, id, &tourism.Tourism0202Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			r := resp.JSON200
			o.Name, o.Description, o.ServiceTime = deref(r.RestaurantName), clean(r.Description), clean(r.ServiceTimeInfo)
			o.Traffic, o.Parking, o.Phone, o.Website = clean(r.TrafficInfo), clean(r.ParkingInfo), phoneOf(r.Telephones), deref(r.WebsiteUrl)
			o.Lat, o.Lon = deref(r.PositionLat), deref(r.PositionLon)
			addr(r.PostalAddress)
		case tourismHotel:
			resp, err := c.tourism.Tourism0302WithResponse(ctx, id, &tourism.Tourism0302Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			r := resp.JSON200
			o.Name, o.Description, o.ServiceTime = deref(r.HotelName), clean(r.Description), clean(r.ServiceTimeInfo)
			o.Traffic, o.Parking, o.Phone, o.Website = clean(r.TrafficInfo), clean(r.ParkingInfo), phoneOf(r.Telephones), deref(r.WebsiteUrl)
			o.PriceFrom, o.PriceTo, o.Stars = int(deref(r.LowestPrice)), int(deref(r.CeilingPrice)), int(deref(r.HotelStars))
			if ct := deref(r.CheckTimes); len(ct) > 0 {
				o.CheckIn, o.CheckOut = deref(ct[0].CheckInTime), deref(ct[0].CheckOutTime)
			}
			o.Lat, o.Lon = deref(r.PositionLat), deref(r.PositionLon)
			addr(r.PostalAddress)
		case tourismEvent:
			resp, err := c.tourism.Tourism0702WithResponse(ctx, id, &tourism.Tourism0702Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			r := resp.JSON200
			o.Name, o.Description, o.Fee = deref(r.EventName), clean(r.Description), clean(r.FeeInfo)
			o.Traffic, o.Parking, o.Phone, o.Website = clean(r.TrafficInfo), clean(r.ParkingInfo), phoneOf(r.Telephones), deref(r.WebsiteUrl)
			o.Start, o.End = normTimePtr(r.StartDateTime), normTimePtr(r.EndDateTime)
			o.Lat, o.Lon = deref(r.PositionLat), deref(r.PositionLon)
			addr(r.PostalAddress)
		}
		return o, nil
	})
}

type tourismExtra struct {
	Periods []TourismPeriod
	Fees    []TourismFee
}

func toPeriods(ts *[]tourism.TimePeriodType) []TourismPeriod {
	var out []TourismPeriod
	for _, t := range deref(ts) {
		out = append(out, TourismPeriod{Name: deref(t.Name), Days: deref(t.ServiceDays), Start: deref(t.StartTime), End: deref(t.EndTime), Note: clean(t.Description)})
	}
	return out
}

// tourismExtra fetches the structured opening times or fees; nil when TDX
// has none for the ID (HTTP 404).
func (c *Client) tourismExtra(ctx context.Context, category, id, include string) (*tourismExtra, error) {
	return cachedFetch(ctx, c, tourismExtraKey(category, id, include), ttlTourism, func(ctx context.Context) (*tourismExtra, error) {
		switch {
		case include == "fee":
			resp, err := c.tourism.Tourism0106WithResponse(ctx, id, &tourism.Tourism0106Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			x := &tourismExtra{}
			for _, f := range deref(resp.JSON200.Fees) {
				fee := TourismFee{Name: deref(f.Name), Note: clean(f.Description)}
				if f.Price != nil {
					p := int(*f.Price)
					fee.Price = &p
				}
				x.Fees = append(x.Fees, fee)
			}
			return x, nil
		case category == tourismAttraction:
			resp, err := c.tourism.Tourism0104WithResponse(ctx, id, &tourism.Tourism0104Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			return &tourismExtra{Periods: toPeriods(resp.JSON200.ServiceTimes)}, nil
		default:
			resp, err := c.tourism.Tourism0204WithResponse(ctx, id, &tourism.Tourism0204Params{})
			if err == nil && notFound(resp.HTTPResponse) {
				return nil, nil
			}
			if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
				return nil, err
			}
			return &tourismExtra{Periods: toPeriods(resp.JSON200.ServiceTimes)}, nil
		}
	})
}

// TourismDetail implements tdx_get_tourism_detail.
func (c *Client) TourismDetail(ctx context.Context, in TourismDetailInput) (TourismDetailOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return TourismDetailOutput{}, err
	}
	category := strings.ToLower(strings.TrimSpace(in.Category))
	if !slices.Contains(TourismCategories, category) {
		return TourismDetailOutput{}, fmt.Errorf("category 必須是 %s", strings.Join(TourismCategories, "、"))
	}
	id := strings.TrimSpace(in.ID)
	if !validID(id) || strings.ContainsAny(id, "/?#") {
		return TourismDetailOutput{}, errors.New("id 格式不對：請用 tdx_search_tourism 回傳的 id")
	}
	include := strings.ToLower(strings.TrimSpace(in.Include))
	switch {
	case include == "":
	case include == "service_time" && (category == tourismAttraction || category == tourismRestaurant):
	case include == "fee" && category == tourismAttraction:
	default:
		return TourismDetailOutput{}, errors.New("include 可用 service_time（景點、餐飲）或 fee（景點）")
	}
	keys := []string{tourismDetailKey(category, id)}
	if include != "" {
		keys = append(keys, tourismExtraKey(category, id, include))
	}
	if err := c.require(ctx, "", keys...); err != nil {
		return TourismDetailOutput{}, err
	}
	d, err := c.tourismDetail(ctx, category, id)
	if err != nil {
		return TourismDetailOutput{}, err
	}
	if d == nil {
		return TourismDetailOutput{}, fmt.Errorf("找不到 %s「%s」：id 要和 category 相符，可先用 tdx_search_tourism 查詢", category, id)
	}
	out := *d
	out.RetrievedAt = c.retrievedAt()
	out.Description = truncateRunes(out.Description, tourismDetailRunes)
	out.Notes = nil
	if include != "" {
		x, err := c.tourismExtra(ctx, category, id, include)
		switch {
		case err != nil:
			out.Notes = append(out.Notes, "結構化資料查詢失敗："+err.Error())
		case x == nil || len(x.Periods)+len(x.Fees) == 0:
			what, text := "營業時間", out.ServiceTime
			if include == "fee" {
				what, text = "收費", out.Fee
			}
			if text != "" {
				out.Notes = append(out.Notes, "TDX 沒有這筆的結構化"+what+"資料；請參考 "+include+" 欄位的文字說明")
			} else {
				out.Notes = append(out.Notes, "TDX 沒有這筆的"+what+"資料，請查詢官方網站")
			}
		default:
			out.ServiceTimes, out.Fees = x.Periods, x.Fees
		}
	}
	return out, nil
}
