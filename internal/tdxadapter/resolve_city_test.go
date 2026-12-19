package tdxadapter

import (
	"slices"
	"testing"
)

// TestMetroEndpointsInCatalog guards against a misspelt endpoint, which
// would return nil and accept every system.
func TestMetroEndpointsInCatalog(t *testing.T) {
	for _, ep := range []string{"Station", "ODFare", "LiveBoard", "Alert", "News"} {
		if len(metroEndpoint(ep)) == 0 {
			t.Errorf("metroEndpoint(%q) is empty", ep)
		}
	}
	if s := metroEndpoint("News"); slices.Contains(s, "NTALRT") || !slices.Contains(s, "TRTC") {
		t.Errorf("News = %v", s)
	}
}
