package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerBikeTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_bike_availability", "Public Bike Availability",
		"Get live public bike (YouBike etc.) availability: bikes to rent (general and electric) and free docks. "+
			"Search by city and a station name keyword, or by lat/lon within radius_m.",
		mustSchemaFor[tdxadapter.BikeAvailabilityInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "radius_m", 50, 1000, 300)
			setIntRange(sc, "limit", 1, 50, 10)
		}),
		a.BikeAvailability)
}
