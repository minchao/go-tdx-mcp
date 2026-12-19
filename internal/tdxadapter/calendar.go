package tdxadapter

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tdx "github.com/minchao/go-tdx"
)

// CalendarInput is the input of tdx_get_calendar.
type CalendarInput struct {
	Year  int `json:"year,omitempty" jsonschema:"Year, e.g. 2027 (default this year)"`
	Month int `json:"month,omitempty" jsonschema:"Month 1–12; omit for the whole year"`
}

// CalendarDay is a holiday, a make-up workday or another named day.
type CalendarDay struct {
	Date    string `json:"date"`
	Weekday string `json:"weekday"`
	Name    string `json:"name,omitempty"`
	Holiday bool   `json:"holiday"`
}

// LongHoliday is a run of 3 or more days off.
type LongHoliday struct {
	Start string   `json:"start"`
	End   string   `json:"end"`
	Days  int      `json:"days"`
	Names []string `json:"names,omitempty"`
}

// CalendarOutput is the output of tdx_get_calendar.
type CalendarOutput struct {
	RetrievedAt    string        `json:"retrieved_at"`
	Year           int           `json:"year"`
	Month          int           `json:"month,omitempty"`
	Holidays       []CalendarDay `json:"holidays"`
	MakeupWorkdays []CalendarDay `json:"makeup_workdays,omitempty"`
	LongHolidays   []LongHoliday `json:"long_holidays,omitempty"`
	Notes          []string      `json:"notes,omitempty"`
}

var weekdayNames = [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}

// Calendar implements tdx_get_calendar.
func (c *Client) Calendar(ctx context.Context, in CalendarInput) (CalendarOutput, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return CalendarOutput{}, err
	}
	thisYear := c.now().In(tdx.Taipei).Year()
	year := in.Year
	if year == 0 {
		year = thisYear
	}
	if year < 2000 || year > thisYear+1 {
		return CalendarOutput{}, fmt.Errorf("year 必須介於 2000 與 %d 之間", thisYear+1)
	}
	if in.Month < 0 || in.Month > 12 {
		return CalendarOutput{}, fmt.Errorf("month 必須是 1–12")
	}
	if err := c.require(ctx, "", calendarKey(year)); err != nil {
		return CalendarOutput{}, err
	}
	days, err := c.calendar(ctx, year)
	if err != nil {
		return CalendarOutput{}, err
	}
	if len(days) == 0 {
		return CalendarOutput{}, fmt.Errorf("TDX 還沒有 %d 年的行事曆", year)
	}
	all := make([]calendarDay, 0, len(days))
	for _, d := range days {
		all = append(all, d)
	}
	slices.SortFunc(all, func(a, b calendarDay) int { return strings.Compare(a.Date, b.Date) })
	inMonth := func(date string) bool { return in.Month == 0 || date[5:7] == fmt.Sprintf("%02d", in.Month) }

	out := CalendarOutput{RetrievedAt: c.retrievedAt(), Year: year, Month: in.Month, Holidays: []CalendarDay{}}
	for _, d := range all {
		if !inMonth(d.Date) {
			continue
		}
		weekend := d.Weekday == 0 || d.Weekday == 6
		switch {
		case weekend && d.Workday:
			out.MakeupWorkdays = append(out.MakeupWorkdays, CalendarDay{Date: d.Date, Weekday: weekdayNames[d.Weekday], Name: d.Event})
		case d.Event != "":
			// Named days: national holidays, and observances that are not days off.
			out.Holidays = append(out.Holidays, CalendarDay{Date: d.Date, Weekday: weekdayNames[d.Weekday], Name: d.Event, Holiday: d.Holiday})
		case d.Holiday && !weekend:
			out.Holidays = append(out.Holidays, CalendarDay{Date: d.Date, Weekday: weekdayNames[d.Weekday], Name: "放假", Holiday: true})
		}
	}
	// Long holidays: consecutive IsLongHoliday days, kept when they touch the month.
	for i := 0; i < len(all); {
		if !all[i].Long {
			i++
			continue
		}
		j := i
		var names []string
		for ; j < len(all) && all[j].Long; j++ {
			if all[j].Event != "" && !slices.Contains(names, all[j].Event) {
				names = append(names, all[j].Event)
			}
		}
		if in.Month == 0 || inMonth(all[i].Date) || inMonth(all[j-1].Date) {
			out.LongHolidays = append(out.LongHolidays, LongHoliday{Start: all[i].Date, End: all[j-1].Date, Days: j - i, Names: names})
		}
		i = j
	}
	if !slices.ContainsFunc(out.Holidays, func(d CalendarDay) bool { return d.Holiday }) && len(out.LongHolidays) == 0 {
		out.Notes = append(out.Notes, "這段期間沒有國定假日")
	}
	return out, nil
}
