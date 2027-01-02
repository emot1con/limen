package attendance

// Integration tests against a real PostgreSQL with all migrations applied.
// They are skipped unless LIMEN_TEST_DSN is set, e.g.
//
//	LIMEN_TEST_DSN="host=127.0.0.1 port=5432 user=postgres password=... dbname=... sslmode=disable"
//
// Every test creates its own rows (random ids, far-future dates) and removes
// them afterwards, so it is safe to run next to development data.

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	postgresacademic "limen/internal/adapter/persistence/postgres/academic"
	postgresaudit "limen/internal/adapter/persistence/postgres/audit"
	postgresuser "limen/internal/adapter/persistence/postgres/user"
	domain "limen/internal/domain"
	ad "limen/internal/domain/attendance"
	attendanceuc "limen/internal/usecase/attendance"
	settingsuc "limen/internal/usecase/settings"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("LIMEN_TEST_DSN")
	if dsn == "" {
		t.Skip("LIMEN_TEST_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

type fixture struct {
	db                     *gorm.DB
	class, subject, device string
	s1, s2, s3, teacher    string
	monday                 time.Time // a Monday in a far-future year, as a calendar date
	hash                   string
	userIDs                []string
	ctx                    context.Context
	deviceRepo             *DeviceRepository
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testDB(t)
	f := &fixture{db: db, ctx: context.Background()}
	tag := fmt.Sprintf("%08x", rand.Uint32())
	must(t, db.Raw(`INSERT INTO classes(name) VALUES(?) RETURNING id`, "IT-"+tag).Scan(&f.class).Error)
	must(t, db.Raw(`INSERT INTO subjects(code,name) VALUES(?,?) RETURNING id`, "IT"+tag, "IT subject").Scan(&f.subject).Error)
	for i, dst := range []*string{&f.s1, &f.s2, &f.s3, &f.teacher} {
		phone := fmt.Sprintf("+628%09d", rand.Intn(1_000_000_000))
		must(t, db.Raw(`INSERT INTO users(email,password_hash,full_name,phone) VALUES(?,?,?,?) RETURNING id`,
			fmt.Sprintf("it-%s-%d@test.local", tag, i), "x", fmt.Sprintf("IT User %d", i), phone).Scan(dst).Error)
		f.userIDs = append(f.userIDs, *dst)
	}
	must(t, db.Exec(`UPDATE classes SET homeroom_teacher_user_id=? WHERE id=?`, f.teacher, f.class).Error)
	for i, u := range []string{f.s1, f.s2, f.s3} {
		must(t, db.Exec(`INSERT INTO students(user_id,nis,class_id) VALUES(?,?,?)`, u, fmt.Sprintf("it-%s-%d", tag, i), f.class).Error)
	}
	must(t, db.Exec(`INSERT INTO schedules(semester_id,class_id,subject_id,day_of_week,start_time,end_time,kind) VALUES((SELECT id FROM semesters WHERE deleted_at IS NULL LIMIT 1),?,?,1,'07:00','08:00','pelajaran')`, f.class, f.subject).Error)

	f.deviceRepo = NewDeviceRepository(db)
	f.hash = "hash-" + tag
	id, err := f.deviceRepo.Create(f.ctx, ad.Device{Name: "it-gate-" + tag, IsActive: true, CredentialRef: &f.hash})
	must(t, err)
	f.device = id

	d := time.Date(2400+rand.Intn(500), 1, 1, 0, 0, 0, 0, time.UTC)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	f.monday = d

	t.Cleanup(func() {
		ids := f.userIDs
		db.Exec(`DELETE FROM attendance_corrections WHERE attendance_record_id IN (SELECT id FROM attendance_records WHERE subject_user_id IN ?)`, ids)
		db.Exec(`DELETE FROM attendance_records WHERE subject_user_id IN ?`, ids)
		db.Exec(`DELETE FROM attendance_records WHERE attendance_date = ?`, f.monday.Format("2006-01-02")) // alpa rows of any other student
		db.Exec(`DELETE FROM attendance_events WHERE device_id = ?`, f.device)
		db.Exec(`DELETE FROM school_holidays WHERE holiday_date = ?`, f.monday.Format("2006-01-02"))
		db.Exec(`DELETE FROM schedules WHERE class_id = ?`, f.class)
		db.Exec(`DELETE FROM students WHERE user_id IN ?`, ids)
		db.Exec(`UPDATE classes SET homeroom_teacher_user_id = NULL WHERE id = ?`, f.class)
		db.Exec(`DELETE FROM users WHERE id IN ?`, ids)
		db.Exec(`DELETE FROM classes WHERE id = ?`, f.class)
		db.Exec(`DELETE FROM subjects WHERE id = ?`, f.subject)
		db.Exec(`DELETE FROM devices WHERE id = ?`, f.device)
	})
	return f
}

func (f *fixture) event(user string, at time.Time) ad.AttendanceEvent {
	return ad.AttendanceEvent{DeviceID: f.device, Identifier: user, SubjectUserID: &user, EventType: ad.AttendanceEventCheckIn, OccurredAt: at, ReceivedAt: at, RawPayload: []byte(`{"score":60}`)}
}

func (f *fixture) record(user string, at time.Time, status ad.AttendanceStatus) ad.AttendanceRecord {
	return ad.AttendanceRecord{SubjectUserID: user, SubjectType: ad.SubjectTypeStudent, AttendanceDate: f.monday, CheckInAt: &at, Status: status, Source: ad.AttendanceSourceDevice, CheckInDeviceID: &f.device}
}

func TestIntegrationDeviceLookupAndLastSeen(t *testing.T) {
	f := newFixture(t)
	got, err := f.deviceRepo.FindByCredentialRef(f.ctx, f.hash)
	must(t, err)
	if got.ID != f.device || !got.IsActive {
		t.Fatalf("%+v", got)
	}
	if _, err := f.deviceRepo.FindByCredentialRef(f.ctx, "no-such-hash"); err != domain.ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	seen := time.Now().UTC().Truncate(time.Second)
	must(t, f.deviceRepo.TouchLastSeen(f.ctx, f.device, seen))
	got, _ = f.deviceRepo.FindByID(f.ctx, f.device)
	if got.LastSeenAt == nil || !got.LastSeenAt.Equal(seen) {
		t.Fatalf("last_seen_at not updated: %v", got.LastSeenAt)
	}
	// soft-deleted devices can no longer authenticate
	must(t, f.deviceRepo.Delete(f.ctx, f.device))
	if _, err := f.deviceRepo.FindByCredentialRef(f.ctx, f.hash); err != domain.ErrNotFound {
		t.Fatalf("deleted device must not authenticate: %v", err)
	}
}

func TestIntegrationSchoolSettingsCutoff(t *testing.T) {
	f := newFixture(t)
	repo := NewSchoolSettingsRepository(f.db)
	prev, getErr := repo.Get(f.ctx)
	if getErr == domain.ErrNotFound {
		must(t, repo.Create(f.ctx, ad.SchoolSettings{ID: 1, FirstEntryTime: mustClock("07:00"), Timezone: "Asia/Jakarta", AbsentCutoffTime: mustClock("15:00")}))
		t.Cleanup(func() { f.db.Exec(`DELETE FROM school_settings WHERE id = 1`) })
		prev, _ = repo.Get(f.ctx)
	} else {
		must(t, getErr)
		t.Cleanup(func() { _ = repo.Update(context.Background(), prev) })
	}
	next := prev
	next.AbsentCutoffTime = mustClock("14:45")
	must(t, repo.Update(f.ctx, next))
	got, err := repo.Get(f.ctx)
	must(t, err)
	if got.AbsentCutoffTime.Format("15:04") != "14:45" {
		t.Fatalf("cutoff not persisted: %v", got.AbsentCutoffTime)
	}
	if err := repo.Update(f.ctx, ad.SchoolSettings{ID: 99, FirstEntryTime: mustClock("07:00")}); err != domain.ErrNotFound {
		t.Fatalf("unknown row: %v", err)
	}
	if cutoffString(ad.SchoolSettings{}) != "15:00:00" {
		t.Fatal("zero cutoff must default to 15:00")
	}
}

func mustClock(s string) time.Time { v, _ := time.Parse("15:04", s); return v }

func TestIntegrationHolidaysAndSchoolDay(t *testing.T) {
	f := newFixture(t)
	repo := NewHolidayRepository(f.db)
	if ok, err := repo.IsSchoolDay(f.ctx, f.monday); err != nil || !ok {
		t.Fatalf("a weekday with lessons is a school day: %v %v", ok, err)
	}
	if ok, _ := repo.IsSchoolDay(f.ctx, f.monday.AddDate(0, 0, 6)); ok {
		t.Fatal("a Sunday has no lessons")
	}
	must(t, repo.Create(f.ctx, ad.Holiday{Date: f.monday, Name: "Libur IT"}))
	if ok, _ := repo.IsSchoolDay(f.ctx, f.monday); ok {
		t.Fatal("holiday must not be a school day")
	}
	if err := repo.Create(f.ctx, ad.Holiday{Date: f.monday, Name: "dup"}); err == nil {
		t.Fatal("same date twice must fail")
	}
	list, err := repo.List(f.ctx, f.monday.Year())
	must(t, err)
	found := false
	for _, h := range list {
		found = found || (h.Date.Format("2006-01-02") == f.monday.Format("2006-01-02") && h.Name == "Libur IT")
	}
	if !found {
		t.Fatalf("holiday missing from list: %+v", list)
	}
	if all, err := repo.List(f.ctx, 0); err != nil || len(all) < len(list) {
		t.Fatalf("%v %d", err, len(all))
	}
	must(t, repo.Delete(f.ctx, f.monday))
	if err := repo.Delete(f.ctx, f.monday); err != domain.ErrNotFound {
		t.Fatalf("second delete: %v", err)
	}
	if ok, _ := repo.IsSchoolDay(f.ctx, f.monday); !ok {
		t.Fatal("school day again after the holiday is removed")
	}
}

func TestIntegrationConcurrentScansCreateOneRecord(t *testing.T) {
	f := newFixture(t)
	repo := NewCheckInRepository(f.db)
	base := f.monday.Add(7 * time.Hour)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			at := base.Add(time.Duration(i) * time.Millisecond)
			res, err := repo.RecordCheckIn(f.ctx, f.event(f.s1, at), f.record(f.s1, at, ad.AttendanceStatusPresent))
			if err != nil {
				t.Error(err)
				return
			}
			if res.Created {
				mu.Lock()
				created++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if created != 1 {
		t.Fatalf("exactly one scan must create the record, got %d", created)
	}
	var records, events int64
	f.db.Raw(`SELECT count(*) FROM attendance_records WHERE subject_user_id = ?`, f.s1).Scan(&records)
	f.db.Raw(`SELECT count(*) FROM attendance_events WHERE subject_user_id = ?`, f.s1).Scan(&events)
	if records != 1 || events != 8 {
		t.Fatalf("records=%d events=%d (every scan is logged, one record)", records, events)
	}
}

func TestIntegrationDateColumnKeepsCalendarDay(t *testing.T) {
	f := newFixture(t)
	repo := NewCheckInRepository(f.db)
	at := f.monday.Add(-time.Hour) // 23:00 UTC the day before = 06:00 WIB on the Monday
	res, err := repo.RecordCheckIn(f.ctx, f.event(f.s1, at), f.record(f.s1, at, ad.AttendanceStatusPresent))
	must(t, err)
	var stored string
	f.db.Raw(`SELECT to_char(attendance_date,'YYYY-MM-DD') FROM attendance_records WHERE id = ?`, res.Record.ID).Scan(&stored)
	if stored != f.monday.Format("2006-01-02") {
		t.Fatalf("date column must be the calendar day %s, got %s", f.monday.Format("2006-01-02"), stored)
	}
}

func TestIntegrationManualRecordKeepsStatusButGetsCheckIn(t *testing.T) {
	f := newFixture(t)
	records := NewAttendanceRecordRepository(f.db)
	_, err := records.Create(f.ctx, ad.AttendanceRecord{SubjectUserID: f.s2, SubjectType: ad.SubjectTypeStudent, AttendanceDate: f.monday, Status: ad.AttendanceStatusExcused, Source: ad.AttendanceSourceManual})
	must(t, err)
	at := f.monday.Add(7 * time.Hour)
	res, err := NewCheckInRepository(f.db).RecordCheckIn(f.ctx, f.event(f.s2, at), f.record(f.s2, at, ad.AttendanceStatusPresent))
	must(t, err)
	if res.Created || res.Record.Status != ad.AttendanceStatusExcused || res.Record.CheckInAt == nil {
		t.Fatalf("status must stay izin and check-in be filled: %+v", res)
	}
	// a device record (e.g. alpa from the job) is never rewritten by a later scan
	must(t, f.db.Exec(`INSERT INTO attendance_records(subject_user_id,subject_type,attendance_date,status,source) VALUES(?,'student',?,'alpa','device')`, f.s3, f.monday.Format("2006-01-02")).Error)
	res, err = NewCheckInRepository(f.db).RecordCheckIn(f.ctx, f.event(f.s3, at), f.record(f.s3, at, ad.AttendanceStatusPresent))
	must(t, err)
	if res.Created || res.Record.Status != ad.AttendanceStatusAbsent || res.Record.CheckInAt != nil {
		t.Fatalf("%+v", res)
	}
}

func TestIntegrationAppendEventAndCount(t *testing.T) {
	f := newFixture(t)
	repo := NewCheckInRepository(f.db)
	at := f.monday.Add(16 * time.Hour)
	must(t, repo.AppendEvent(f.ctx, f.event(f.s1, at)))
	must(t, repo.AppendEvent(f.ctx, f.event(f.s1, at))) // identical event is ignored, not an error
	n, err := repo.CountCheckInEvents(f.ctx, f.monday, f.monday.AddDate(0, 0, 1))
	must(t, err)
	if n != 1 {
		t.Fatalf("want 1 got %d", n)
	}
	if n, _ = repo.CountCheckInEvents(f.ctx, f.monday.AddDate(0, 0, 1), f.monday.AddDate(0, 0, 2)); n != 0 {
		t.Fatalf("other day must be empty, got %d", n)
	}
}

func TestIntegrationInsertAbsenteesIsIdempotentAndSkipsRecorded(t *testing.T) {
	f := newFixture(t)
	repo := NewCheckInRepository(f.db)
	at := f.monday.Add(7 * time.Hour)
	_, err := repo.RecordCheckIn(f.ctx, f.event(f.s1, at), f.record(f.s1, at, ad.AttendanceStatusPresent))
	must(t, err)

	n, skipped, err := repo.InsertAbsentees(f.ctx, f.monday)
	must(t, err)
	if skipped || n < 2 {
		t.Fatalf("s2 and s3 must be inserted: n=%d skipped=%v", n, skipped)
	}
	var statuses = map[string]string{}
	rows, err := f.db.Raw(`SELECT subject_user_id::text, status::text FROM attendance_records WHERE subject_user_id IN ?`, []string{f.s1, f.s2, f.s3}).Rows()
	must(t, err)
	defer rows.Close()
	for rows.Next() {
		var u, s string
		must(t, rows.Scan(&u, &s))
		statuses[u] = s
	}
	if statuses[f.s1] != "hadir" || statuses[f.s2] != "alpa" || statuses[f.s3] != "alpa" {
		t.Fatalf("%v", statuses)
	}
	if n, _, err = repo.InsertAbsentees(f.ctx, f.monday); err != nil || n != 0 {
		t.Fatalf("second run must insert nothing: %d %v", n, err)
	}
	// inactive students are not marked alpa
	other := f.monday.AddDate(0, 0, 7)
	must(t, f.db.Exec(`UPDATE users SET status='inactive' WHERE id=?`, f.s3).Error)
	if _, _, err = repo.InsertAbsentees(f.ctx, other); err != nil {
		t.Fatal(err)
	}
	var s3rows int64
	f.db.Raw(`SELECT count(*) FROM attendance_records WHERE subject_user_id = ? AND attendance_date = ?`, f.s3, other.Format("2006-01-02")).Scan(&s3rows)
	if s3rows != 0 {
		t.Fatal("inactive student must not get alpa")
	}
}

func TestIntegrationAdvisoryLockMakesSecondInstanceSkip(t *testing.T) {
	f := newFixture(t)
	repo := NewCheckInRepository(f.db)
	// hold the lock from another session
	conn := f.db.Session(&gorm.Session{})
	tx := conn.Begin()
	t.Cleanup(func() { tx.Rollback() })
	var got bool
	must(t, tx.Raw("SELECT pg_try_advisory_xact_lock(?)", absenteeLockKey).Scan(&got).Error)
	if !got {
		t.Skip("lock already held by someone else")
	}
	n, skipped, err := repo.InsertAbsentees(f.ctx, f.monday)
	must(t, err)
	if !skipped || n != 0 {
		t.Fatalf("must skip while the lock is held: n=%d skipped=%v", n, skipped)
	}
}

func TestIntegrationListRecordsFiltersAndJoins(t *testing.T) {
	f := newFixture(t)
	checkIn := NewCheckInRepository(f.db)
	at := f.monday.Add(7*time.Hour + 30*time.Minute)
	late := 30
	r := f.record(f.s1, at, ad.AttendanceStatusLate)
	r.LateMinutes = &late
	_, err := checkIn.RecordCheckIn(f.ctx, f.event(f.s1, at), r)
	must(t, err)
	_, err = checkIn.RecordCheckIn(f.ctx, f.event(f.s2, at), f.record(f.s2, at, ad.AttendanceStatusPresent))
	must(t, err)

	q := NewQueryRepository(f.db)
	day := f.monday
	items, total, err := q.ListRecords(f.ctx, ad.RecordFilter{Date: &day, ClassID: f.class}, 10, 0)
	must(t, err)
	if total != 2 || len(items) != 2 {
		t.Fatalf("%d %+v", total, items)
	}
	for _, it := range items {
		if it.ID == "" || it.SubjectUserID == "" || it.StudentName == "" || it.ClassName == nil || it.ClassID == nil || it.Status == "" {
			t.Fatalf("embedded record and joined names must be filled: %+v", it)
		}
	}
	if items, total, _ = q.ListRecords(f.ctx, ad.RecordFilter{Date: &day, ClassID: f.class, Status: ad.AttendanceStatusLate}, 10, 0); total != 1 || *items[0].LateMinutes != 30 {
		t.Fatalf("status filter: %d %+v", total, items)
	}
	if _, total, _ = q.ListRecords(f.ctx, ad.RecordFilter{Date: &day, SubjectUserID: f.s2}, 10, 0); total != 1 {
		t.Fatalf("subject filter: %d", total)
	}
	from, to := f.monday.AddDate(0, 0, 1), f.monday.AddDate(0, 0, 3)
	if _, total, _ = q.ListRecords(f.ctx, ad.RecordFilter{DateFrom: &from, DateTo: &to, ClassID: f.class}, 10, 0); total != 0 {
		t.Fatalf("range filter: %d", total)
	}
	from, to = f.monday.AddDate(0, 0, -1), f.monday.AddDate(0, 0, 1)
	if _, total, _ = q.ListRecords(f.ctx, ad.RecordFilter{DateFrom: &from, DateTo: &to, ClassID: f.class}, 1, 1); total != 2 {
		t.Fatalf("range total must ignore paging: %d", total)
	}
}

func TestIntegrationCorrectionLifecycle(t *testing.T) {
	f := newFixture(t)
	at := f.monday.Add(8 * time.Hour)
	res, err := NewCheckInRepository(f.db).RecordCheckIn(f.ctx, f.event(f.s1, at), f.record(f.s1, at, ad.AttendanceStatusLate))
	must(t, err)
	late := 60
	must(t, f.db.Exec(`UPDATE attendance_records SET late_minutes = ? WHERE id = ?`, late, res.Record.ID).Error)

	corrections := NewAttendanceCorrectionRepository(f.db)
	q := NewQueryRepository(f.db)
	old := ad.AttendanceStatusLate
	id, err := corrections.Create(f.ctx, ad.AttendanceCorrection{AttendanceRecordID: res.Record.ID, RequestedBy: f.teacher, Reason: "antre", OldStatus: &old, NewStatus: ad.AttendanceStatusPresent, Status: ad.CorrectionStatusPending})
	must(t, err)

	mine, err := q.ListCorrections(f.ctx, ad.CorrectionStatusPending, f.teacher)
	must(t, err)
	if len(mine) != 1 || mine[0].ID != id {
		t.Fatalf("homeroom teacher must see the correction: %+v", mine)
	}
	if others, _ := q.ListCorrections(f.ctx, ad.CorrectionStatusPending, f.s1); len(others) != 0 {
		t.Fatalf("a different user must see none: %+v", others)
	}
	if all, _ := q.ListCorrections(f.ctx, "", ""); len(all) < 1 {
		t.Fatal("admin view must include it")
	}

	// pending does not touch the official record
	rec, _ := NewAttendanceRecordRepository(f.db).FindByID(f.ctx, res.Record.ID)
	if rec.Status != ad.AttendanceStatusLate {
		t.Fatal("pending correction changed the record")
	}

	c, _ := corrections.FindByID(f.ctx, id)
	now := time.Now()
	c.Status, c.ReviewedBy, c.ReviewedAt = ad.CorrectionStatusApproved, &f.teacher, &now
	must(t, q.ApplyCorrection(f.ctx, c))
	rec, _ = NewAttendanceRecordRepository(f.db).FindByID(f.ctx, res.Record.ID)
	if rec.Status != ad.AttendanceStatusPresent || rec.Source != ad.AttendanceSourceCorrection || rec.LateMinutes != nil || rec.UpdatedBy == nil {
		t.Fatalf("approved correction must rewrite the record: %+v", rec)
	}
	if err := q.ApplyCorrection(f.ctx, c); err != domain.ErrConflict {
		t.Fatalf("second review must conflict, got %v", err)
	}
	if err := q.ApplyCorrection(f.ctx, ad.AttendanceCorrection{ID: "00000000-0000-4000-8000-00000000dead", Status: ad.CorrectionStatusRejected}); err != domain.ErrNotFound {
		t.Fatalf("unknown correction: %v", err)
	}
}

func TestIntegrationRejectedCorrectionLeavesRecordAlone(t *testing.T) {
	f := newFixture(t)
	at := f.monday.Add(8 * time.Hour)
	res, err := NewCheckInRepository(f.db).RecordCheckIn(f.ctx, f.event(f.s1, at), f.record(f.s1, at, ad.AttendanceStatusLate))
	must(t, err)
	corrections := NewAttendanceCorrectionRepository(f.db)
	old := ad.AttendanceStatusLate
	id, err := corrections.Create(f.ctx, ad.AttendanceCorrection{AttendanceRecordID: res.Record.ID, RequestedBy: f.teacher, Reason: "x", OldStatus: &old, NewStatus: ad.AttendanceStatusSick, Status: ad.CorrectionStatusPending})
	must(t, err)
	c, _ := corrections.FindByID(f.ctx, id)
	note, now := "ditolak", time.Now()
	c.Status, c.ReviewNote, c.ReviewedBy, c.ReviewedAt = ad.CorrectionStatusRejected, &note, &f.teacher, &now
	must(t, NewQueryRepository(f.db).ApplyCorrection(f.ctx, c))
	rec, _ := NewAttendanceRecordRepository(f.db).FindByID(f.ctx, res.Record.ID)
	got, _ := corrections.FindByID(f.ctx, id)
	if rec.Status != ad.AttendanceStatusLate || got.Status != ad.CorrectionStatusRejected || got.ReviewNote == nil {
		t.Fatalf("%+v %+v", rec, got)
	}
}

// End to end with the real repositories: scan -> status -> duplicate -> manual fill -> correction -> alpa job.
func TestIntegrationUseCaseEndToEnd(t *testing.T) {
	f := newFixture(t)
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	settingsRepo := NewSchoolSettingsRepository(f.db)
	prev, getErr := settingsRepo.Get(f.ctx)
	must(t, settingsRepoSet(f, settingsRepo, getErr))
	t.Cleanup(func() {
		if getErr == domain.ErrNotFound {
			f.db.Exec(`DELETE FROM school_settings WHERE id = 1`)
		} else {
			_ = settingsRepo.Update(context.Background(), prev)
		}
	})

	now := time.Date(f.monday.Year(), f.monday.Month(), f.monday.Day(), 16, 0, 0, 0, jkt)
	uc := attendanceuc.NewUseCase(attendanceuc.Deps{
		Enabled:     true,
		StartDate:   f.monday.Format("2006-01-02"),
		Settings:    settingsuc.NewUseCase(settingsRepo, nil, time.Hour, nil),
		Users:       postgresuser.NewUserRepository(f.db),
		Students:    postgresacademic.NewStudentRepository(f.db),
		Classes:     postgresacademic.NewClassRepository(f.db),
		Holidays:    NewHolidayRepository(f.db),
		CheckIn:     NewCheckInRepository(f.db),
		Records:     NewAttendanceRecordRepository(f.db),
		Events:      NewAttendanceEventRepository(f.db),
		Corrections: NewAttendanceCorrectionRepository(f.db),
		Query:       NewQueryRepository(f.db),
		Audit:       postgresaudit.NewAuditLogRepository(f.db),
		Now:         func() time.Time { return now },
	})
	wib := func(h, m int) time.Time {
		return time.Date(f.monday.Year(), f.monday.Month(), f.monday.Day(), h, m, 0, 0, jkt)
	}

	// 06:55 WIB is 23:55 UTC the previous day: must still be attributed to Monday
	r := uc.RecordScan(f.ctx, f.s1, f.device, wib(6, 55), 61.5)
	if !r.Recorded || r.Status != "hadir" || r.Date != f.monday.Format("2006-01-02") {
		t.Fatalf("early scan: %+v", r)
	}
	r = uc.RecordScan(f.ctx, f.s2, f.device, wib(7, 20), 61.5)
	if !r.Recorded || r.Status != "terlambat" || r.LateMinutes != 20 {
		t.Fatalf("late scan: %+v", r)
	}
	r = uc.RecordScan(f.ctx, f.s1, f.device, wib(7, 30), 61.5)
	if r.Recorded || !r.Duplicate || r.Status != "hadir" {
		t.Fatalf("second scan must be a duplicate: %+v", r)
	}
	if r = uc.RecordScan(f.ctx, f.teacher, f.device, wib(7, 0), 50.0); r.Recorded || *r.Reason != attendanceuc.ReasonNotStudent {
		t.Fatalf("teacher: %+v", r)
	}
	if r = uc.RecordScan(f.ctx, f.s3, f.device, wib(15, 30), 50.0); r.Recorded || *r.Reason != attendanceuc.ReasonAfterCutoff {
		t.Fatalf("after cutoff: %+v", r)
	}

	// 16:00 WIB: s3 had only an after-cutoff scan, so the job marks alpa
	must(t, uc.RunAbsentees(f.ctx))
	var status string
	f.db.Raw(`SELECT status::text FROM attendance_records WHERE subject_user_id = ? AND attendance_date = ?`, f.s3, f.monday.Format("2006-01-02")).Scan(&status)
	if status != "alpa" {
		t.Fatalf("s3 should be alpa, got %q", status)
	}
	// the homeroom teacher fixes it through a correction
	records := NewAttendanceRecordRepository(f.db)
	rec, err := records.FindBySubjectAndDate(f.ctx, f.s3, f.monday)
	must(t, err)
	if _, err := uc.FillManual(f.ctx, attendanceuc.Actor{UserID: f.teacher}, f.s3, f.monday, ad.AttendanceStatusSick, nil); err != domain.ErrAlreadyExists {
		t.Fatalf("filling an already recorded day must conflict: %v", err)
	}
	c, err := uc.RequestCorrection(f.ctx, attendanceuc.Actor{UserID: f.teacher}, rec.ID, ad.AttendanceStatusSick, "sakit, ada surat")
	must(t, err)
	if _, err := uc.Review(f.ctx, f.teacher, c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	rec, _ = records.FindByID(f.ctx, rec.ID)
	if rec.Status != ad.AttendanceStatusSick || rec.Source != ad.AttendanceSourceCorrection {
		t.Fatalf("%+v", rec)
	}
	var logs int64
	f.db.Raw(`SELECT count(*) FROM audit_logs WHERE entity_id = ?`, c.ID).Scan(&logs)
	t.Cleanup(func() { f.db.Exec(`DELETE FROM audit_logs WHERE entity_id = ?`, c.ID) })
	if logs != 2 {
		t.Fatalf("request and approval must be audited, got %d", logs)
	}
}

// settingsRepoSet makes sure a school_settings row exists with 07:00, no tolerance, cutoff 15:00.
func settingsRepoSet(f *fixture, repo *SchoolSettingsRepository, getErr error) error {
	s := ad.SchoolSettings{ID: 1, FirstEntryTime: mustClock("07:00"), Timezone: "Asia/Jakarta", LateToleranceMinutes: 0, AbsentCutoffTime: mustClock("15:00")}
	if getErr == domain.ErrNotFound {
		return repo.Create(f.ctx, s)
	}
	return repo.Update(f.ctx, s)
}

func TestIntegrationDeviceCreateRejectsDuplicateSerial(t *testing.T) {
	f := newFixture(t)
	serial := "it-serial-" + f.hash
	_, err := f.deviceRepo.Create(f.ctx, ad.Device{Name: "a", Serial: &serial, IsActive: true})
	must(t, err)
	t.Cleanup(func() { f.db.Exec(`DELETE FROM devices WHERE serial = ?`, serial) })
	if _, err := f.deviceRepo.Create(f.ctx, ad.Device{Name: "b", Serial: &serial, IsActive: true}); err == nil {
		t.Fatal("serial is unique")
	}
}
