package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerNearbyTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_find_nearby", "Find Nearby Stations and Places",
		"Find transport stations around a point, nearest first: city and intercity bus stops, metro, TRA and THSR "+
			"stations, public bike stations; optionally tourist attractions, restaurants, hotels and events. "+
			"One request covers every type. Use the names with the other tools for arrivals, timetables or bikes.",
		mustSchemaFor[tdxadapter.FindNearbyInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "radius_m", 50, 1000, 300)
			setIntRange(sc, "limit", 1, 50, 20)
			setItemsEnum(sc, "types", tdxadapter.NearbyTypes...)
		}),
		a.FindNearby)
}
