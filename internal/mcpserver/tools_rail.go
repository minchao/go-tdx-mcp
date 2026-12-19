package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerRailTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_search_rail_stations", "Search Rail Stations",
		"Search TRA (臺鐵), THSR (高鐵) or metro (捷運) stations by name and get their station_id. "+
			"Station names differ between systems, e.g. TRA 新左營 and THSR 左營 are the same transfer point.",
		mustSchemaFor[tdxadapter.SearchRailStationsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "system", "tra", "thsr", "metro")
			setIntRange(sc, "limit", 1, 300, 30)
		}),
		a.SearchRailStations)

	addTool(s, "tdx_get_rail_timetable", "Rail Timetable",
		"Get the TRA (臺鐵) or THSR (高鐵) trains between two stations on a date, sorted by departure time. "+
			"Use depart_after to see later trains; train_types filters TRA train types.",
		mustSchemaFor[tdxadapter.RailTimetableInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "system", "tra", "thsr")
			setIntRange(sc, "limit", 1, 50, 10)
		}),
		a.RailTimetable)

	addTool(s, "tdx_get_rail_live_board", "Rail Live Board",
		"Get the trains about to arrive at or leave a TRA (臺鐵) station with delays, or the next metro (捷運) services "+
			"at a station. THSR has no live data: use tdx_get_rail_timetable.",
		mustSchemaFor[tdxadapter.RailLiveBoardInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "system", "tra", "metro")
		}),
		a.RailLiveBoard)

	addTool(s, "tdx_get_rail_fare", "Rail Fare",
		"Get the fares between two TRA (臺鐵), THSR (高鐵) or metro (捷運) stations by ticket and passenger type.",
		mustSchemaFor[tdxadapter.RailFareInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "system", "tra", "thsr", "metro")
		}),
		a.RailFare)
}
