package tdxadapter

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/minchao/go-tdx"
)

// --- time ---

func formatTime(t time.Time) string {
	return t.In(tdx.Taipei).Format(time.RFC3339)
}

// normTime parses a TDX time string and returns it as RFC 3339 in Taipei
// time, or "" when it is empty or cannot be parsed.
func normTime(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	t, err := tdx.ParseTime(s)
	if err != nil {
		return ""
	}
	return formatTime(t)
}

func normTimePtr(s *string) string {
	if s == nil {
		return ""
	}
	return normTime(*s)
}

// parseDate accepts today, tomorrow or YYYY-MM-DD (Taipei time); empty
// means today.
func parseDate(s string, now time.Time) (time.Time, error) {
	today := now.In(tdx.Taipei)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, tdx.Taipei)
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case "", "today", "今天":
		return today, nil
	case "tomorrow", "明天":
		return today.AddDate(0, 0, 1), nil
	default:
		t, err := time.ParseInLocation("2006-01-02", v, tdx.Taipei)
		if err != nil {
			return time.Time{}, fmt.Errorf("日期 %q 格式錯誤：請用 today、tomorrow 或 YYYY-MM-DD", s)
		}
		return t, nil
	}
}

// parseClock parses HH:MM into minutes after midnight; empty returns -1.
// Times past midnight such as 24:30 are allowed, as in TDX timetables.
func parseClock(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return -1, nil
	}
	h, m, ok := strings.Cut(s, ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || hh < 0 || hh > 47 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("時間 %q 格式錯誤：請用 HH:MM", s)
	}
	return hh*60 + mm, nil
}

// clockMinutes parses the HH:MM prefix of a timetable time ("07:05" or
// "07:05:00"); it returns -1 when the value cannot be parsed.
func clockMinutes(s string) int {
	if len(s) > 5 {
		s = s[:5]
	}
	m, err := parseClock(s)
	if err != nil || m < 0 {
		return -1
	}
	return m
}

func formatClock(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

// --- names ---

// normName folds a name for matching: 台 → 臺, lower case, no spaces or
// common punctuation.
func normName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r == '台':
			b.WriteRune('臺')
		case unicode.IsSpace(r), r == '(', r == ')', r == '（', r == '）', r == '-', r == '_', r == '.', r == '·', r == '・':
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// --- OData ---

// odataString quotes s as an OData string literal.
func odataString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// validID reports whether s looks like a TDX identifier or route name
// that is safe to put in a $filter: bounded length, no quotes or control
// characters.
func validID(s string) bool {
	if s == "" || len([]rune(s)) > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\'' || r == '"' || r == '\\' {
			return false
		}
	}
	return true
}

// --- output ---

func clampLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	return min(limit, max)
}

// fitOutput trims a slice inside out with a binary search so the JSON stays
// within maxBytes. markTruncated runs before sizing so the flag and hint
// count toward the budget.
func fitOutput[T any](maxBytes int, out *T, count func() int, shrink func(n int), markTruncated func()) {
	if maxBytes <= 0 {
		return
	}
	b, err := json.Marshal(out)
	if err != nil || len(b) <= maxBytes {
		return
	}
	n := count()
	if n == 0 {
		return
	}
	markTruncated()
	lo, hi, best := 0, n-1, 0
	for lo <= hi {
		mid := lo + (hi-lo)/2
		shrink(mid)
		if b, err := json.Marshal(out); err == nil && len(b) <= maxBytes {
			best = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	shrink(best)
}

// candidates formats up to n names for an error message.
func candidates(names []string, n int) string {
	if len(names) > n {
		names = names[:n]
	}
	return strings.Join(names, "、")
}
