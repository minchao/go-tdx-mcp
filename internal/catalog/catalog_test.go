package catalog

import (
	"strings"
	"testing"
)

func TestCatalog(t *testing.T) {
	if n := len(All()); n < 300 {
		t.Fatalf("only %d endpoints", n)
	}
	for _, e := range All() {
		if strings.Contains(e.Path, "Streaming") || strings.Contains(e.Path, "/Shape") || strings.HasPrefix(e.Path, "/v2/Rail/TRA/") {
			t.Errorf("%s should be excluded", e.Path)
		}
		if e.Server != "basic" && e.Server != "advanced" && e.Server != "tourism" {
			t.Errorf("%s: server %q", e.Path, e.Server)
		}
		if strings.Count(e.Path, "{") != len(e.Params) {
			t.Errorf("%s: %d params", e.Path, len(e.Params))
		}
	}
	e, ok := Lookup("/v2/Bus/Route/City/{City}")
	if !ok || !e.Format || e.Server != "basic" || len(e.Params[0].Enum) != 22 {
		t.Errorf("bus route = %+v", e)
	}
	e, ok = Lookup("/service/odata/V2/Tourism/Attraction")
	if !ok || e.Format || e.Server != "tourism" {
		t.Errorf("attraction = %+v", e)
	}
	if _, ok := Lookup("/v3/Rail/TRA/Station"); !ok {
		t.Error("TRA v3 station missing")
	}
	if got := Enum("/v2/Rail/Metro/LivePosition/{RailSystem}", "RailSystem"); len(got) != 1 || got[0] != "KLRT" {
		t.Errorf("enum = %v", got)
	}
	if got := Search("fids airport departure"); len(got) == 0 {
		t.Error("search found nothing")
	}
}
