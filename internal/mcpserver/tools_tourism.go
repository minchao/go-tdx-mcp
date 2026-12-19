package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-tdx-mcp/internal/tdxadapter"
)

func registerTourismTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_search_tourism", "Search Tourism Places",
		"Search Taiwan's tourism database for attractions, restaurants, hotels or events by city and/or a keyword "+
			"in the name. Returns a short summary, address, opening hours, phone and coordinates; events that have "+
			"ended are left out. Use the coordinates with tdx_find_nearby for transport nearby.",
		mustSchemaFor[tdxadapter.SearchTourismInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "category", tdxadapter.TourismCategories...)
			setIntRange(sc, "limit", 1, 30, 10)
		}),
		a.SearchTourism)
}

func registerTourismExtTools(s *mcp.Server, a *tdxadapter.Client) {
	addTool(s, "tdx_get_tourism_detail", "Tourism Place Details",
		"Full details of one attraction, restaurant, hotel or event from tdx_search_tourism: description, "+
			"opening hours, fees, transport and parking, hotel prices and check-in times, event dates. "+
			"include=service_time (attraction, restaurant) or fee (attraction) adds the structured data when TDX has it.",
		mustSchemaFor[tdxadapter.TourismDetailInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "category", tdxadapter.TourismCategories...)
			setEnum(sc, "include", tdxadapter.TourismIncludes...)
		}),
		a.TourismDetail)
}
