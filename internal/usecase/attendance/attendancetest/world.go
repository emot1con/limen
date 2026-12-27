// Package attendancetest provides in-memory fakes of the attendance
// repositories so use case and handler tests can run without a database.
package attendancetest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	attendancedomain "limen/internal/domain/attendance"
	auditdomain "limen/internal/domain/audit"
	userdomain "limen/internal/domain/user"
	attendanceuc "limen/internal/usecase/attendance"
	settingsuc "limen/internal/usecase/settings"
)

const day = "2006-01-02"

// World is the shared in-memory state behind every fake repository.
type World struct {
	mu sync.Mutex

	Now         time.Time
	Settings    settingsuc.Output
	Users       map[string]userdomain.User
	Students    map[string]academicdomain.Student
	Classes     map[string]academicdomain.Class
	Records     map[string]attendancedomain.AttendanceRecord
	Events      []attendancedomain.AttendanceEvent
	Corrections map[string]attendancedomain.AttendanceCorrection
	HolidaySet  map[string]attendancedomain.Holiday
	AuditLogs   []auditdomain.AuditLog

	SchoolDay    bool  // IsSchoolDay result when the date is not a holiday
	FailCheckIn  error // returned by RecordCheckIn/AppendEvent
	FailSettings error
	LockHeld     bool // InsertAbsentees reports skipped
	seq          int
}

func NewWorld() *World {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	return &World{
		Now:         time.Date(2026, 12, 28, 8, 0, 0, 0, loc), // Monday
		Settings:    settingsuc.Output{FirstEntryTime: "07:00", Timezone: "Asia/Jakarta", LateToleranceMinutes: 15, AbsentCutoffTime: "15:00"},
		Users:       map[string]userdomain.User{},
		Students:    map[string]academicdomain.Student{},
		Classes:     map[string]academicdomain.Class{},
		Records:     map[string]attendancedomain.AttendanceRecord{},
		Corrections: map[string]attendancedomain.AttendanceCorrection{},
		HolidaySet:  map[string]attendancedomain.Holiday{},
		SchoolDay:   true,
	}
}

// AddStudent registers an active student user in class (class created on demand).
func (w *World) AddStudent(id, classID string) {
	w.Users[id] = userdomain.User{ID: id, FullName: "Student " + id, Status: userdomain.StatusActive}
	c := classID
	w.Students[id] = academicdomain.Student{UserID: id, ClassID: &c}
	if _, ok := w.Classes[classID]; !ok {
		w.Classes[classID] = academicdomain.Class{ID: classID, Name: "Class " + classID}
	}
}

func (w *World) SetHomeroom(classID, teacherID string) {
	c := w.Classes[classID]
	c.HomeroomTeacherUserID = &teacherID
	w.Classes[classID] = c
}

// Deps builds attendance use case dependencies on top of the world.
func (w *World) Deps(enabled bool) attendanceuc.Deps {
	return attendanceuc.Deps{
		Enabled:     enabled,
		Settings:    settingsFake{w},
		Users:       usersFake{w: w},
		Students:    studentsFake{w: w},
		Classes:     classesFake{w: w},
		Holidays:    HolidaysFake{w},
		CheckIn:     checkInFake{w},
		Records:     recordsFake{w},
		Events:      eventsFake{w},
		Corrections: correctionsFake{w},
		Query:       queryFake{w},
		Audit:       auditFake{w},
		Now:         func() time.Time { return w.Now },
	}
}

func (w *World) UseCase(enabled bool) *attendanceuc.UseCase {
	return attendanceuc.NewUseCase(w.Deps(enabled))
}

func (w *World) nextID(prefix string) string {
	w.seq++
	return fmt.Sprintf("%s-%d", prefix, w.seq)
}

type settingsFake struct{ w *World }

func (f settingsFake) Get(context.Context) (settingsuc.Output, error) {
	return f.w.Settings, f.w.FailSettings
}

type usersFake struct {
	userdomain.UserRepository
	w *World
}

