package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerAirTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_flight_status", "Get Flight Status",
		"Real-time departures or arrivals at a Taiwan airport (FIDS), or one flight by number. Gives scheduled, "+
			"estimated and actual times, status such as 延遲 or 取消, terminal, gate and check-in counter. Only "+
			"Taiwan airports have data; a flight abroad is found by number only if it flies to or from Taiwan.",
		mustSchemaFor[tdxadapter.FlightStatusInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "direction", "departure", "arrival")
			setIntRange(sc, "limit", 1, 50, 15)
		}),
		a.FlightStatus)
}

func registerAirExtTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_flight_schedule", "Flight Schedule",
		"Scheduled flights between two airports on a date, from the regular timetable: flight numbers, "+
			"codeshares, departure and arrival times and terminal. One end must be a Taiwan airport; give the "+
			"other as a Taiwan airport name or an IATA code. include_metar adds the latest weather at the Taiwan airport.",
		mustSchemaFor[tdxadapter.FlightScheduleInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 50, 30)
		}),
		a.FlightSchedule)
}
