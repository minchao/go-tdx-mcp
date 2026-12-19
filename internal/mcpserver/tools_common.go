package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerCommonTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_calendar", "Taiwan Holiday Calendar",
		"Get Taiwan's official calendar for a year or month: national holidays and other named days, make-up "+
			"workdays (補班) on weekends, and long holidays (連假) of 3 days or more. Use it to tell whether a date "+
			"runs holiday timetables.",
		mustSchemaFor[tdxadapter.CalendarInput](func(sc *jsonschema.Schema) {
			// No default: omitting month means the whole year.
			lo, hi := 1.0, 12.0
			sc.Properties["month"].Minimum, sc.Properties["month"].Maximum = &lo, &hi
		}),
		a.Calendar)
}