func (f usersFake) FindByID(_ context.Context, id string) (userdomain.User, error) {
	u, ok := f.w.Users[id]
	if !ok {
		return userdomain.User{}, domain.ErrNotFound
	}
	return u, nil
}

type studentsFake struct {
	academicdomain.StudentRepository
	w *World
}

func (f studentsFake) FindByUserID(_ context.Context, id string) (academicdomain.Student, error) {
	s, ok := f.w.Students[id]
	if !ok {
		return academicdomain.Student{}, domain.ErrNotFound
	}
	return s, nil
}

type classesFake struct {
	academicdomain.ClassRepository
	w *World
}

func (f classesFake) FindByID(_ context.Context, id string) (academicdomain.Class, error) {
	c, ok := f.w.Classes[id]
	if !ok {
		return academicdomain.Class{}, domain.ErrNotFound
	}
	return c, nil
}

// HolidaysFake implements attendancedomain.HolidayRepository.
type HolidaysFake struct{ W *World }

func (f HolidaysFake) Create(_ context.Context, h attendancedomain.Holiday) error {
	k := h.Date.Format(day)
	if _, ok := f.W.HolidaySet[k]; ok {
		return domain.ErrAlreadyExists
	}
	f.W.HolidaySet[k] = h
	return nil
}

func (f HolidaysFake) Delete(_ context.Context, d time.Time) error {
	k := d.Format(day)
	if _, ok := f.W.HolidaySet[k]; !ok {
		return domain.ErrNotFound
	}
	delete(f.W.HolidaySet, k)
	return nil
}

