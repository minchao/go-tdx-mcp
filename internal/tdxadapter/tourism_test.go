package tdxadapter

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestTourismFilter(t *testing.T) {
	if got := tourismFilter("AttractionName", "台北", "臺北市"); got != "(contains(AttractionName,'台北') or contains(AttractionName,'臺北')) and PostalAddress/City eq '臺北市'" {
		t.Errorf("filter = %s", got)
	}
	if got := tourismFilter("EventName", "O'Neil", ""); got != "contains(EventName,'O''Neil')" {
		t.Errorf("filter = %s", got)
	}
}

func TestSearchTourism(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.SearchTourism(context.Background(), SearchTourismInput{Category: "attraction", City: "台北", Keyword: "博物館", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	p := out.Places[0]
	if out.Count != 1 || !out.Truncated || p.Name != "臺北虛構博物館" || p.Summary != "這是一間虛構的博物館， 用來測試。" || p.Phone != "02-0000-0000" || p.Town != "中正區" {
		t.Errorf("out = %+v", out)
	}
	q, _ := url.ParseQuery(strings.SplitN(f.calls()[0], "?", 2)[1])
	if q.Get("$top") != "2" || q.Get("$filter") != "contains(AttractionName,'博物館') and PostalAddress/City eq '臺北市'" || q.Has("$select") {
		t.Errorf("query = %v", q)
	}
}

func TestSearchTourismEvents(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.SearchTourism(context.Background(), SearchTourismInput{Category: "event", City: "臺北市"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Places[0].Name != "跨年虛構晚會" || out.Places[1].Name != "明年的虛構節" {
		t.Errorf("places = %+v, want unfinished events, soonest first", out.Places)
	}
	q, _ := url.ParseQuery(strings.SplitN(f.calls()[0], "?", 2)[1])
	if q.Get("$orderby") != "EndDateTime desc" || q.Get("$top") != "100" {
		t.Errorf("query = %v", q)
	}
}

func TestSearchTourismHotelAndErrors(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	out, err := c.SearchTourism(context.Background(), SearchTourismInput{Category: "Hotel", City: "臺南"})
	if err != nil || out.Count != 1 || out.Places[0].PriceFrom != 1800 || out.Places[0].PriceTo != 3600 {
		t.Errorf("out = %+v, err = %v", out, err)
	}
	for _, in := range []SearchTourismInput{{Category: "museum", City: "臺北市"}, {Category: "attraction"}, {Category: "event", City: "新竹"}} {
		if _, err := c.SearchTourism(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}
