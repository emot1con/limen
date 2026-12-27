package attendance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	attendancedomain "limen/internal/domain/attendance"
	auditdomain "limen/internal/domain/audit"
	userdomain "limen/internal/domain/user"
	settingsuc "limen/internal/usecase/settings"
)

type SettingsProvider interface {
	Get(ctx context.Context) (settingsuc.Output, error)
}

type Deps struct {
	Enabled     bool
	StartDate   string // YYYY-MM-DD, first day the absentee job may fill
	Settings    SettingsProvider
	Users       userdomain.UserRepository
	Students    academicdomain.StudentRepository
	Classes     academicdomain.ClassRepository
	Holidays    attendancedomain.HolidayRepository
	CheckIn     attendancedomain.CheckInRecorder
	Records     attendancedomain.AttendanceRecordRepository
	Events      attendancedomain.AttendanceEventRepository
	Corrections attendancedomain.AttendanceCorrectionRepository
	Query       attendancedomain.RecordQueryRepository
	Audit       auditdomain.AuditLogRepository
	Logger      *logrus.Logger
	Now         func() time.Time
}

type UseCase struct {
	Deps
	lastAbsentDate time.Time
}

func NewUseCase(d Deps) *UseCase {
	if d.Logger == nil {
		d.Logger = logrus.StandardLogger()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &UseCase{Deps: d}
}

// ScanResult is the "attendance" object added to an identify response.
type ScanResult struct {
	Recorded    bool       `json:"recorded"`
	Duplicate   bool       `json:"duplicate"`
	Status      string     `json:"status,omitempty"`
	Date        string     `json:"date,omitempty"`
	CheckInAt   *time.Time `json:"checkInAt"`
	LateMinutes int        `json:"lateMinutes"`
	Reason      *string    `json:"reason"`
}

func (r ScanResult) Map() map[string]any {
	var m map[string]any
	b, _ := json.Marshal(r)
	_ = json.Unmarshal(b, &m)
	return m
}

func reason(code string) *string { return &code }

func (uc *UseCase) rules(ctx context.Context) (Rules, error) {
	s, err := uc.Settings.Get(ctx)
	if err != nil {
		return Rules{}, err
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		loc, _ = time.LoadLocation("Asia/Jakarta")
	}
	entry, err := time.Parse("15:04", s.FirstEntryTime)
	if err != nil {
		return Rules{}, err
	}
	cutoff, err := time.Parse("15:04", s.AbsentCutoffTime)
	if err != nil {
		cutoff, _ = time.Parse("15:04", "15:00")
	}
	return Rules{Loc: loc, FirstEntry: entry, ToleranceMin: s.LateToleranceMinutes, AbsentCutoff: cutoff}, nil
}

// RecordScan turns an identified fingerprint into attendance. It never returns
// an error: failures are reported as reason SAVE_FAILED so the gate can show them.
func (uc *UseCase) RecordScan(ctx context.Context, userID, deviceID string, receivedAt time.Time, score any) ScanResult {
	if !uc.Enabled {
		return ScanResult{Reason: reason(ReasonDisabled)}
	}
	fail := func(err error) ScanResult {
		uc.Logger.WithError(err).WithField("user_id", userID).Error("attendance scan save failed")
		return ScanResult{Reason: reason(ReasonSaveFailed)}
	}
	user, err := uc.Users.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return ScanResult{Reason: reason(ReasonNotStudent)}
		}
		return fail(err)
	}
	if user.Status != userdomain.StatusActive {
		return ScanResult{Reason: reason(ReasonUserInactive)}
	}
	if _, err := uc.Students.FindByUserID(ctx, userID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return ScanResult{Reason: reason(ReasonNotStudent)}
		}
		return fail(err)
	}
	rules, err := uc.rules(ctx)
	if err != nil {
		return fail(err)
	}
	date := rules.DateOf(receivedAt)
	payload, _ := json.Marshal(map[string]any{"score": score})
	event := attendancedomain.AttendanceEvent{
		DeviceID: deviceID, Identifier: userID, SubjectUserID: &userID,
		EventType: attendancedomain.AttendanceEventCheckIn, OccurredAt: receivedAt, ReceivedAt: uc.Now(), RawPayload: payload,
	}
	base := ScanResult{Date: date.Format("2006-01-02")}

	schoolDay, err := uc.Holidays.IsSchoolDay(ctx, date)
	if err != nil {
		return fail(err)
	}
	status, late, afterCutoff := rules.Classify(receivedAt)
	if !schoolDay || afterCutoff {
		if err := uc.CheckIn.AppendEvent(ctx, event); err != nil {
			return fail(err)
		}
		code := ReasonAfterCutoff
		if !schoolDay {
			code = ReasonNonSchoolDay
		}
		base.Reason = &code
		return base
	}

	latePtr := &late
	if status == attendancedomain.AttendanceStatusPresent {
		latePtr = nil
	}
	res, err := uc.CheckIn.RecordCheckIn(ctx, event, attendancedomain.AttendanceRecord{
		SubjectUserID: userID, SubjectType: attendancedomain.SubjectTypeStudent, AttendanceDate: date,
		CheckInAt: &receivedAt, Status: status, Source: attendancedomain.AttendanceSourceDevice,
		CheckInDeviceID: &deviceID, LateMinutes: latePtr,
	})
	if err != nil {
		return fail(err)
	}
	out := ScanResult{
		Recorded: res.Created, Duplicate: !res.Created, Status: string(res.Record.Status),
		Date: base.Date, CheckInAt: res.Record.CheckInAt,
	}
	if res.Record.LateMinutes != nil {
		out.LateMinutes = *res.Record.LateMinutes
	}
	if !res.Created {
		out.Reason = reason(ReasonAlreadyRecorded)
	}
	return out
}

