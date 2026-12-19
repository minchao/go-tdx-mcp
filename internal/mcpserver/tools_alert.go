package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerAlertTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_service_alerts", "Service Alerts",
		"Get current disruption notices (通阻) for one transport mode: city or intercity buses, TRA, THSR, a metro "+
			"system, or ferries. Returns the overall status and active alerts with what is affected and until when; "+
			"ended alerts are skipped. include_news adds the operator's latest news (one more request).",
		mustSchemaFor[tdxadapter.ServiceAlertsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "mode", tdxadapter.AlertModes...)
			setIntRange(sc, "limit", 1, 30, 10)
		}),
		a.ServiceAlerts)
}
