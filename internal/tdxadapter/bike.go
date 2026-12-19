package tdxadapter

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	advbike "github.com/minchao/go-tdx/advanced/bike/v2"
	bikev2 "github.com/minchao/go-tdx/basic/bike/v2"
)

// bikeCities are the cities the bike v2 Station and Availability
// endpoints accept.
var bikeCities = []string{"ChanghuaCounty", "Chiayi", "ChiayiCounty", "Hsinchu", "HsinchuCounty", "HualienCounty", "Kaohsiung", "MiaoliCounty", "NewTaipei", "PingtungCounty", "Taichung", "Tainan", "Taipei", "TaitungCounty", "Taoyuan", "YunlinCounty"}

type bikeStation struct {
	UID            string
	NameZh, NameEn string
	Lat, Lon       float64
	Capacity       int
	ServiceType    int
}

type bikeAvail struct {
	Rent, Return      int
	General, Electric *int
	Status            int
	UpdatedAt         string
}

func convertBikeStations(rows []bikev2.PTXServiceDTOBikeSpecificationV2BikeStation) []bikeStation {
	out := make([]bikeStation, 0, len(rows))
	for _, s := range rows {
		bs := bikeStation{UID: deref(s.StationUID), Capacity: int(deref(s.BikesCapacity)), ServiceType: int(deref(s.ServiceType))}
		if s.StationName != nil {
			bs.NameZh, bs.NameEn = s.StationName.ZhTw, deref(s.StationName.En)
		}
		if s.StationPosition != nil {
			bs.Lat, bs.Lon = deref(s.StationPosition.PositionLat), deref(s.StationPosition.PositionLon)
		}
		out = append(out, bs)
	}
	return out
}

func convertBikeAvail(rows []bikev2.PTXServiceDTOBikeSpecificationV2BikeAvailability) map[string]bikeAvail {
	out := make(map[string]bikeAvail, len(rows))
	for _, a := range rows {
		ba := bikeAvail{
			Rent: int(deref(a.AvailableRentBikes)), Return: int(deref(a.AvailableReturnBikes)),
			Status:    int(deref(a.ServiceStatus)),
			UpdatedAt: normTimePtr(a.SrcUpdateTime),
		}
		if d := a.AvailableRentBikesDetail; d != nil {
			if d.GeneralBikes != nil {
				v := int(*d.GeneralBikes)
				ba.General = &v
			}
			if d.ElectricBikes != nil {
				v := int(*d.ElectricBikes)
				ba.Electric = &v
			}
		}
		out[deref(a.StationUID)] = ba
	}
	return out
}

func bikeStationsKey(city string) string { return cacheKey("bike.stations", city) }
func bikeAvailKey(city string) string    { return cacheKey("bike.availability", city) }

