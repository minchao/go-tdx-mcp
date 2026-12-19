package tdxadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/minchao/go-tdx-mcp/internal/catalog"
)

const (
	rawDefaultTop      = 30
	rawMaxTop          = 200
	rawDefaultMaxBytes = 64 * 1024
	rawMaxMaxBytes     = 256 * 1024
	// rawReadLimit bounds what is read from TDX; anything larger fails.
	rawReadLimit  = 8 << 20
	rawQueryRunes = 500
)

// QueryRawInput is the input of tdx_query_raw.
type QueryRawInput struct {
	Search     string            `json:"search,omitempty" jsonschema:"Without path: list endpoints whose path or summary has all these words, e.g. 'Metro StationExit' or '停車'; sends no request"`
	Path       string            `json:"path,omitempty" jsonschema:"Path template from search or the tdx://endpoints/catalog resource, e.g. /v2/Bus/Route/City/{City}"`
	PathParams map[string]string `json:"path_params,omitempty" jsonschema:"Values of the template's {parameters}, e.g. {\"City\": \"Taipei\"}"`
	Filter     string            `json:"filter,omitempty" jsonschema:"OData $filter, e.g. RouteName/Zh_tw eq '307'"`
	Select     string            `json:"select,omitempty" jsonschema:"OData $select: comma-separated top-level fields"`
	Orderby    string            `json:"orderby,omitempty" jsonschema:"OData $orderby"`
	Top        int               `json:"top,omitempty" jsonschema:"Maximum rows (default 30, max 200)"`
	Skip       int               `json:"skip,omitempty" jsonschema:"Rows to skip, for paging"`
	Params     map[string]string `json:"params,omitempty" jsonschema:"Other query parameters the endpoint lists in the catalog, e.g. {\"IsCargo\": \"false\"}"`
	MaxBytes   int               `json:"max_bytes,omitempty" jsonschema:"Fail when the response is larger (default 65536, max 262144)"`
}

