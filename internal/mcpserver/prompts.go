package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/minchao/go-tdx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// promptArg is an argument of a prompt; every MCP prompt argument is a
// string.
type promptArg struct {
	name, desc string
	required   bool
	maxRunes   int // default 100
}

// promptEnv is what a prompt body can see: the arguments, the enabled
// toolsets, and the time.
type promptEnv struct {
	args     map[string]string
	toolsets map[string]bool
	now      time.Time
}

func (e promptEnv) has(toolset string) bool { return e.toolsets[toolset] }

// arg returns an argument, or fallback when it is empty.
func (e promptEnv) arg(name, fallback string) string {
	if v := e.args[name]; v != "" {
		return v
	}
	return fallback
}

type prompt struct {
	name, title, desc string
	args              []promptArg
	// requires lists the toolsets that must all be enabled; optional tools
	// are left out of the steps instead (env.has).
	requires []string
	steps    func(env promptEnv) []string
}

// commonRules end every prompt (§5.3); busRule only those that use the
// bus tools.
var commonRules = []string{
	"先用搜尋工具解析名稱，再查時刻與即時資料；同一件事不要重複呼叫，已查到的結果直接沿用。",
	"工具回傳「約 N 秒後再試」或超過每次呼叫的請求上限時，先回覆已查到的部分，請使用者稍後再查其餘部分，不要立刻重試。",
	"回覆時註明資料時間（retrieved_at）；即時資料可能有幾十秒的延遲。",
}

const busRule = "公車班表常只有發車時間、沒有各站抵達時間：不要自行推算抵達時間，需要時請使用者提供行車時間，或明確說明是估計值。"