func (c *Client) bikeStations(ctx context.Context, city string) ([]bikeStation, error) {
	return cachedFetch(ctx, c, bikeStationsKey(city), ttlReference, func(ctx context.Context) ([]bikeStation, error) {
		resp, err := c.bike.BikeApiStation2180WithResponse(ctx, bikev2.BikeApiStation2180ParamsCity(city), &bikev2.BikeApiStation2180Params{Format: bikev2.BikeApiStation2180ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		return convertBikeStations(*resp.JSON200), nil
	})
}

func (c *Client) bikeAvailability(ctx context.Context, city string) (map[string]bikeAvail, error) {
	return cachedFetch(ctx, c, bikeAvailKey(city), ttlRealtime, func(ctx context.Context) (map[string]bikeAvail, error) {
		resp, err := c.bike.BikeApiAvailability2181WithResponse(ctx, bikev2.BikeApiAvailability2181ParamsCity(city), &bikev2.BikeApiAvailability2181Params{Format: bikev2.BikeApiAvailability2181ParamsFormatJSON})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		return convertBikeAvail(*resp.JSON200), nil
	})
}

func nearbyFilter(lat, lon float64, radius int) string {
	return fmt.Sprintf("nearby(%.6f, %.6f, %d)", lat, lon, radius)
}

func (c *Client) bikeNearby(ctx context.Context, lat, lon float64, radius int) ([]bikeStation, map[string]bikeAvail, error) {
	f := nearbyFilter(lat, lon, radius)
	stations, err := cachedFetch(ctx, c, cacheKey("bike.stations.nearby", f), ttlRealtime, func(ctx context.Context) ([]bikeStation, error) {
		resp, err := c.bikeNear.BikeApiStationAllCityNearBy2870WithResponse(ctx, &advbike.BikeApiStationAllCityNearBy2870Params{Format: advbike.BikeApiStationAllCityNearBy2870ParamsFormatJSON, SpatialFilter: f})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		rows := make([]bikev2.PTXServiceDTOBikeSpecificationV2BikeStation, 0, len(*resp.JSON200))
		for _, s := range *resp.JSON200 {
			rows = append(rows, bikev2.PTXServiceDTOBikeSpecificationV2BikeStation{
				StationUID: s.StationUID, BikesCapacity: s.BikesCapacity, ServiceType: s.ServiceType,
				StationName:     (*bikev2.PTXServiceDTOSharedSpecificationV2BaseNameType)(s.StationName),
				StationPosition: (*bikev2.PTXServiceDTOSharedSpecificationV2BasePointType)(s.StationPosition),
			})
		}
		return convertBikeStations(rows), nil
	})
	if err != nil {
		return nil, nil, err
	}
	avail, err := cachedFetch(ctx, c, cacheKey("bike.availability.nearby", f), ttlRealtime, func(ctx context.Context) (map[string]bikeAvail, error) {
		resp, err := c.bikeNear.BikeApiAvailabilityAllCityNearBy2871WithResponse(ctx, &advbike.BikeApiAvailabilityAllCityNearBy2871Params{Format: advbike.BikeApiAvailabilityAllCityNearBy2871ParamsFormatJSON, SpatialFilter: f})
		if err := checkJSON(err, func() (*http.Response, []byte, bool) { return resp.HTTPResponse, resp.Body, resp.JSON200 != nil }); err != nil {
			return nil, err
		}
		rows := make([]bikev2.PTXServiceDTOBikeSpecificationV2BikeAvailability, 0, len(*resp.JSON200))
		for _, a := range *resp.JSON200 {
			rows = append(rows, bikev2.PTXServiceDTOBikeSpecificationV2BikeAvailability{
				StationUID: a.StationUID, AvailableRentBikes: a.AvailableRentBikes, AvailableReturnBikes: a.AvailableReturnBikes,
				ServiceStatus: a.ServiceStatus, SrcUpdateTime: a.SrcUpdateTime,
				AvailableRentBikesDetail: (*bikev2.PTXServiceDTOBikeImplementationV2AvailableRentBikesDetail)(a.AvailableRentBikesDetail),
			})
		}
		return convertBikeAvail(rows), nil
	})
	if err != nil {
		return nil, nil, err
	}
	return stations, avail, nil
}

// --- tdx_get_bike_availability ---

// BikeAvailabilityInput is the input of tdx_get_bike_availability.
type BikeAvailabilityInput struct {
	City    string   `json:"city,omitempty" jsonschema:"City or county, used with query, e.g. 臺北市, Taipei"`
	Query   string   `json:"query,omitempty" jsonschema:"Station name keyword, e.g. 捷運公館站; used with city"`
	Lat     *float64 `json:"lat,omitempty" jsonschema:"Latitude; give lat and lon instead of city to search nearby stations"`
	Lon     *float64 `json:"lon,omitempty" jsonschema:"Longitude"`
	RadiusM int      `json:"radius_m,omitempty" jsonschema:"Search radius in meters for lat/lon (default 300, max 1000)"`
	Limit   int      `json:"limit,omitempty" jsonschema:"Maximum stations (default 10, max 50)"`
}

// BikeStation is one station with its live availability.
type BikeStation struct {
	Name            string  `json:"name"`
	StationUID      string  `json:"station_uid"`
	ServiceType     string  `json:"service_type,omitempty"`
	Lat             float64 `json:"lat"`
	Lon             float64 `json:"lon"`
	DistanceM       *int    `json:"distance_m,omitempty"`
	AvailableRent   *int    `json:"available_rent"`
	GeneralBikes    *int    `json:"general_bikes,omitempty"`
	ElectricBikes   *int    `json:"electric_bikes,omitempty"`
	AvailableReturn *int    `json:"available_return"`
	Status          string  `json:"status"`
	UpdatedAt       string  `json:"updated_at,omitempty"`
}

// BikeAvailabilityOutput is the output of tdx_get_bike_availability.
type BikeAvailabilityOutput struct {
	RetrievedAt string        `json:"retrieved_at"`
	Count       int           `json:"count"`
	Stations    []BikeStation `json:"stations"`
	Truncated   bool          `json:"truncated,omitempty"`
	Notes       []string      `json:"notes,omitempty"`
}

func bikeServiceType(t int) string {
	switch t {
	case 1:
		return "YouBike1.0"
	case 2:
		return "YouBike2.0"
	case 3:
		return "Moovo"
	default:
		return ""
	}
}

func bikeStatus(s int) string {
	switch s {
	case 0:
		return "停止營運"
	case 1:
		return "正常營運"
	case 2:
		return "暫停營運"
	default:
		return fmt.Sprintf("狀態 %d", s)
	}
}

// inTaiwan reports whether the point is roughly within Taiwan, Kinmen
// and Matsu.
func inTaiwan(lat, lon float64) bool {
	return lat >= 21.8 && lat <= 26.5 && lon >= 118 && lon <= 122.5
}

func distanceM(lat1, lon1, lat2, lon2 float64) int {
	const r = 6371000.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := (lat2-lat1)*math.Pi/180, (lon2-lon1)*math.Pi/180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return int(math.Round(2 * r * math.Asin(math.Sqrt(a))))
}

// BikeAvailability implements tdx_get_bike_availability.
func (c *Client) BikeAvailability(ctx context.Context, in BikeAvailabilityInput) (BikeAvailabilityOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return BikeAvailabilityOutput{}, err
	}
	limit := clampLimit(in.Limit, 10, 50)
	byCoords := in.Lat != nil || in.Lon != nil

	var stations []bikeStation
	var avail map[string]bikeAvail
	var notes []string
	switch {
	case byCoords:
		if in.Lat == nil || in.Lon == nil {
			return BikeAvailabilityOutput{}, errors.New("座標查詢需要同時指定 lat 與 lon")
		}
		if !inTaiwan(*in.Lat, *in.Lon) {
			return BikeAvailabilityOutput{}, fmt.Errorf("座標 (%g, %g) 不在臺灣範圍內；請確認 lat 是緯度、lon 是經度", *in.Lat, *in.Lon)
		}
		radius := clampLimit(in.RadiusM, 300, 1000)
		f := nearbyFilter(*in.Lat, *in.Lon, radius)
		if err := c.require(ctx, "", cacheKey("bike.stations.nearby", f), cacheKey("bike.availability.nearby", f)); err != nil {
			return BikeAvailabilityOutput{}, err
		}
		if stations, avail, err = c.bikeNearby(ctx, *in.Lat, *in.Lon, radius); err != nil {
			return BikeAvailabilityOutput{}, err
		}
	default:
		city, err := ResolveCity(in.City)
		if err != nil {
			return BikeAvailabilityOutput{}, fmt.Errorf("%w；或改用 lat 與 lon 查附近站點", err)
		}
		if !slices.Contains(bikeCities, city.Code) {
			return BikeAvailabilityOutput{}, fmt.Errorf("TDX 沒有%s的公共自行車資料", city.Name)
		}
		if strings.TrimSpace(in.Query) == "" {
			return BikeAvailabilityOutput{}, errors.New("請指定 query（站名關鍵字），或改用 lat 與 lon 查附近站點")
		}
		if err := c.require(ctx, "", bikeStationsKey(city.Code), bikeAvailKey(city.Code)); err != nil {
			return BikeAvailabilityOutput{}, err
		}
		all, err := c.bikeStations(ctx, city.Code)
		if err != nil {
			return BikeAvailabilityOutput{}, err
		}
		q := normBikeName(in.Query)
		for _, s := range all {
			if strings.Contains(normBikeName(s.NameZh), q) || (s.NameEn != "" && strings.Contains(normName(s.NameEn), normName(in.Query))) {
				stations = append(stations, s)
			}
		}
		if len(stations) == 0 {
			return BikeAvailabilityOutput{}, fmt.Errorf("%s找不到站名包含「%s」的公共自行車站；可以換關鍵字，或用 lat 與 lon 查附近站點", city.Name, in.Query)
		}
		if avail, err = c.bikeAvailability(ctx, city.Code); err != nil {
			return BikeAvailabilityOutput{}, err
		}
	}

	out := BikeAvailabilityOutput{RetrievedAt: c.retrievedAt()}
	for _, s := range stations {
		bs := BikeStation{Name: s.NameZh, StationUID: s.UID, ServiceType: bikeServiceType(s.ServiceType), Lat: s.Lat, Lon: s.Lon, Status: "無即時資料"}
		if byCoords {
			d := distanceM(*in.Lat, *in.Lon, s.Lat, s.Lon)
			bs.DistanceM = &d
		}
		if a, ok := avail[s.UID]; ok {
			rent, ret := a.Rent, a.Return
			bs.AvailableRent, bs.AvailableReturn = &rent, &ret
			bs.GeneralBikes, bs.ElectricBikes = a.General, a.Electric
			bs.Status = bikeStatus(a.Status)
			bs.UpdatedAt = a.UpdatedAt
		}
		out.Stations = append(out.Stations, bs)
	}
	if byCoords {
		slices.SortStableFunc(out.Stations, func(a, b BikeStation) int { return *a.DistanceM - *b.DistanceM })
	}
	if len(out.Stations) > limit {
		notes = append(notes, fmt.Sprintf("共 %d 站，只列出前 %d 站", len(out.Stations), limit))
		out.Stations = out.Stations[:limit]
		out.Truncated = true
	}
	out.Count = len(out.Stations)
	if out.Count == 0 {
		notes = append(notes, "這個範圍內沒有公共自行車站：可以加大 radius_m（最大 1000）")
	}
	out.Notes = notes
	fitOutput(c.maxOutputBytes, &out, func() int { return len(out.Stations) }, func(n int) { out.Stations = out.Stations[:n]; out.Count = n }, func() { out.Truncated = true })
	return out, nil
}

// normBikeName drops the "YouBike2.0_" style prefix before matching
// (normName already removed the "." and "_").
func normBikeName(s string) string {
	k := normName(s)
	if rest, ok := strings.CutPrefix(k, "youbike"); ok {
		k = strings.TrimLeft(rest, "0123456789")
	}
	return k
}