// QueryRawOutput is the output of tdx_query_raw.
type QueryRawOutput struct {
	RetrievedAt string `json:"retrieved_at,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Query       string `json:"query,omitempty"`
	Bytes       int    `json:"bytes,omitempty"`
	Count       *int   `json:"count,omitempty"`
	Data        any    `json:"data,omitempty"`
	// Endpoints are the search results.
	Endpoints []RawEndpoint `json:"endpoints,omitempty"`
	Truncated bool          `json:"truncated,omitempty"`
	Notes     []string      `json:"notes,omitempty"`
}

// RawEndpoint describes an endpoint found by search.
type RawEndpoint struct {
	Path    string              `json:"path"`
	Summary string              `json:"summary"`
	Params  map[string][]string `json:"path_params,omitempty"`
	Query   []string            `json:"params,omitempty"`
	// OData lists the OData options when the endpoint does not take all
	// five (filter, orderby, select, skip, top).
	OData []string `json:"odata,omitempty"`
}

const rawSearchLimit = 30

// DescribeEndpoint is the search entry of an endpoint; path parameters
// without an enum map to nil.
func DescribeEndpoint(e catalog.Endpoint) RawEndpoint {
	r := RawEndpoint{Path: e.Path, Summary: e.Summary}
	if len(e.Options) < 5 {
		r.OData = []string{}
		for _, o := range e.Options {
			r.OData = append(r.OData, strings.TrimPrefix(o, "$"))
		}
	}
	for _, p := range e.Params {
		if r.Params == nil {
			r.Params = map[string][]string{}
		}
		r.Params[p.Name] = p.Enum
	}
	for _, q := range e.Query {
		name := q.Name + " (" + q.Type
		if q.Required {
			name += ", required"
		}
		r.Query = append(r.Query, name+")")
	}
	return r
}

func searchRaw(query string) (QueryRawOutput, error) {
	if err := plainText(query, "search"); err != nil {
		return QueryRawOutput{}, err
	}
	found := catalog.Search(query)
	out := QueryRawOutput{}
	for _, e := range found {
		if len(out.Endpoints) == rawSearchLimit {
			out.Truncated = true
			out.Notes = append(out.Notes, fmt.Sprintf("共 %d 個端點，只列出前 %d 個；請加關鍵字縮小範圍", len(found), rawSearchLimit))
			break
		}
		out.Endpoints = append(out.Endpoints, DescribeEndpoint(e))
	}
	if len(found) == 0 {
		out.Notes = append(out.Notes, "找不到端點；關鍵字比對 path 與中文說明，例如 Bus、Metro、Parking、停車、航班")
	}
	return out, nil
}

func plainText(s string, field string) error {
	if len([]rune(s)) > rawQueryRunes {
		return fmt.Errorf("%s 最多 %d 個字", field, rawQueryRunes)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s 含有控制字元", field)
		}
	}
	return nil
}

// buildRaw validates the input against the catalog and returns the
// endpoint and the URL path and query (without the server).
func buildRaw(in QueryRawInput) (*catalog.Endpoint, string, url.Values, error) {
	path := strings.TrimSpace(in.Path)
	e, ok := catalog.Lookup(path)
	if !ok {
		hint := "請先用 search 找端點，或從 tdx://endpoints/catalog 選一個 path template"
		switch {
		case strings.HasPrefix(path, "/v2/Rail/TRA/"):
			hint = "臺鐵請用 v3 的端點（/v3/Rail/TRA/...）"
		case strings.Contains(path, "Streaming") || strings.Contains(path, "/Shape"):
			hint = "Streaming 與 Shape 端點不開放"
		case strings.Contains(path, "?"):
			hint = "path 不能含查詢字串：請用 filter、select、params 等欄位"
		}
		return nil, "", nil, fmt.Errorf("不支援的端點「%s」：%s", path, hint)
	}

	var names []string
	for _, p := range e.Params {
		names = append(names, p.Name)
		v := strings.TrimSpace(in.PathParams[p.Name])
		if v == "" {
			return nil, "", nil, fmt.Errorf("缺少 path_params.%s", p.Name)
		}
		if p.Enum != nil && !slices.Contains(p.Enum, v) {
			return nil, "", nil, fmt.Errorf("path_params.%s 必須是 %s 其中之一", p.Name, strings.Join(p.Enum, "、"))
		}
		if !validID(v) || strings.ContainsAny(v, "/?#") {
			return nil, "", nil, fmt.Errorf("path_params.%s 含有不允許的字元", p.Name)
		}
		path = strings.Replace(path, "{"+p.Name+"}", url.PathEscape(v), 1)
	}
	for k := range in.PathParams {
		if !slices.Contains(names, k) {
			return nil, "", nil, fmt.Errorf("這個端點沒有 path 參數 %s", k)
		}
	}

	q := url.Values{}
	for field, v := range map[string]string{"$filter": in.Filter, "$select": in.Select, "$orderby": in.Orderby} {
		v = strings.TrimSpace(v)
		if err := plainText(v, field); err != nil {
			return nil, "", nil, err
		}
		if v != "" {
			if err := takes(e, field); err != nil {
				return nil, "", nil, err
			}
			q.Set(field, v)
		}
	}
	if in.Top < 0 || in.Skip < 0 {
		return nil, "", nil, errors.New("top 與 skip 不能是負數")
	}
	// Endpoints that return one record, such as Attraction/{ID}, take no
	// $top and fail with 400 when it is sent.
	if e.Takes("$top") {
		q.Set("$top", strconv.Itoa(clampLimit(in.Top, rawDefaultTop, rawMaxTop)))
	} else if in.Top > 0 {
		return nil, "", nil, takes(e, "$top")
	}
	if in.Skip > 0 {
		if err := takes(e, "$skip"); err != nil {
			return nil, "", nil, err
		}
		q.Set("$skip", strconv.Itoa(in.Skip))
	}
	if e.Format {
		q.Set("$format", "JSON")
	}
	for k, v := range in.Params {
		i := slices.IndexFunc(e.Query, func(p catalog.QueryParam) bool { return p.Name == k })
		if i < 0 {
			var allowed []string
			for _, p := range e.Query {
				allowed = append(allowed, p.Name)
			}
			msg := "這個端點沒有其他查詢參數"
			if len(allowed) > 0 {
				msg = "可用的有 " + strings.Join(allowed, "、")
			}
			return nil, "", nil, fmt.Errorf("不支援的查詢參數 %s：filter、select、orderby、top、skip 請用各自的欄位；%s", k, msg)
		}
		v = strings.TrimSpace(v)
		if err := plainText(v, k); err != nil {
			return nil, "", nil, err
		}
		var err error
		switch e.Query[i].Type {
		case "boolean":
			_, err = strconv.ParseBool(v)
		case "integer":
			_, err = strconv.Atoi(v)
		case "number":
			_, err = strconv.ParseFloat(v, 64)
		}
		if err != nil {
			return nil, "", nil, fmt.Errorf("params.%s 必須是 %s", k, e.Query[i].Type)
		}
		q.Set(k, v)
	}
	for _, p := range e.Query {
		if p.Required && q.Get(p.Name) == "" {
			return nil, "", nil, fmt.Errorf("缺少必要的 params.%s", p.Name)
		}
	}
	return e, path, q, nil
}

// takes fails when the endpoint does not take an OData option.
func takes(e *catalog.Endpoint, option string) error {
	if e.Takes(option) {
		return nil
	}
	field := strings.TrimPrefix(option, "$")
	if len(e.Options) == 0 {
		return fmt.Errorf("這個端點不接受 %s 等 OData 參數", field)
	}
	var names []string
	for _, o := range e.Options {
		names = append(names, strings.TrimPrefix(o, "$"))
	}
	return fmt.Errorf("這個端點不接受 %s；只接受 %s", field, strings.Join(names, "、"))
}

type rawBody struct{ b []byte }

// QueryRaw implements tdx_query_raw.
func (c *Client) QueryRaw(ctx context.Context, in QueryRawInput) (QueryRawOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return QueryRawOutput{}, err
	}
	if strings.TrimSpace(in.Path) == "" {
		if strings.TrimSpace(in.Search) == "" {
			return QueryRawOutput{}, errors.New("請給 path，或用 search 找端點")
		}
		return searchRaw(in.Search)
	}
	e, path, q, err := buildRaw(in)
	if err != nil {
		return QueryRawOutput{}, err
	}
	maxBytes := clampLimit(in.MaxBytes, rawDefaultMaxBytes, rawMaxMaxBytes)
	target := c.servers[e.Server] + path + "?" + q.Encode()
	body, err := cachedFetch(ctx, c, cacheKey("raw", target), ttlRealtime, func(ctx context.Context) (rawBody, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return rawBody{}, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return rawBody{}, transportError(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(io.LimitReader(resp.Body, rawReadLimit+1))
		if err != nil {
			return rawBody{}, transportError(err)
		}
		if err := check(resp, b, nil); err != nil {
			return rawBody{}, err
		}
		if len(b) > rawReadLimit {
			return rawBody{}, fmt.Errorf("TDX 回應超過 %d MiB；請加 filter、select 或減少 top", rawReadLimit>>20)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, b); err != nil {
			return rawBody{}, fmt.Errorf("TDX 回應 HTTP %d 但不是 JSON", resp.StatusCode)
		}
		return rawBody{compact.Bytes()}, nil
	})
	if err != nil {
		return QueryRawOutput{}, err
	}
	if len(body.b) > maxBytes {
		return QueryRawOutput{}, fmt.Errorf("回應有 %d bytes，超過 max_bytes（%d）；請用 select 只取需要的欄位、加 filter，或減少 top", len(body.b), maxBytes)
	}
	var data any
	if err := json.Unmarshal(body.b, &data); err != nil {
		return QueryRawOutput{}, err
	}
	out := QueryRawOutput{
		RetrievedAt: c.retrievedAt(), Endpoint: e.Path, Summary: e.Summary,
		Query: path + "?" + sortedQuery(q), Bytes: len(body.b), Data: data,
	}
	if n, ok := rowCount(data); ok {
		out.Count = &n
	}
	return out, nil
}

// rowCount counts the rows of a top-level array, or of the only array in
// an object: OData's "value", or v3's "Stations" and the like.
func rowCount(v any) (int, bool) {
	switch x := v.(type) {
	case []any:
		return len(x), true
	case map[string]any:
		n, arrays := 0, 0
		for _, f := range x {
			if rows, ok := f.([]any); ok {
				n, arrays = len(rows), arrays+1
			}
		}
		if arrays != 1 {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// sortedQuery is the query in key order, unescaped for reading.
func sortedQuery(q url.Values) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(q)) {
		parts = append(parts, k+"="+q.Get(k))
	}
	return strings.Join(parts, "&")
}