// ---- manual fill ----

type Actor struct {
	UserID  string
	IsAdmin bool
}

// canManage: admin, or the homeroom teacher of the student's class.
func (uc *UseCase) canManage(ctx context.Context, actor Actor, studentUserID string) error {
	if actor.IsAdmin {
		return nil
	}
	st, err := uc.Students.FindByUserID(ctx, studentUserID)
	if err != nil {
		return err
	}
	if st.ClassID == nil {
		return domain.ErrForbidden
	}
	class, err := uc.Classes.FindByID(ctx, *st.ClassID)
	if err != nil {
		return err
	}
	if class.HomeroomTeacherUserID == nil || *class.HomeroomTeacherUserID != actor.UserID {
		return domain.ErrForbidden
	}
	return nil
}

// FillManual records izin/sakit for a day with no record yet; otherwise ErrAlreadyExists.
func (uc *UseCase) FillManual(ctx context.Context, actor Actor, studentUserID string, date time.Time, status attendancedomain.AttendanceStatus, note *string) (attendancedomain.AttendanceRecord, error) {
	if status != attendancedomain.AttendanceStatusExcused && status != attendancedomain.AttendanceStatusSick {
		return attendancedomain.AttendanceRecord{}, domain.ErrInvalid
	}
	rules, err := uc.rules(ctx)
	if err != nil {
		return attendancedomain.AttendanceRecord{}, err
	}
	date = CalendarDate(date.Year(), date.Month(), date.Day())
	if date.After(rules.DateOf(uc.Now())) {
		return attendancedomain.AttendanceRecord{}, domain.ErrInvalid
	}
	if err := uc.canManage(ctx, actor, studentUserID); err != nil {
		return attendancedomain.AttendanceRecord{}, err
	}
	rec := attendancedomain.AttendanceRecord{
		SubjectUserID: studentUserID, SubjectType: attendancedomain.SubjectTypeStudent, AttendanceDate: date,
		Status: status, Source: attendancedomain.AttendanceSourceManual, Note: trim(note), CreatedBy: &actor.UserID, UpdatedBy: &actor.UserID,
	}
	id, err := uc.Records.Create(ctx, rec)
	if err != nil {
		if isUnique(err) {
			return attendancedomain.AttendanceRecord{}, domain.ErrAlreadyExists
		}
		return attendancedomain.AttendanceRecord{}, err
	}
	return uc.Records.FindByID(ctx, id)
}