var prompts = []prompt{
	{
		name: "commute_check", title: "通勤建議",
		desc: "比較臺鐵、高鐵或公車的時刻與即時狀態，給出通勤建議",
		args: []promptArg{
			{name: "origin", desc: "出發地或車站，例如 板橋", required: true},
			{name: "destination", desc: "目的地或車站，例如 新竹", required: true},
			{name: "time", desc: "出發時間 HH:MM（預設現在）"},
		},
		requires: []string{"rail"},
		steps: func(env promptEnv) []string {
			s := []string{
				fmt.Sprintf("判斷「%s」到「%s」適合的運具。用 tdx_search_rail_stations 分別以 system=tra 與 system=thsr 解析起訖站；兩個系統的站名可能不同（例如臺鐵新左營、高鐵左營）。", env.args["origin"], env.args["destination"]),
				fmt.Sprintf("對找得到起訖站的系統，用 tdx_get_rail_timetable 查今天 %s 之後的班次（depart_after）。", env.arg("time", env.now.Format("15:04"))),
				"用 tdx_get_rail_live_board 查起站的即時誤點（臺鐵與高鐵）。",
			}
			if env.has("bus") {
				s = append(s, "若起訖點在同一縣市、沒有合適的鐵路，改用 tdx_search_bus_routes（from_stop、to_stop）找直達路線，再用 tdx_get_bus_arrivals 查上車站牌的到站時間。")
			}
			if env.has("alert") {
				s = append(s, "用 tdx_get_service_alerts 查選用運具有沒有進行中的通阻。")
			}
			return append(s, "比較各選項的出發與抵達時間、誤點與通阻，推薦一個方案並附一個備案。")
		},
	},
	{
		name: "bus_arrival_briefing", title: "公車到站簡報",
		desc: "查指定站牌的到站時間與通阻，整理成簡短回覆",
		args: []promptArg{
			{name: "city", desc: "縣市，例如 臺北市", required: true},
			{name: "route_name", desc: "路線名稱，例如 307", required: true},
			{name: "stop_name", desc: "站牌名稱，例如 捷運公館站", required: true},
		},
		requires: []string{"bus"},
		steps: func(env promptEnv) []string {
			s := []string{
				fmt.Sprintf("用 tdx_get_bus_arrivals 查 %s %s 路在「%s」的到站時間（city、route_name、stop_name）。", env.args["city"], env.args["route_name"], env.args["stop_name"]),
				"找不到路線或站牌時，用 tdx_search_bus_routes 確認路線名稱與站名，再查一次；不是市區公車時改用 intercity=true。",
			}
			if env.has("alert") {
				s = append(s, fmt.Sprintf("用 tdx_get_service_alerts（mode=bus、city=%s）查這條路線有沒有改道或停駛。", env.args["city"]))
			}
			return append(s, "用三行以內回覆：每個方向的下一班與再下一班（分鐘或時刻）、末班或未發車等狀態，以及相關的通阻。")
		},
	},
	{
		name: "rail_trip_plan", title: "鐵路行程規劃",
		desc: "解析車站、查時刻表與票價，推薦臺鐵或高鐵班次",
		args: []promptArg{
			{name: "origin", desc: "起站，例如 臺北", required: true},
			{name: "destination", desc: "迄站，例如 臺南", required: true},
			{name: "date", desc: "日期 YYYY-MM-DD（預設今天）"},
			{name: "depart_after", desc: "最早出發時間 HH:MM"},
		},
		requires: []string{"rail"},
		steps: func(env promptEnv) []string {
			s := []string{
				fmt.Sprintf("用 tdx_search_rail_stations 解析「%s」與「%s」；使用者沒指定臺鐵或高鐵時，兩個系統都查。", env.args["origin"], env.args["destination"]),
				railTimes(env),
				"用 tdx_get_rail_fare 查票價（每個系統查一次）。",
			}
			if env.has("common") {
				s = append(s, "日期是週末或連假前後時，用 tdx_get_calendar 確認是否為連假，提醒使用者可能客滿。")
			}
			if env.has("alert") {
				s = append(s, "用 tdx_get_service_alerts 查臺鐵或高鐵有沒有進行中的通阻。")
			}
			return append(s, "推薦 2 到 3 個班次，列出車次、車種、出發與抵達時間、行車時間與票價；臺鐵與高鐵都可行時比較兩者。")
		},
	},
	{
		name: "day_trip_plan", title: "一日遊規劃",
		desc: "結合景點、活動與附近交通，規劃一日遊",
		args: []promptArg{
			{name: "city", desc: "縣市，例如 臺南市", required: true},
			{name: "date", desc: "日期 YYYY-MM-DD（預設今天）"},
			{name: "interests", desc: "偏好，例如 古蹟、美食、親子"},
		},
		requires: []string{"tourism", "nearby"},
		steps: func(env promptEnv) []string {
			s := []string{
				touristSpots(env),
				fmt.Sprintf("用 tdx_search_tourism（category=event）查 %s 有沒有進行中的活動。", env.arg("date", "今天")),
				"選 3 到 4 個地點，排出順路的順序，避免來回折返。",
				"對選定的地點，用它的座標呼叫 tdx_find_nearby，找最近的公車站牌、捷運或火車站與自行車站；只查選定的地點。",
			}
			if env.has("tourism_ext") {
				s = append(s, "需要營業時間、門票或交通說明時，用 tdx_get_tourism_detail（id 用搜尋結果的 id）查選定的地點。")
			}
			if env.has("bus_ext") {
				s = append(s, "景點附近若有台灣好行路線，可用 tdx_get_taiwan_trip_bus 查路線與到站時間。")
			}
			if env.has("common") {
				s = append(s, "用 tdx_get_calendar 確認當天是否為假日，假日提醒人潮與營業時間。")
			}
			return append(s, "列出行程：每個地點的停留時間、營業時間（工具有提供時）與交通方式；沒查證的資訊要說明是建議。")
		},
	},
	{
		name: "multimodal_trip_plan", title: "多段轉乘規劃",
		desc: "依使用者指定的各段運具與起訖站，逐段查詢並組合可銜接的班次",
		args: []promptArg{
			{name: "legs", desc: "各段運具與起訖站，以分號分隔，例如：公車 捷運公館站→臺北車站；高鐵 台北→左營；捷運 左營→美麗島。可附行車時間與轉乘緩衝", required: true, maxRunes: 500},
			{name: "date", desc: "日期 YYYY-MM-DD（預設今天）"},
			{name: "depart_after", desc: "第一段最早出發時間 HH:MM（預設現在）"},
		},
		requires: []string{"bus", "rail"},
		steps: func(env promptEnv) []string {
			return []string{
				fmt.Sprintf("行程各段：%s。日期 %s，第一段 %s 之後出發。", env.args["legs"], env.arg("date", env.now.Format("2006-01-02")), env.arg("depart_after", env.now.Format("15:04"))),
				"依序查每一段：鐵路用 tdx_search_rail_stations 解析站名，再用 tdx_get_rail_timetable；公車用 tdx_get_bus_schedule（今天的班次可再用 tdx_get_bus_arrivals 確認）；捷運沒有時刻表，用 tdx_get_rail_live_board（system=metro）看即時班次，或請使用者提供行車時間。",
				"下一段的 depart_after 用上一段的抵達時間加上轉乘緩衝；使用者沒給緩衝時用 10 分鐘。",
				"公車段沒有抵達時間、使用者也沒給行車時間時，先問使用者，或明確標示是估計值。",
				"一次只查一段，查完再查下一段；最後列出 1 到 3 組可銜接的班次組合，以及各段時間與總時間。",
			}
		},
	},
}

