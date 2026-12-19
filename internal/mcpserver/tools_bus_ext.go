package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerBusExtTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_taiwan_trip_bus", "Taiwan Trip Bus",
		"Taiwan Trip (台灣好行) tourist shuttle by route name: terminals, operator, first and last bus, fares, "+
			"and live arrival estimates — at one stop, or the stops a bus is approaching. Falls back to the city "+
			"bus data when the Taiwan Trip feed has no arrivals for the route.",
		mustSchemaFor[tdxadapter.TaiwanTripBusInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 50, 15)
		}),
		a.TaiwanTripBus)
}
