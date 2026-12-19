package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListResources(t *testing.T) {
	ctx := context.Background()
	for toolsets, want := range map[string][]string{
		"bus":     {"tdx://locations/cities", "tdx://rail/systems"},
		"default": {"tdx://locations/cities", "tdx://rail/systems", "tdx://rail/thsr/stations", "tdx://rail/tra/stations"},
		"all":     {"tdx://endpoints/catalog", "tdx://locations/cities", "tdx://rail/systems", "tdx://rail/thsr/stations", "tdx://rail/tra/stations"},
	} {
		cs := connect(t, toolsets)
		res, err := cs.ListResources(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range res.Resources {
			got = append(got, r.URI)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: resources = %v, want %v", toolsets, got, want)
		}
		tpl, err := cs.ListResourceTemplates(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if hasCalendar := len(tpl.ResourceTemplates) == 1 && tpl.ResourceTemplates[0].URITemplate == "tdx://calendar/{year}"; hasCalendar != (toolsets == "all") {
			t.Errorf("%s: templates = %+v", toolsets, tpl.ResourceTemplates)
		}
	}
}

func readJSON(t *testing.T, cs *mcp.ClientSession, uri string, v any) {
	t.Helper()
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		t.Fatalf("%s: %v", uri, err)
	}
	c := res.Contents[0]
	if c.URI != uri || c.MIMEType != "application/json" {
		t.Errorf("%s: contents = %+v", uri, c)
	}
	if err := json.Unmarshal([]byte(c.Text), v); err != nil {
		t.Fatalf("%s: %v", uri, err)
	}
}

func TestReadStaticResources(t *testing.T) {
	cs := connect(t, "all")
	var cities []struct {
		Code, Name string
		Aliases    []string
	}
	readJSON(t, cs, "tdx://locations/cities", &cities)
	if len(cities) != 22 || cities[0].Code != "Taipei" || !slices.Contains(cities[0].Aliases, "北市") {
		t.Errorf("cities = %+v", cities[:1])
	}
	type system struct {
		Code      string
		LiveBoard bool `json:"live_board"`
	}
	var systems []system
	readJSON(t, cs, "tdx://rail/systems", &systems)
	i := slices.IndexFunc(systems, func(s system) bool { return s.Code == "TMRT" })
	if len(systems) != 10 || i < 0 || systems[i].LiveBoard {
		t.Errorf("systems = %+v", systems)
	}
	var endpoints []struct{ Path string }
	readJSON(t, cs, "tdx://endpoints/catalog", &endpoints)
	if len(endpoints) < 300 {
		t.Errorf("catalog has %d endpoints", len(endpoints))
	}
}

func TestReadResourceErrors(t *testing.T) {
	cs := connect(t, "all")
	ctx := context.Background()
	// The test adapter has no TDX keys.
	for _, uri := range []string{"tdx://rail/tra/stations", "tdx://calendar/2027"} {
		if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri}); err == nil || !strings.Contains(err.Error(), "TDX 金鑰") {
			t.Errorf("%s: err = %v", uri, err)
		}
	}
	if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "tdx://calendar/next"}); err == nil {
		t.Error("want an error for a bad year")
	}
}
