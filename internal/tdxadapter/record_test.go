//go:build integration

package tdxadapter

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// recorder saves the 200 responses of API requests under dir, so the
// offline tests run on real response formats (TDX_RECORD=1). Arrays longer
// than maxRows keep only the rows that contain one of the keep terms, in
// the order of the terms, so city-wide lists stay small; station UIDs of
// kept rows are kept in later
// responses too, so availability matches its stations. Review the files
// before committing them.
type recorder struct {
	next    http.RoundTripper
	dir     string
	maxRows int

	mu   sync.Mutex
	keep []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	// Probes in the live tests use $select; the tools never do, so their
	// responses are not fixtures.
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(req.URL.Path, "/api/") || req.URL.Query().Has("$select") {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if !json.Valid(body) {
		return resp, nil
	}
	var v any
	_ = json.Unmarshal(body, &v)
	// Tourism listings include phone numbers of small businesses such as
	// B&Bs, which may be personal; the tests do not need them.
	if strings.Contains(req.URL.Path, "/Tourism/") {
		dropPhones(v)
	}
	// The calendar is small and a trimmed year would lose its holidays;
	// the airport list is needed whole to name any recorded flight's
	// airports.
	if !strings.Contains(req.URL.Path, "/Calendar/") && !strings.HasSuffix(req.URL.Path, "/Air/Airport") {
		v = r.trim(v)
	}
	out, _ := json.MarshalIndent(v, "", " ")
	path := filepath.Join(r.dir, filepath.FromSlash(strings.TrimPrefix(req.URL.Path, "/api/"))+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		_ = os.WriteFile(path, append(out, '\n'), 0o644)
	}
	return resp, nil
}

func (r *recorder) trim(v any) any {
	switch x := v.(type) {
	case []any:
		return r.cutNested(r.trimRows(x))
	case map[string]any:
		for k, f := range x {
			if rows, ok := f.([]any); ok {
				x[k] = r.cutNested(r.trimRows(rows))
			}
		}
	}
	return v
}

// cutNested shortens the arrays inside an alert's Scope (an alert may
// list hundreds of stops) to maxRows. Other nested arrays, such as the
// stops of a route, are kept whole: the tests need every stop.
func (r *recorder) cutNested(v any) any {
	rows, ok := v.([]any)
	if !ok {
		return v
	}
	for _, row := range rows {
		m, ok := row.(map[string]any)
		if !ok {
			continue
		}
		if sc, ok := m["Scope"].(map[string]any); ok {
			for k, f := range sc {
				if a, ok := f.([]any); ok && len(a) > r.maxRows {
					sc[k] = a[:r.maxRows]
				}
			}
		}
	}
	return v
}

// trimRows keeps at most maxRows rows. Rows matching earlier keep terms
// win, so a common term (臺北 also matches 臺北客運) cannot crowd out the
// rows a test needs; with no match the first rows are kept.
func (r *recorder) trimRows(rows []any) []any {
	if len(rows) <= r.maxRows {
		return rows
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	encoded := make([]string, len(rows))
	for i, row := range rows {
		b, _ := json.Marshal(row)
		encoded[i] = string(b)
	}
	var kept []any
	taken := make([]bool, len(rows))
	for _, k := range r.keep {
		for i := range rows {
			if len(kept) == r.maxRows {
				break
			}
			if !taken[i] && strings.Contains(encoded[i], k) {
				taken[i] = true
				kept = append(kept, rows[i])
			}
		}
	}
	if len(kept) == 0 {
		kept = rows[:r.maxRows]
	}
	// Keep the stations and airports of the kept rows in later responses
	// too, such as the airport list fetched after the flights.
	for _, row := range kept {
		if m, ok := row.(map[string]any); ok {
			for _, f := range []string{"StationUID", "DepartureAirportID", "ArrivalAirportID"} {
				if id, ok := m[f].(string); ok && id != "" && !slices.Contains(r.keep, `"`+id+`"`) {
					r.keep = append(r.keep, `"`+id+`"`)
				}
			}
		}
	}
	return kept
}

// dropPhones removes every Telephones field.
func dropPhones(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "Telephones")
		for _, f := range x {
			dropPhones(f)
		}
	case []any:
		for _, e := range x {
			dropPhones(e)
		}
	}
}
