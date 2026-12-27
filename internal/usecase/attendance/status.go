package attendance

import (
	"time"
	_ "time/tzdata" // WIB must resolve even on minimal images

	attendancedomain "limen/internal/domain/attendance"
)

// Reasons reported when a scan is not recorded.
const (
	ReasonAlreadyRecorded = "ALREADY_RECORDED"
	ReasonNonSchoolDay    = "NON_SCHOOL_DAY"
	ReasonAfterCutoff     = "AFTER_CUTOFF"
	ReasonNotStudent      = "NOT_STUDENT"
	ReasonUserInactive    = "USER_INACTIVE"
	ReasonDisabled        = "DISABLED"
	ReasonSaveFailed      = "SAVE_FAILED"
)

// Rules are the schedule parameters, all as wall-clock values in Loc.
type Rules struct {
	Loc          *time.Location
	FirstEntry   time.Time // only the clock part is used
	ToleranceMin int
	AbsentCutoff time.Time // only the clock part is used
}

func clockOn(day time.Time, clock time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, loc)
}

// Classify decides the status of the first scan of the day.
// It returns afterCutoff=true when the scan must not create a record.
func (r Rules) Classify(at time.Time) (status attendancedomain.AttendanceStatus, lateMinutes int, afterCutoff bool) {
	local := at.In(r.Loc).Truncate(time.Second)
	entry := clockOn(local, r.FirstEntry, r.Loc)
	limit := entry.Add(time.Duration(r.ToleranceMin) * time.Minute)
	cutoff := clockOn(local, r.AbsentCutoff, r.Loc)
	if !local.Before(cutoff) {
		return attendancedomain.AttendanceStatusAbsent, 0, true
	}
	if !local.After(limit) {
		return attendancedomain.AttendanceStatusPresent, 0, false
	}
	return attendancedomain.AttendanceStatusLate, int(local.Sub(entry) / time.Minute), false
}

// DateOf returns the attendance date of an instant: the calendar day in Loc,
// as midnight UTC so it carries no zone and maps to a SQL date unchanged.
func (r Rules) DateOf(at time.Time) time.Time {
	l := at.In(r.Loc)
	return CalendarDate(l.Year(), l.Month(), l.Day())
}

// CalendarDate is a zone-free date (midnight UTC).
func CalendarDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
