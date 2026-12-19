package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerBusTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_search_bus_routes", "Search Bus Routes",
		"Find city or intercity bus routes in Taiwan, in one of two ways: by route name (query, e.g. 307, 紅30), "+
			"or by origin and destination stop (from_stop and to_stop), which returns the routes and directions that stop at "+
			"from_stop before to_stop. Use the second way when the user knows where to board but not the route; "+
			"scope=both (default) also searches intercity routes, because one operator may run both kinds.",
		mustSchemaFor[tdxadapter.SearchBusRoutesInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "scope", "city", "intercity", "both")
			setIntRange(sc, "limit", 1, 50, 20)
		}),
		a.SearchBusRoutes)

	addTool(s, "tdx_get_bus_arrivals", "Bus Arrival Times",
		"Get real-time estimated arrival times (eta_minutes) for every stop of a city or intercity bus route in Taiwan. "+
			"Give stop_name to show only the stops around it. Resolve the route with tdx_search_bus_routes first if unsure.",
		mustSchemaFor[tdxadapter.BusArrivalsInput](func(sc *jsonschema.Schema) {
			setIntEnum(sc, "direction", 0, 1, 2)
		}),
		a.BusArrivals)

	addTool(s, "tdx_get_bus_schedule", "Bus Timetable",
		"Get the timetable of a bus route for a date: departure times at the first stop, or at stop_name. "+
			"When the timetable only has first-stop times, the first-stop departures are returned with a note; "+
			"use tdx_get_bus_arrivals for when a bus reaches a stop. Routes served by headway return headways instead of times.",
		mustSchemaFor[tdxadapter.BusScheduleInput](func(sc *jsonschema.Schema) {
			setIntEnum(sc, "direction", 0, 1, 2)
			setIntRange(sc, "limit", 1, 50, 10)
		}),
		a.BusSchedule)
}