func touristSpots(env promptEnv) string {
	s := fmt.Sprintf("用 tdx_search_tourism（category=attraction、city=%s）找景點", env.args["city"])
	if v := env.args["interests"]; v != "" {
		return s + fmt.Sprintf("；依使用者的偏好（%s）用 keyword 縮小範圍。", v)
	}
	return s + "。"
}

func railTimes(env promptEnv) string {
	date := env.arg("date", "今天")
	if t := env.args["depart_after"]; t != "" {
		return fmt.Sprintf("用 tdx_get_rail_timetable 查 %s %s 之後的班次（date、depart_after）。", date, t)
	}
	return fmt.Sprintf("用 tdx_get_rail_timetable 查 %s 的班次（date）；查今天時只看還沒開的車。", date)
}

// cleanArg trims an argument and folds newlines and repeated spaces, so an
// argument cannot add lines that read as more instructions.
func cleanArg(s string, maxRunes int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 {
		maxRunes = 100
	}
	if n := len([]rune(s)); n > maxRunes {
		return "", fmt.Errorf("參數太長（%d 字，上限 %d）", n, maxRunes)
	}
	return s, nil
}

func registerPrompts(s *mcp.Server, toolsets map[string]bool, now func() time.Time) {
	for _, p := range prompts {
		ok := true
		for _, ts := range p.requires {
			ok = ok && toolsets[ts]
		}
		if !ok {
			continue
		}
		var args []*mcp.PromptArgument
		for _, a := range p.args {
			args = append(args, &mcp.PromptArgument{Name: a.name, Description: a.desc, Required: a.required})
		}
		s.AddPrompt(&mcp.Prompt{Name: p.name, Title: p.title, Description: p.desc, Arguments: args},
			func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
				text, err := renderPrompt(p, req.Params.Arguments, toolsets, now())
				if err != nil {
					return nil, err
				}
				return &mcp.GetPromptResult{
					Description: p.desc,
					Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
				}, nil
			})
	}
}

var weekdays = []string{"日", "一", "二", "三", "四", "五", "六"}

func renderPrompt(p prompt, raw map[string]string, toolsets map[string]bool, now time.Time) (string, error) {
	env := promptEnv{args: map[string]string{}, toolsets: toolsets, now: now.In(tdx.Taipei)}
	for _, a := range p.args {
		v, err := cleanArg(raw[a.name], a.maxRunes)
		if err != nil {
			return "", fmt.Errorf("%s：%w", a.name, err)
		}
		if a.required && v == "" {
			return "", fmt.Errorf("缺少參數 %s（%s）", a.name, a.desc)
		}
		env.args[a.name] = v
	}
	for k := range raw {
		if _, ok := env.args[k]; !ok {
			return "", fmt.Errorf("不認得的參數 %s", k)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s。現在是 %s（星期%s）%s，臺北時間；「今天」「明天」請依此換算成日期再查詢。\n\n請依序：\n",
		p.desc, env.now.Format("2006-01-02"), weekdays[env.now.Weekday()], env.now.Format("15:04"))
	steps := p.steps(env)
	for i, step := range steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, step)
	}
	rules := commonRules
	if strings.Contains(strings.Join(steps, ""), "tdx_get_bus_") {
		rules = append(slices.Clone(rules), busRule)
	}
	b.WriteString("\n注意：\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "- %s\n", r)
	}
	return b.String(), nil
}
