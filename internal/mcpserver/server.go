// Package mcpserver registers the go-tdx-mcp tools on an MCP server.
package mcpserver

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/config"
	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

// Options configures the MCP server.
type Options struct {
	Version  string
	Toolsets map[string]bool
	Logger   *slog.Logger
	// Now is the clock of the prompts (default time.Now).
	Now func() time.Time
}

// New creates an MCP server backed by the TDX adapter.
func New(adapter *tdxadapter.Client, opts Options) *mcp.Server {
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	toolsets := opts.Toolsets
	if len(toolsets) == 0 {
		toolsets, _ = config.ParseToolsets("default")
	}

	s := mcp.NewServer(&mcp.Implementation{Name: "go-tdx-mcp", Version: version}, &mcp.ServerOptions{
		Instructions: "Taiwan public transport data from TDX (運輸資料流通服務): city and intercity buses, " +
			"TRA (臺鐵), THSR (高鐵), metro (捷運), public bikes and service alerts (通阻). Tools accept Chinese names (台/臺 are the same) " +
			"or TDX codes. " + fmt.Sprintf("Each tool call may send at most %d TDX API requests; ", adapter.CallBudget()) +
			"reference data is cached, so a repeated query is cheaper. Station names differ between systems " +
			"(e.g. TRA 新左營 vs THSR 左營): search stations per system. Multi-leg trips are planned by calling " +
			"the tools leg by leg; there is no route planner.",
		Logger: opts.Logger,
	})

	if toolsets["bus"] {
		registerBusTools(s, adapter)
	}
	if toolsets["rail"] {
		registerRailTools(s, adapter)
	}
	if toolsets["bike"] {
		registerBikeTools(s, adapter)
	}
	if toolsets["alert"] {
		registerAlertTools(s, adapter)
	}
	if toolsets["common"] {
		registerCommonTools(s, adapter)
	}
	if toolsets["nearby"] {
		registerNearbyTools(s, adapter)
	}
	if toolsets["tourism"] {
		registerTourismTools(s, adapter)
	}
	if toolsets["air"] {
		registerAirTools(s, adapter)
	}
	if toolsets["raw"] {
		registerRawTools(s, adapter)
	}
	if toolsets["rail_ext"] {
		registerRailExtTools(s, adapter)
	}
	if toolsets["air_ext"] {
		registerAirExtTools(s, adapter)
	}
	if toolsets["tourism_ext"] {
		registerTourismExtTools(s, adapter)
	}
	if toolsets["ship"] {
		registerShipTools(s, adapter)
	}
	if toolsets["bus_ext"] {
		registerBusExtTools(s, adapter)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	registerPrompts(s, toolsets, now)
	registerResources(s, adapter, toolsets)
	return s
}

func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:          title,
		ReadOnlyHint:   true,
		IdempotentHint: true,
		OpenWorldHint:  new(true),
	}
}

// addTool registers a read-only tool whose handler is an adapter method.
func addTool[In, Out any](s *mcp.Server, name, title, desc string, schema *jsonschema.Schema, call func(context.Context, In) (Out, error)) {
	t := &mcp.Tool{Name: name, Description: desc, Annotations: readOnlyAnnotations(title)}
	if schema != nil {
		t.InputSchema = schema
	}
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		out, err := call(ctx, in)
		return nil, out, err
	})
}
