package tdxadapter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/minchao/go-tdx-mcp/internal/catalog"
)

// City is a TDX city or county code with its standard Chinese name.
type City struct {
	Code string `json:"code"`
	Name string `json:"name"`
	En   string `json:"name_en"`
}

var cities = []struct {
	City
	aliases []string
}{
	{City{"Taipei", "臺北市", "Taipei City"}, []string{"臺北", "北市"}},
	{City{"NewTaipei", "新北市", "New Taipei City"}, []string{"新北", "臺北縣"}},
	{City{"Taoyuan", "桃園市", "Taoyuan City"}, []string{"桃園", "桃園縣"}},
	{City{"Taichung", "臺中市", "Taichung City"}, []string{"臺中", "中市", "臺中縣"}},
	{City{"Tainan", "臺南市", "Tainan City"}, []string{"臺南", "南市", "臺南縣"}},
	{City{"Kaohsiung", "高雄市", "Kaohsiung City"}, []string{"高雄", "高市", "高雄縣"}},
	{City{"Keelung", "基隆市", "Keelung City"}, []string{"基隆"}},
	{City{"Hsinchu", "新竹市", "Hsinchu City"}, []string{"竹市"}},
	{City{"HsinchuCounty", "新竹縣", "Hsinchu County"}, []string{"竹縣"}},
	{City{"MiaoliCounty", "苗栗縣", "Miaoli County"}, []string{"苗栗"}},
	{City{"ChanghuaCounty", "彰化縣", "Changhua County"}, []string{"彰化"}},
	{City{"NantouCounty", "南投縣", "Nantou County"}, []string{"南投"}},
	{City{"YunlinCounty", "雲林縣", "Yunlin County"}, []string{"雲林"}},
	{City{"Chiayi", "嘉義市", "Chiayi City"}, nil},
	{City{"ChiayiCounty", "嘉義縣", "Chiayi County"}, nil},
	{City{"PingtungCounty", "屏東縣", "Pingtung County"}, []string{"屏東"}},
	{City{"YilanCounty", "宜蘭縣", "Yilan County"}, []string{"宜蘭"}},
	{City{"HualienCounty", "花蓮縣", "Hualien County"}, []string{"花蓮"}},
	{City{"TaitungCounty", "臺東縣", "Taitung County"}, []string{"臺東"}},
	{City{"KinmenCounty", "金門縣", "Kinmen County"}, []string{"金門"}},
	{City{"PenghuCounty", "澎湖縣", "Penghu County"}, []string{"澎湖"}},
	{City{"LienchiangCounty", "連江縣", "Lienchiang County"}, []string{"連江", "馬祖"}},
}

// ambiguousCities are names shared by a city and a county.
var ambiguousCities = map[string][]string{
	normName("新竹"): {"Hsinchu", "HsinchuCounty"},
	normName("嘉義"): {"Chiayi", "ChiayiCounty"},
}

var cityIndex = func() map[string]City {
	m := make(map[string]City)
	for _, c := range cities {
		m[normName(c.Code)] = c.City
		m[normName(c.Name)] = c.City
		m[normName(c.En)] = c.City
		for _, a := range c.aliases {
			m[normName(a)] = c.City
		}
	}
	return m
}()

// Cities returns all supported cities and counties.
func Cities() []City {
	out := make([]City, len(cities))
	for i, c := range cities {
		out[i] = c.City
	}
	return out
}

func cityByCode(code string) City {
	for _, c := range cities {
		if c.Code == code {
			return c.City
		}
	}
	return City{Code: code, Name: code, En: code}
}

// ResolveCity maps a Chinese or English name, alias or code to a city.
func ResolveCity(name string) (City, error) {
	key := normName(name)
	if key == "" {
		return City{}, fmt.Errorf("請指定縣市（例如 臺北市、新北市、Taipei）")
	}
	if c, ok := cityIndex[key]; ok {
		return c, nil
	}
	if codes, ok := ambiguousCities[key]; ok {
		var opts []string
		for _, code := range codes {
			c := cityByCode(code)
			opts = append(opts, fmt.Sprintf("%s(%s)", c.Name, c.Code))
		}
		return City{}, fmt.Errorf("「%s」有歧義，請指定：%s", name, strings.Join(opts, "、"))
	}
	return City{}, fmt.Errorf("找不到縣市「%s」；可用的縣市：%s", name, cityList())
}

func cityList() string {
	var names []string
	for _, c := range cities {
		names = append(names, c.Name)
	}
	return strings.Join(names, "、")
}

// MetroSystem is a TDX RailSystem code.
type MetroSystem struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

var metroSystems = []struct {
	MetroSystem
	aliases []string
}{
	{MetroSystem{"TRTC", "臺北捷運"}, []string{"北捷", "臺北捷運"}},
	{MetroSystem{"KRTC", "高雄捷運"}, []string{"高捷"}},
	{MetroSystem{"TYMC", "桃園捷運"}, []string{"桃捷", "機場捷運", "機捷", "桃園機場捷運"}},
	{MetroSystem{"TMRT", "臺中捷運"}, []string{"中捷"}},
	{MetroSystem{"KLRT", "高雄輕軌"}, []string{"高雄環狀輕軌"}},
	{MetroSystem{"NTDLRT", "淡海輕軌"}, nil},
	{MetroSystem{"TRTCMG", "貓空纜車"}, []string{"貓纜"}},
	{MetroSystem{"NTMC", "新北捷運"}, []string{"環狀線"}},
	{MetroSystem{"NTALRT", "安坑輕軌"}, nil},
	{MetroSystem{"NTRT", "新北輕軌"}, nil},
}

var metroIndex = func() map[string]MetroSystem {
	m := make(map[string]MetroSystem)
	for _, s := range metroSystems {
		m[normName(s.Code)] = s.MetroSystem
		m[normName(s.Name)] = s.MetroSystem
		for _, a := range s.aliases {
			m[normName(a)] = s.MetroSystem
		}
	}
	return m
}()

// metroEndpoint returns the systems a metro endpoint accepts, from the
// RailSystem enum of /v2/Rail/Metro/{endpoint}/{RailSystem} in the spec.
func metroEndpoint(endpoint string) []string {
	return catalog.Enum("/v2/Rail/Metro/"+endpoint+"/{RailSystem}", "RailSystem")
}

// ResolveMetroSystem maps a name, alias or code to a metro system that the
// endpoint supports.
func ResolveMetroSystem(name, endpoint string) (MetroSystem, error) {
	key := normName(name)
	if key == "" {
		return MetroSystem{}, fmt.Errorf("請指定捷運系統 rail_system（例如 TRTC、北捷、高捷）；可用的系統：%s", metroList(endpoint))
	}
	s, ok := metroIndex[key]
	if !ok {
		s, ok = metroIndex[key+"捷運"]
	}
	if !ok {
		return MetroSystem{}, fmt.Errorf("找不到捷運系統「%s」；可用的系統：%s", name, metroList(endpoint))
	}
	if supported := metroEndpoint(endpoint); supported != nil && !slices.Contains(supported, s.Code) {
		return MetroSystem{}, fmt.Errorf("%s(%s) 沒有提供這項資料；支援的系統：%s", s.Name, s.Code, metroList(endpoint))
	}
	return s, nil
}

func metroList(endpoint string) string {
	var out []string
	for _, s := range metroSystems {
		if supported := metroEndpoint(endpoint); supported == nil || slices.Contains(supported, s.Code) {
			out = append(out, fmt.Sprintf("%s(%s)", s.Name, s.Code))
		}
	}
	return strings.Join(out, "、")
}
