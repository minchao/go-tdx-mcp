package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/config"
	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func connect(t *testing.T, toolsets string) *mcp.ClientSession {
	t.Helper()
	adapter, err := tdxadapter.NewClient(tdxadapter.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ts, err := config.ParseToolsets(toolsets)
	if err != nil {
		t.Fatal(err)
	}
	server := New(adapter, Options{Version: "test", Toolsets: ts})
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestListTools(t *testing.T) {
	cs := connect(t, "default")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || !a.IdempotentHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
			t.Errorf("%s annotations = %+v", tool.Name, a)
		}
		if !strings.HasPrefix(tool.Name, "tdx_") || tool.Description == "" {
			t.Errorf("tool %s", tool.Name)
		}
	}
	want := []string{
		"tdx_get_bike_availability", "tdx_get_bus_arrivals", "tdx_get_bus_schedule", "tdx_get_rail_fare",
		"tdx_get_rail_live_board", "tdx_get_rail_timetable", "tdx_get_service_alerts", "tdx_search_bus_routes", "tdx_search_rail_stations",
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}

	// Enums added to the inferred schema reach the client.
	for _, tool := range res.Tools {
		if tool.Name != "tdx_get_rail_timetable" {
			continue
		}
		b, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(b), `"enum":["tra","thsr"]`) || !strings.Contains(string(b), `"required":["system","origin","destination"]`) {
			t.Errorf("schema = %s", b)
		}
	}
}

func TestOptionalToolsets(t *testing.T) {
	cs := connect(t, "all")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := slices.ContainsFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "tdx_get_calendar" })
	if !found || len(res.Tools) != 21 {
		t.Errorf("all: %d tools, calendar %v", len(res.Tools), found)
	}
	for _, tool := range res.Tools {
		if tool.Name == "tdx_find_nearby" {
			b, _ := json.Marshal(tool.InputSchema)
			if !strings.Contains(string(b), `"items":{"enum":["bus_stop","intercity_bus_stop"`) {
				t.Errorf("types schema = %s", b)
			}
		}
	}
}

func TestToolsetsFilter(t *testing.T) {
	cs := connect(t, "bike")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "tdx_get_bike_availability" {
		t.Errorf("tools = %v", res.Tools)
	}
}

func TestCallToolWithoutCredentials(t *testing.T) {
	cs := connect(t, "default")
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "tdx_search_bus_routes",
		Arguments: map[string]any{"city": "臺北市", "query": "307"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("want IsError without credentials")
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "TDX_CLIENT_ID") {
		t.Errorf("message = %q", text)
	}
}

func TestCallToolInvalidArguments(t *testing.T) {
	cs := connect(t, "default")
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "tdx_get_rail_timetable",
		Arguments: map[string]any{"system": "metro", "origin": "a", "destination": "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("want IsError for a system outside the enum")
	}
}
