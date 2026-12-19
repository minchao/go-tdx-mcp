// Package catalog lists the TDX GET endpoints that tdx_query_raw may call.
// catalog.gen.go is generated from the OpenAPI specs in the go-tdx module,
// so upgrading go-tdx and running go generate keeps it in step.
package catalog

//go:generate go run gen.go

import (
	"slices"
	"strings"
)

// Endpoint is one GET endpoint.
type Endpoint struct {
	Server  string // basic, advanced or tourism
	Path    string // template, e.g. /v2/Bus/Route/City/{City}
	Summary string
	Format  bool     // takes $format (the tourism API does not)
	Options []string // the OData options it takes: $filter, $orderby, $select, $skip, $top
	Params  []Param
	Query   []QueryParam // query parameters other than the OData options
}

// Param is a path parameter.
type Param struct {
	Name string
	Enum []string // allowed values; nil when free-form
}

// QueryParam is an endpoint-specific query parameter, such as IsCargo.
type QueryParam struct {
	Name     string
	Type     string // boolean, integer, number or string
	Required bool
}

var byPath = func() map[string]*Endpoint {
	m := make(map[string]*Endpoint, len(endpoints))
	for i := range endpoints {
		m[endpoints[i].Path] = &endpoints[i]
	}
	return m
}()

// All returns every endpoint, sorted by server and path. The slice must not
// be modified.
func All() []Endpoint { return endpoints }

// Lookup finds an endpoint by its path template.
func Lookup(path string) (*Endpoint, bool) {
	e, ok := byPath[path]
	return e, ok
}

// Takes reports whether the endpoint takes an OData option such as $top.
func (e *Endpoint) Takes(option string) bool { return slices.Contains(e.Options, option) }

// Enum returns the allowed values of a path parameter, or nil.
func Enum(path, param string) []string {
	e, ok := byPath[path]
	if !ok {
		return nil
	}
	for _, p := range e.Params {
		if p.Name == param {
			return p.Enum
		}
	}
	return nil
}

// Search returns the endpoints whose path or summary contains every word
// of query, case ignored.
func Search(query string) []Endpoint {
	words := strings.Fields(strings.ToLower(query))
	var out []Endpoint
	for _, e := range endpoints {
		text := strings.ToLower(e.Path + " " + e.Summary)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}