func (f HolidaysFake) List(_ context.Context, year int) ([]attendancedomain.Holiday, error) {
	var out []attendancedomain.Holiday
	for _, h := range f.W.HolidaySet {
		if year == 0 || h.Date.Year() == year {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}

func (f HolidaysFake) IsSchoolDay(_ context.Context, d time.Time) (bool, error) {
	if _, ok := f.W.HolidaySet[d.Format(day)]; ok {
		return false, nil
	}
	return f.W.SchoolDay, nil
}

type checkInFake struct{ w *World }

func (f checkInFake) AppendEvent(_ context.Context, e attendancedomain.AttendanceEvent) error {
	if f.w.FailCheckIn != nil {
		return f.w.FailCheckIn
	}
	f.w.Events = append(f.w.Events, e)
	return nil
}

func (f checkInFake) RecordCheckIn(ctx context.Context, e attendancedomain.AttendanceEvent, rec attendancedomain.AttendanceRecord) (attendancedomain.CheckInResult, error) {
	if f.w.FailCheckIn != nil {
		return attendancedomain.CheckInResult{}, f.w.FailCheckIn
	}
	f.w.Events = append(f.w.Events, e)
	key := rec.SubjectUserID + "|" + rec.AttendanceDate.Format(day)
	for id, existing := range f.w.Records {
		if existing.SubjectUserID+"|"+existing.AttendanceDate.Format(day) != key {
			continue
		}
		if existing.CheckInAt == nil && existing.Source == attendancedomain.AttendanceSourceManual {
			existing.CheckInAt, existing.CheckInDeviceID = rec.CheckInAt, rec.CheckInDeviceID
			f.w.Records[id] = existing
		}
		return attendancedomain.CheckInResult{Record: existing}, nil
	}
	rec.ID = f.w.nextID("rec")
	f.w.Records[rec.ID] = rec
	return attendancedomain.CheckInResult{Record: rec, Created: true}, nil
}

func (f checkInFake) InsertAbsentees(_ context.Context, d time.Time) (int64, bool, error) {
	if f.w.LockHeld {
		return 0, true, nil
	}
	var n int64
	ids := make([]string, 0, len(f.w.Students))
	for id := range f.w.Students {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		st := f.w.Students[id]
		if st.ClassID == nil || f.w.Users[id].Status != userdomain.StatusActive {
			continue
		}
		if _, ok := f.w.findRecord(id, d); ok {
			continue
		}
		rid := f.w.nextID("rec")
		f.w.Records[rid] = attendancedomain.AttendanceRecord{ID: rid, SubjectUserID: id, SubjectType: attendancedomain.SubjectTypeStudent, AttendanceDate: d, Status: attendancedomain.AttendanceStatusAbsent, Source: attendancedomain.AttendanceSourceDevice}
		n++
	}
	return n, false, nil
}

func (f checkInFake) CountCheckInEvents(_ context.Context, from, to time.Time) (int64, error) {
	var n int64
	for _, e := range f.w.Events {
		if e.EventType == attendancedomain.AttendanceEventCheckIn && !e.OccurredAt.Before(from) && e.OccurredAt.Before(to) {
			n++
		}
	}
	return n, nil
}

func (w *World) findRecord(user string, d time.Time) (attendancedomain.AttendanceRecord, bool) {
	for _, r := range w.Records {
		if r.SubjectUserID == user && r.AttendanceDate.Format(day) == d.Format(day) {
			return r, true
		}
	}
	return attendancedomain.AttendanceRecord{}, false
}

// FindRecord returns the record of a user on a date.
func (w *World) FindRecord(user string, d time.Time) (attendancedomain.AttendanceRecord, bool) {
	return w.findRecord(user, d)
}

type recordsFake struct{ w *World }

func (f recordsFake) Create(_ context.Context, r attendancedomain.AttendanceRecord) (string, error) {
	if _, ok := f.w.findRecord(r.SubjectUserID, r.AttendanceDate); ok {
		return "", errors.New("ERROR: duplicate key value violates unique constraint (SQLSTATE 23505)")
	}
	r.ID = f.w.nextID("rec")
	f.w.Records[r.ID] = r
	return r.ID, nil
}

func (f recordsFake) FindByID(_ context.Context, id string) (attendancedomain.AttendanceRecord, error) {
	r, ok := f.w.Records[id]
	if !ok {
		return attendancedomain.AttendanceRecord{}, domain.ErrNotFound
	}
	return r, nil
}

func (recordsFake) FindBySubjectAndDate(context.Context, string, time.Time) (attendancedomain.AttendanceRecord, error) {
	return attendancedomain.AttendanceRecord{}, domain.ErrNotFound
}
func (recordsFake) Update(context.Context, attendancedomain.AttendanceRecord) error { return nil }
func (recordsFake) ListByDate(context.Context, time.Time) ([]attendancedomain.AttendanceRecord, error) {
	return nil, nil
}
func (recordsFake) ListBySubjectUserID(context.Context, string, time.Time, time.Time) ([]attendancedomain.AttendanceRecord, error) {
	return nil, nil
}

type eventsFake struct{ w *World }

func (eventsFake) Append(context.Context, attendancedomain.AttendanceEvent) error { return nil }
func (f eventsFake) ListBySubjectUserID(_ context.Context, user string, from, to time.Time) ([]attendancedomain.AttendanceEvent, error) {
	var out []attendancedomain.AttendanceEvent
	for _, e := range f.w.Events {
		if e.SubjectUserID != nil && *e.SubjectUserID == user && !e.OccurredAt.Before(from) && e.OccurredAt.Before(to) {
			out = append(out, e)
		}
	}
	return out, nil
}

type correctionsFake struct{ w *World }

func (f correctionsFake) Create(_ context.Context, c attendancedomain.AttendanceCorrection) (string, error) {
	c.ID = f.w.nextID("cor")
	c.CreatedAt = f.w.Now
	f.w.Corrections[c.ID] = c
	return c.ID, nil
}

func (f correctionsFake) FindByID(_ context.Context, id string) (attendancedomain.AttendanceCorrection, error) {
	c, ok := f.w.Corrections[id]
	if !ok {
		return attendancedomain.AttendanceCorrection{}, domain.ErrNotFound
	}
	return c, nil
}

func (correctionsFake) Update(context.Context, attendancedomain.AttendanceCorrection) error {
	return nil
}

func (f correctionsFake) ListByRecordID(_ context.Context, id string) ([]attendancedomain.AttendanceCorrection, error) {
	var out []attendancedomain.AttendanceCorrection
	for _, c := range f.w.Corrections {
		if c.AttendanceRecordID == id {
			out = append(out, c)
		}
	}
	return out, nil
}

func (correctionsFake) ListByStatus(context.Context, attendancedomain.CorrectionStatus) ([]attendancedomain.AttendanceCorrection, error) {
	return nil, nil
}

type queryFake struct{ w *World }

func (f queryFake) ListRecords(_ context.Context, flt attendancedomain.RecordFilter, limit, offset int) ([]attendancedomain.RecordView, int64, error) {
	var out []attendancedomain.RecordView
	for _, r := range f.w.Records {
		st := f.w.Students[r.SubjectUserID]
		if flt.Date != nil && r.AttendanceDate.Format(day) != flt.Date.Format(day) {
			continue
		}
		if flt.DateFrom != nil && r.AttendanceDate.Before(*flt.DateFrom) {
			continue
		}
		if flt.DateTo != nil && r.AttendanceDate.After(*flt.DateTo) {
			continue
		}
		if flt.SubjectUserID != "" && r.SubjectUserID != flt.SubjectUserID {
			continue
		}
		if flt.Status != "" && r.Status != flt.Status {
			continue
		}
		if flt.ClassID != "" && (st.ClassID == nil || *st.ClassID != flt.ClassID) {
			continue
		}
		v := attendancedomain.RecordView{AttendanceRecord: r, StudentName: f.w.Users[r.SubjectUserID].FullName, ClassID: st.ClassID}
		if st.ClassID != nil {
			name := f.w.Classes[*st.ClassID].Name
			v.ClassName = &name
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SubjectUserID < out[j].SubjectUserID })
	total := int64(len(out))
	if offset > len(out) {
		offset = len(out)
	}
	out = out[offset:]
	if limit < len(out) {
		out = out[:limit]
	}
	return out, total, nil
}

func (f queryFake) ListCorrections(_ context.Context, status attendancedomain.CorrectionStatus, homeroom string) ([]attendancedomain.AttendanceCorrection, error) {
	var out []attendancedomain.AttendanceCorrection
	for _, c := range f.w.Corrections {
		if status != "" && c.Status != status {
			continue
		}
		if homeroom != "" {
			rec := f.w.Records[c.AttendanceRecordID]
			st := f.w.Students[rec.SubjectUserID]
			if st.ClassID == nil {
				continue
			}
			h := f.w.Classes[*st.ClassID].HomeroomTeacherUserID
			if h == nil || *h != homeroom {
				continue
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f queryFake) ApplyCorrection(_ context.Context, c attendancedomain.AttendanceCorrection) error {
	cur, ok := f.w.Corrections[c.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if cur.Status != attendancedomain.CorrectionStatusPending {
		return domain.ErrConflict
	}
	f.w.Corrections[c.ID] = c
	if c.Status == attendancedomain.CorrectionStatusApproved {
		rec := f.w.Records[c.AttendanceRecordID]
		rec.Status, rec.Source = c.NewStatus, attendancedomain.AttendanceSourceCorrection
		if c.NewStatus != attendancedomain.AttendanceStatusLate {
			rec.LateMinutes = nil
		}
		f.w.Records[rec.ID] = rec
	}
	return nil
}

type auditFake struct{ w *World }

func (f auditFake) Append(_ context.Context, l auditdomain.AuditLog) error {
	f.w.AuditLogs = append(f.w.AuditLogs, l)
	return nil
}

func (auditFake) ListByEntity(context.Context, string, string) ([]auditdomain.AuditLog, error) {
	return nil, nil
}

func (auditFake) ListByCreatedAt(context.Context, time.Time, time.Time) ([]auditdomain.AuditLog, error) {
	return nil, nil
}
