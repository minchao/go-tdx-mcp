package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerRailExtTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_rail_seat_availability", "Rail Seat Availability",
		"Reserved-seat availability (尚有座位, 座位有限, 已售完) of TRA or THSR trains between two stations, "+
			"today or soon, in a departure window. TRA results include the adult fare. A snapshot only: book "+
			"through the railway's own ticketing system.",
		mustSchemaFor[tdxadapter.RailSeatsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "system", "tra", "thsr")
			setIntRange(sc, "limit", 1, 30, 10)
		}),
		a.RailSeats)
	addTool(s, "tdx_get_train_position", "TRA Train Position",
		"Where a running TRA (臺鐵) train is now: the station it is approaching, stopped at or has left, "+
			"and its delay in minutes. Use a train number from tdx_get_rail_timetable.",
		mustSchemaFor[tdxadapter.TrainPositionInput](nil),
		a.TrainPosition)
	addTool(s, "tdx_get_metro_service_info", "Metro Service Info",
		"Metro (捷運) first and last trains at a station, headways by time of day, or in-train time between "+
			"two stations on one line. Not every system has every kind of data; errors list the systems that do.",
		mustSchemaFor[tdxadapter.MetroInfoInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "info", tdxadapter.MetroInfoKinds...)
		}),
		a.MetroInfo)
}