// ---- reads ----

func (uc *UseCase) List(ctx context.Context, f attendancedomain.RecordFilter, page, pageSize int) ([]attendancedomain.RecordView, int64, error) {
	return uc.Query.ListRecords(ctx, f, pageSize, (page-1)*pageSize)
}

type Detail struct {
	Record      attendancedomain.AttendanceRecord
	Events      []attendancedomain.AttendanceEvent
	Corrections []attendancedomain.AttendanceCorrection
}

func (uc *UseCase) Detail(ctx context.Context, id string) (Detail, error) {
	rec, err := uc.Records.FindByID(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	rules, err := uc.rules(ctx)
	if err != nil {
		return Detail{}, err
	}
	from := time.Date(rec.AttendanceDate.Year(), rec.AttendanceDate.Month(), rec.AttendanceDate.Day(), 0, 0, 0, 0, rules.Loc)
	events, err := uc.Events.ListBySubjectUserID(ctx, rec.SubjectUserID, from, from.AddDate(0, 0, 1))
	if err != nil {
		return Detail{}, err
	}
	corr, err := uc.Corrections.ListByRecordID(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Record: rec, Events: events, Corrections: corr}, nil
}

// ---- corrections ----

func (uc *UseCase) ListCorrections(ctx context.Context, actor Actor, status attendancedomain.CorrectionStatus) ([]attendancedomain.AttendanceCorrection, error) {
	homeroom := ""
	if !actor.IsAdmin {
		homeroom = actor.UserID
	}
	return uc.Query.ListCorrections(ctx, status, homeroom)
}

func (uc *UseCase) RequestCorrection(ctx context.Context, actor Actor, recordID string, newStatus attendancedomain.AttendanceStatus, reason string) (attendancedomain.AttendanceCorrection, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || !validStatus(newStatus) {
		return attendancedomain.AttendanceCorrection{}, domain.ErrInvalid
	}
	rec, err := uc.Records.FindByID(ctx, recordID)
	if err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	if err := uc.canManage(ctx, actor, rec.SubjectUserID); err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	if rec.Status == newStatus {
		return attendancedomain.AttendanceCorrection{}, domain.ErrInvalid
	}
	existing, err := uc.Corrections.ListByRecordID(ctx, recordID)
	if err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	for _, c := range existing {
		if c.Status == attendancedomain.CorrectionStatusPending {
			return attendancedomain.AttendanceCorrection{}, domain.ErrAlreadyExists
		}
	}
	old := rec.Status
	id, err := uc.Corrections.Create(ctx, attendancedomain.AttendanceCorrection{
		AttendanceRecordID: recordID, RequestedBy: actor.UserID, Reason: reason,
		OldStatus: &old, NewStatus: newStatus, Status: attendancedomain.CorrectionStatusPending,
	})
	if err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	uc.audit(ctx, actor.UserID, id, "attendance_correction.request", nil, map[string]any{"recordId": recordID, "newStatus": newStatus, "reason": reason})
	return uc.Corrections.FindByID(ctx, id)
}

func (uc *UseCase) Review(ctx context.Context, adminID, correctionID string, approve bool, reviewNote string) (attendancedomain.AttendanceCorrection, error) {
	reviewNote = strings.TrimSpace(reviewNote)
	if !approve && reviewNote == "" {
		return attendancedomain.AttendanceCorrection{}, domain.ErrInvalid
	}
	c, err := uc.Corrections.FindByID(ctx, correctionID)
	if err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	now := uc.Now()
	c.Status = attendancedomain.CorrectionStatusRejected
	action := "attendance_correction.reject"
	if approve {
		c.Status = attendancedomain.CorrectionStatusApproved
		action = "attendance_correction.approve"
	}
	if reviewNote != "" {
		c.ReviewNote = &reviewNote
	}
	c.ReviewedBy, c.ReviewedAt = &adminID, &now
	if err := uc.Query.ApplyCorrection(ctx, c); err != nil {
		return attendancedomain.AttendanceCorrection{}, err
	}
	uc.audit(ctx, adminID, correctionID, action,
		map[string]any{"status": c.OldStatus}, map[string]any{"status": c.NewStatus, "reviewNote": reviewNote, "recordId": c.AttendanceRecordID})
	return uc.Corrections.FindByID(ctx, correctionID)
}

func (uc *UseCase) audit(ctx context.Context, actor, entityID, action string, before, after any) {
	if uc.Audit == nil {
		return
	}
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	if err := uc.Audit.Append(ctx, auditdomain.AuditLog{ActorUserID: &actor, EntityType: "attendance_correction", EntityID: entityID, Action: action, BeforeData: b, AfterData: a}); err != nil {
		uc.Logger.WithError(err).Warn("attendance audit append failed")
	}
}

// ---- absentee job ----

// RunAbsentees marks students without a record as alpa for every school day that
// is past its cutoff, starting from the activation date. Safe to run repeatedly.
func (uc *UseCase) RunAbsentees(ctx context.Context) error {
	if !uc.Enabled {
		return nil
	}
	rules, err := uc.rules(ctx)
	if err != nil {
		return err
	}
	now := uc.Now().In(rules.Loc)
	today := rules.DateOf(now)
	start := today
	if uc.StartDate != "" {
		if d, perr := time.Parse("2006-01-02", uc.StartDate); perr == nil {
			start = d
		}
	}
	if !uc.lastAbsentDate.IsZero() && uc.lastAbsentDate.After(start) {
		start = uc.lastAbsentDate
	}
	for d := start; !d.After(today); d = d.AddDate(0, 0, 1) {
		if d.Equal(today) && now.Before(clockOn(today, rules.AbsentCutoff, rules.Loc)) {
			break
		}
		done, err := uc.absenteesFor(ctx, rules, d)
		if err != nil {
			return err
		}
		if done && !d.Equal(today) {
			uc.lastAbsentDate = d.AddDate(0, 0, 1)
		}
	}
	return nil
}

// absenteesFor returns done=false when another instance holds the lock.
func (uc *UseCase) absenteesFor(ctx context.Context, rules Rules, day time.Time) (bool, error) {
	ok, err := uc.Holidays.IsSchoolDay(ctx, day)
	if err != nil || !ok {
		return true, err
	}
	// event times are instants: the school day is midnight-to-midnight in Loc
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, rules.Loc)
	n, err := uc.CheckIn.CountCheckInEvents(ctx, from, from.AddDate(0, 0, 1))
	if err != nil {
		return false, err
	}
	if n == 0 {
		uc.Logger.WithField("date", day.Format("2006-01-02")).Warn("no gate scans today; skipping alpa job (device or network down?)")
		return true, nil
	}
	inserted, skipped, err := uc.CheckIn.InsertAbsentees(ctx, day)
	if err != nil {
		return false, err
	}
	if skipped {
		return false, nil
	}
	if inserted > 0 {
		uc.Logger.WithFields(logrus.Fields{"date": day.Format("2006-01-02"), "count": inserted}).Info("alpa records created")
	}
	return true, nil
}

func validStatus(s attendancedomain.AttendanceStatus) bool {
	switch s {
	case attendancedomain.AttendanceStatusPresent, attendancedomain.AttendanceStatusLate, attendancedomain.AttendanceStatusExcused, attendancedomain.AttendanceStatusSick, attendancedomain.AttendanceStatusAbsent:
		return true
	}
	return false
}

func trim(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func isUnique(err error) bool {
	m := err.Error()
	return strings.Contains(m, "23505") || strings.Contains(m, "duplicate key")
}
