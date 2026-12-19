package tdxadapter

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	tourism "github.com/minchao/go-tdx/tourism/opendata/v2"
)

// Place types of tdx_find_nearby.
const (
	placeBusStop      = "bus_stop"
	placeInterCity    = "intercity_bus_stop"
	placeMetroStation = "metro_station"
	placeTRAStation   = "tra_station"
	placeTHSRStation  = "thsr_station"
	placeBikeStation  = "bike_station"
	placeAttraction   = "attraction"
	placeRestaurant   = "restaurant"
	placeHotel        = "hotel"
	placeEvent        = "event"
)

// NearbyTypes lists the place types of tdx_find_nearby.
var NearbyTypes = []string{
	placeBusStop, placeInterCity, placeMetroStation, placeTRAStation, placeTHSRStation, placeBikeStation,
	placeAttraction, placeRestaurant, placeHotel, placeEvent,
}

// nearbyTransport are the types returned when none is given.
var nearbyTransport = []string{placeBusStop, placeInterCity, placeMetroStation, placeTRAStation, placeTHSRStation, placeBikeStation}

type nearbyPlace struct {
	Type     string
	Name, ID string
	Lat, Lon float64
}

// nearbyPlaces calls Tourism/Nearby, which returns transport stations and
// tourism places around a point in one request.
func (c *Client) nearbyPlaces(ctx context.Context, lat, lon float64, radius int) ([]nearbyPlace, error) {
	key := cacheKey("nearby", fmt.Sprintf("%.5f,%.5f", lat, lon), radius)
	return cachedFetch(ctx, c, key, ttlRealtime*10, func(ctx context.Context) ([]nearbyPlace, error) {
		resp, err := c.tourism.Tourism0001WithResponse(ctx, &tourism.Tourism0001Params{X: lon, Y: lat, Distance: int32(radius)})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		d := resp.JSON200
		var out []nearbyPlace
		add := func(typ string, name, id *string, la, lo *float64) {
			if name == nil || la == nil || lo == nil || strings.TrimSpace(*name) == "" {
				return
			}
			out = append(out, nearbyPlace{Type: typ, Name: strings.TrimSpace(*name), ID: deref(id), Lat: *la, Lon: *lo})
		}
		for _, s := range deref(d.RelatedBusStops) {
			add(placeBusStop, s.StopName, s.StopUID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedInterCityBusStops) {
			add(placeInterCity, s.StopName, s.StopUID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedMetroStations) {
			add(placeMetroStation, s.StationName, s.StationUID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedTraRailStations) {
			add(placeTRAStation, s.StationName, s.StationID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedThsrRailStations) {
			add(placeTHSRStation, s.StationName, s.StationID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedBikeStations) {
			add(placeBikeStation, s.StationName, s.StationUID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedAttractions) {
			add(placeAttraction, s.AttractionName, s.AttractionID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedRestaurants) {
			add(placeRestaurant, s.RestaurantName, s.RestaurantID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedHotels) {
			add(placeHotel, s.HotelName, s.HotelID, s.PositionLat, s.PositionLon)
		}
		for _, s := range deref(d.RelatedEvents) {
			add(placeEvent, s.EventName, s.EventID, s.PositionLat, s.PositionLon)
		}
		return out, nil
	})
}

// --- tdx_find_nearby ---

// FindNearbyInput is the input of tdx_find_nearby.
type FindNearbyInput struct {
	Lat     *float64 `json:"lat" jsonschema:"Latitude (WGS84), e.g. 25.0478"`
	Lon     *float64 `json:"lon" jsonschema:"Longitude (WGS84), e.g. 121.5170"`
	RadiusM int      `json:"radius_m,omitempty" jsonschema:"Search radius in meters (default 300, max 1000)"`
	Types   []string `json:"types,omitempty" jsonschema:"Place types to include; omit for all transport types (no tourism places)"`
	Limit   int      `json:"limit,omitempty" jsonschema:"Maximum places (default 20, max 50)"`
}

// NearbyPlace is one place in the output.
type NearbyPlace struct {
	Type      string  `json:"type"`
	Name      string  `json:"name"`
	ID        string  `json:"id,omitempty"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	DistanceM int     `json:"distance_m"`
	// Merged counts the records at this spot merged into this one: Taipei
	// lists a bus stop once per route.
	Merged int `json:"merged,omitempty"`
}

// mergeRadiusM is how close same-named places of a type must be to merge.
const mergeRadiusM = 30

// FindNearbyOutput is the output of tdx_find_nearby.
type FindNearbyOutput struct {
	RetrievedAt string         `json:"retrieved_at"`
	RadiusM     int            `json:"radius_m"`
	Count       int            `json:"count"`
	Places      []NearbyPlace  `json:"places"`
	TypeCounts  map[string]int `json:"type_counts,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
	Notes       []string       `json:"notes,omitempty"`
}

// FindNearby implements tdx_find_nearby.
func (c *Client) FindNearby(ctx context.Context, in FindNearbyInput) (FindNearbyOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return FindNearbyOutput{}, err
	}
	if in.Lat == nil || in.Lon == nil {
		return FindNearbyOutput{}, errors.New("請指定 lat 與 lon")
	}
	lat, lon := *in.Lat, *in.Lon
	if !inTaiwan(lat, lon) {
		return FindNearbyOutput{}, fmt.Errorf("座標 (%g, %g) 不在臺灣範圍內；請確認 lat 是緯度、lon 是經度", lat, lon)
	}
	types := nearbyTransport
	if len(in.Types) > 0 {
		types = nil
		for _, t := range in.Types {
			t = strings.ToLower(strings.TrimSpace(t))
			if !slices.Contains(NearbyTypes, t) {
				return FindNearbyOutput{}, fmt.Errorf("types 必須是 %s", strings.Join(NearbyTypes, "、"))
			}
			if !slices.Contains(types, t) {
				types = append(types, t)
			}
		}
	}
	radius := clampLimit(in.RadiusM, 300, 1000)
	if err := c.require(ctx, "", cacheKey("nearby", fmt.Sprintf("%.5f,%.5f", lat, lon), radius)); err != nil {
		return FindNearbyOutput{}, err
	}
	places, err := c.nearbyPlaces(ctx, lat, lon, radius)
	if err != nil {
		return FindNearbyOutput{}, err
	}

	out := FindNearbyOutput{RetrievedAt: c.retrievedAt(), RadiusM: radius, Places: []NearbyPlace{}, TypeCounts: map[string]int{}}
	var found []NearbyPlace
	for _, p := range places {
		if !slices.Contains(types, p.Type) {
			continue
		}
		if d := distanceM(lat, lon, p.Lat, p.Lon); d <= radius {
			found = append(found, NearbyPlace{Type: p.Type, Name: p.Name, ID: p.ID, Lat: p.Lat, Lon: p.Lon, DistanceM: d})
		}
	}
	slices.SortStableFunc(found, func(a, b NearbyPlace) int { return cmp.Compare(a.DistanceM, b.DistanceM) })
	merged := false
	for _, p := range found {
		i := slices.IndexFunc(out.Places, func(q NearbyPlace) bool {
			return q.Type == p.Type && q.Name == p.Name && distanceM(q.Lat, q.Lon, p.Lat, p.Lon) <= mergeRadiusM
		})
		if i >= 0 {
			out.Places[i].Merged = max(out.Places[i].Merged, 1) + 1
			merged = true
			continue
		}
		out.Places = append(out.Places, p)
		out.TypeCounts[p.Type]++
	}
	if merged {
		out.Notes = append(out.Notes, "同一位置的同名地點已合併（merged 是合併的筆數，例如每條路線各有一筆的公車站牌）")
	}
	limit := clampLimit(in.Limit, 20, 50)
	if len(out.Places) > limit {
		out.Places = out.Places[:limit]
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("只列出最近的 %d 個；type_counts 是範圍內各類型的總數，可用 types 只看特定類型", limit))
	}
	out.Count = len(out.Places)
	if out.Count == 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("半徑 %d 公尺內沒有符合的地點，可加大 radius_m（最多 1000）", radius))
	}
	if slices.Contains(types, placeBikeStation) && out.TypeCounts[placeBikeStation] > 0 {
		out.Notes = append(out.Notes, "自行車站不含即時車位；請用 tdx_get_bike_availability 以同樣的座標查詢")
	}
	if slices.Contains(types, placeBusStop) && out.TypeCounts[placeBusStop] > 0 {
		out.Notes = append(out.Notes, "同名站牌通常是不同方向的兩個站位")
	}
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Places) }, func(n int) { out.Places = out.Places[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}
