package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerRawTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_query_raw", "Query Any TDX Endpoint",
		"Last resort for data no other tool covers, such as metro exits, parking or bus operators. First call "+
			"with search (no path) to find a path template and its parameters; then call with path, path_params "+
			"and OData filter/select/orderby/top. Returns TDX's raw JSON (Chinese and English names, every field), "+
			"so prefer the dedicated tools, and use select and filter to keep the response small.",
		mustSchemaFor[tdxadapter.QueryRawInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "top", 1, 200, 30)
			setIntRange(sc, "max_bytes", 1024, 262144, 65536)
		}),
		a.QueryRaw)
}
