package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerShipTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_ferry_schedule", "Ferry Schedule",
		"Scheduled ferry sailings on a date in Taipei, New Taipei, Kaohsiung or Penghu: route, departure and "+
			"arrival ports and times, ports on the way; frequent ferries give their headways instead. Filter by "+
			"a route or port keyword, or by from and to ports. TDX has no timetables for Green Island, Orchid Island, "+
			"Xiaoliuqiu or the domestic Kinmen and Matsu routes; Mini Three Links sailings are not covered.",
		mustSchemaFor[tdxadapter.FerryScheduleInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 50, 20)
		}),
		a.FerrySchedule)
}
