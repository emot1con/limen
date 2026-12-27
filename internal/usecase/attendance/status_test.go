package attendance

import (
	"testing"
	"time"

	attendancedomain "limen/internal/domain/attendance"
)

func TestClassify(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	clock := func(s string) time.Time { v, _ := time.Parse("15:04", s); return v }
	r := Rules{Loc: loc, FirstEntry: clock("07:00"), ToleranceMin: 15, AbsentCutoff: clock("15:00")}
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 28, h, m, s, 0, loc) }
	cases := []struct {
		name   string
		at     time.Time
		status attendancedomain.AttendanceStatus
		late   int
		after  bool
	}{
		{"exact entry", at(7, 0, 0), attendancedomain.AttendanceStatusPresent, 0, false},
		{"before entry", at(6, 40, 0), attendancedomain.AttendanceStatusPresent, 0, false},
		{"exact tolerance", at(7, 15, 0), attendancedomain.AttendanceStatusPresent, 0, false},
		{"one second after", at(7, 15, 1), attendancedomain.AttendanceStatusLate, 15, false},
		{"07.20", at(7, 20, 0), attendancedomain.AttendanceStatusLate, 20, false},
		{"after cutoff", at(15, 0, 0), attendancedomain.AttendanceStatusAbsent, 0, true},
	}
	for _, c := range cases {
		got, late, after := r.Classify(c.at.UTC())
		if got != c.status || late != c.late || after != c.after {
			t.Errorf("%s: got %s %d %v", c.name, got, late, after)
		}
	}
}

func TestDateOf(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	r := Rules{Loc: loc}
	// 23:30 UTC on the 27th is already the 28th in WIB
	got := r.DateOf(time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC))
	if got.Format("2006-01-02") != "2026-12-28" || got.Hour() != 0 {
		t.Fatalf("%v", got)
	}
}
