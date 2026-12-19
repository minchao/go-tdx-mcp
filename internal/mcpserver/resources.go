package mcpserver

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/catalog"
	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

const calendarPrefix = "tdx://calendar/"

func jsonResource(uri string, v any) (*mcp.ReadResourceResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(b)}}}, nil
}

// staticResource serves a value computed once.
func staticResource(s *mcp.Server, uri, name, title, desc string, v any) {
	s.AddResource(&mcp.Resource{URI: uri, Name: name, Title: title, Description: desc, MIMEType: "application/json"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return jsonResource(uri, v)
		})
}

// registerResources adds the §5.2 resources. The static ones are always
// there; those that call TDX follow the toolset that owns the data.
func registerResources(s *mcp.Server, a *tdxadapter.Client, toolsets map[string]bool) {
	staticResource(s, "tdx://locations/cities", "cities", "縣市代碼",
		"22 縣市的中文名稱、TDX 代碼（例如 Taipei）與工具接受的別名", tdxadapter.CityEntries())
	staticResource(s, "tdx://rail/systems", "rail_systems", "捷運系統",
		"捷運與輕軌系統的 RailSystem 代碼、中文名稱、別名，以及是否有即時看板", tdxadapter.MetroSystemEntries())

	if toolsets["rail"] {
		for _, r := range []struct{ system, name, title string }{
			{"tra", "tra_stations", "臺鐵車站"},
			{"thsr", "thsr_stations", "高鐵車站"},
		} {
			uri := "tdx://rail/" + r.system + "/stations"
			s.AddResource(&mcp.Resource{URI: uri, Name: r.name, Title: r.title, MIMEType: "application/json",
				Description: r.title + "的 station_id、中文名稱與座標；讀取時才查詢 TDX，快取 24 小時"},
				func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
					out, err := a.RailStations(ctx, r.system)
					if err != nil {
						return nil, err
					}
					return jsonResource(uri, out)
				})
		}
	}
	if toolsets["common"] {
		s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: calendarPrefix + "{year}", Name: "calendar", Title: "行事曆",
			MIMEType: "application/json", Description: "指定年份的國定假日、補班日與連假（同 tdx_get_calendar）；讀取時才查詢 TDX，快取 24 小時"},
			func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				uri := req.Params.URI
				year, err := strconv.Atoi(strings.TrimPrefix(uri, calendarPrefix))
				if err != nil || !strings.HasPrefix(uri, calendarPrefix) {
					return nil, mcp.ResourceNotFoundError(uri)
				}
				out, err := a.Calendar(ctx, tdxadapter.CalendarInput{Year: year})
				if err != nil {
					return nil, err
				}
				return jsonResource(uri, out)
			})
	}
	if toolsets["raw"] {
		var endpoints []tdxadapter.RawEndpoint
		for _, e := range catalog.All() {
			endpoints = append(endpoints, tdxadapter.DescribeEndpoint(e))
		}
		staticResource(s, "tdx://endpoints/catalog", "endpoint_catalog", "tdx_query_raw 端點白名單",
			"tdx_query_raw 可用的 path template、中文說明、path 參數的列舉值與其他查詢參數（由 go-tdx 規格產生）", endpoints)
	}
}
