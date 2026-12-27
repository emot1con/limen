package attendance_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
	userdomain "limen/internal/domain/user"
	attendanceuc "limen/internal/usecase/attendance"
	"limen/internal/usecase/attendance/attendancetest"
)

var jkt, _ = time.LoadLocation("Asia/Jakarta")

func at(h, m int) time.Time { return time.Date(2026, 12, 28, h, m, 0, 0, jkt).UTC() }
func monday() time.Time     { return time.Date(2026, 12, 28, 0, 0, 0, 0, jkt) }

func reasonOf(r attendanceuc.ScanResult) string {
	if r.Reason == nil {
		return ""
	}
	return *r.Reason
}

func world() *attendancetest.World {
	w := attendancetest.NewWorld()
	w.AddStudent("s1", "c1")
	w.AddStudent("s2", "c1")
	w.SetHomeroom("c1", "wali")
	return w
}

func TestRecordScan(t *testing.T) {
	ctx := context.Background()
	t.Run("disabled", func(t *testing.T) {
		r := world().UseCase(false).RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		if r.Recorded || reasonOf(r) != attendanceuc.ReasonDisabled {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("unknown user", func(t *testing.T) {
		r := world().UseCase(true).RecordScan(ctx, "ghost", "d", at(7, 0), 50.0)
		if reasonOf(r) != attendanceuc.ReasonNotStudent {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("teacher without student row", func(t *testing.T) {
		w := world()
		w.Users["t1"] = userdomain.User{ID: "t1", Status: userdomain.StatusActive}
		r := w.UseCase(true).RecordScan(ctx, "t1", "d", at(7, 0), 50.0)
		if reasonOf(r) != attendanceuc.ReasonNotStudent {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("inactive user", func(t *testing.T) {
		w := world()
		u := w.Users["s1"]
		u.Status = userdomain.StatusInactive
		w.Users["s1"] = u
		r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		if reasonOf(r) != attendanceuc.ReasonUserInactive {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("present", func(t *testing.T) {
		w := world()
		r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(6, 52), 50.0)
		rec, _ := w.FindRecord("s1", monday())
		if !r.Recorded || r.Status != "hadir" || r.Date != "2026-12-28" || rec.LateMinutes != nil || r.Map()["recorded"] != true {
			t.Fatalf("%+v %+v", r, rec)
		}
	})
	t.Run("late", func(t *testing.T) {
		r := world().UseCase(true).RecordScan(ctx, "s1", "d", at(7, 20), 50.0)
		if r.Status != "terlambat" || r.LateMinutes != 20 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("second scan is duplicate and keeps first status", func(t *testing.T) {
		w := world()
		uc := w.UseCase(true)
		uc.RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		r := uc.RecordScan(ctx, "s1", "d", at(7, 40), 50.0)
		if r.Recorded || !r.Duplicate || reasonOf(r) != attendanceuc.ReasonAlreadyRecorded || r.Status != "hadir" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("excused first then scan keeps status", func(t *testing.T) {
		w := world()
		uc := w.UseCase(true)
		if _, err := uc.FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s1", monday(), attendancedomain.AttendanceStatusExcused, nil); err != nil {
			t.Fatal(err)
		}
		r := uc.RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		rec, _ := w.FindRecord("s1", monday())
		if r.Recorded || r.Status != "izin" || rec.CheckInAt == nil {
			t.Fatalf("%+v %+v", r, rec)
		}
	})
	t.Run("after cutoff only logs event", func(t *testing.T) {
		w := world()
		r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(15, 30), 50.0)
		if r.Recorded || reasonOf(r) != attendanceuc.ReasonAfterCutoff || len(w.Events) != 1 || len(w.Records) != 0 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("holiday only logs event", func(t *testing.T) {
		w := world()
		w.HolidaySet["2026-12-28"] = attendancedomain.Holiday{Date: monday()}
		r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		if r.Recorded || reasonOf(r) != attendanceuc.ReasonNonSchoolDay || len(w.Events) != 1 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("save failure is visible", func(t *testing.T) {
		w := world()
		w.FailCheckIn = errors.New("db down")
		r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 50.0)
		if r.Recorded || reasonOf(r) != attendanceuc.ReasonSaveFailed {
			t.Fatalf("%+v", r)
		}
		r = w.UseCase(true).RecordScan(ctx, "s1", "d", at(15, 30), 50.0)
		if reasonOf(r) != attendanceuc.ReasonSaveFailed {
			t.Fatalf("event failure must be visible: %+v", r)
		}
	})
	t.Run("settings failure", func(t *testing.T) {
		w := world()
		w.FailSettings = errors.New("boom")
		if r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 1.0); reasonOf(r) != attendanceuc.ReasonSaveFailed {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("bad settings fall back", func(t *testing.T) {
		w := world()
		w.Settings.Timezone = "Mars/Base"
		w.Settings.AbsentCutoffTime = "nonsense"
		if r := w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 1.0); !r.Recorded {
			t.Fatalf("%+v", r)
		}
		w.Settings.FirstEntryTime = "nonsense"
		if r := w.UseCase(true).RecordScan(ctx, "s2", "d", at(7, 0), 1.0); reasonOf(r) != attendanceuc.ReasonSaveFailed {
			t.Fatalf("%+v", r)
		}
	})
}

func TestFillManual(t *testing.T) {
	ctx := context.Background()
	excused := attendancedomain.AttendanceStatusExcused
	note := "  demam  "
	t.Run("homeroom teacher", func(t *testing.T) {
		uc := world().UseCase(true)
		rec, err := uc.FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s1", monday(), attendancedomain.AttendanceStatusSick, &note)
		if err != nil || rec.Status != attendancedomain.AttendanceStatusSick || rec.Source != attendancedomain.AttendanceSourceManual || *rec.Note != "demam" || rec.CheckInAt != nil {
			t.Fatalf("%+v %v", rec, err)
		}
	})
	t.Run("admin", func(t *testing.T) {
		if _, err := world().UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "a", IsAdmin: true}, "s1", monday(), excused, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("other teacher forbidden", func(t *testing.T) {
		_, err := world().UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "other"}, "s1", monday(), excused, nil)
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatal(err)
		}
	})
	t.Run("student without class forbidden", func(t *testing.T) {
		w := world()
		w.Students["s1"] = w.Students["s3-none"]
		_, err := w.UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s1", monday(), excused, nil)
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatal(err)
		}
	})
	t.Run("unknown student", func(t *testing.T) {
		_, err := world().UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "ghost", monday(), excused, nil)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("class without homeroom forbidden", func(t *testing.T) {
		w := world()
		w.AddStudent("s9", "c2")
		_, err := w.UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s9", monday(), excused, nil)
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatal(err)
		}
	})
	t.Run("invalid status and future date", func(t *testing.T) {
		uc := world().UseCase(true)
		a := attendanceuc.Actor{UserID: "wali"}
		if _, err := uc.FillManual(ctx, a, "s1", monday(), attendancedomain.AttendanceStatusPresent, nil); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal(err)
		}
		if _, err := uc.FillManual(ctx, a, "s1", monday().AddDate(0, 0, 1), excused, nil); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal(err)
		}
	})
	t.Run("already recorded", func(t *testing.T) {
		w := world()
		uc := w.UseCase(true)
		uc.RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
		_, err := uc.FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s1", monday(), excused, nil)
		if !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatal(err)
		}
	})
	t.Run("settings failure", func(t *testing.T) {
		w := world()
		w.FailSettings = errors.New("x")
		if _, err := w.UseCase(true).FillManual(ctx, attendanceuc.Actor{UserID: "wali"}, "s1", monday(), excused, nil); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestListAndDetail(t *testing.T) {
	ctx := context.Background()
	w := world()
	uc := w.UseCase(true)
	uc.RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
	day := monday()
	items, total, err := uc.List(ctx, attendancedomain.RecordFilter{Date: &day, ClassID: "c1"}, 1, 10)
	if err != nil || total != 1 || items[0].StudentName == "" {
		t.Fatalf("%+v %d %v", items, total, err)
	}
	id := items[0].ID
	d, err := uc.Detail(ctx, id)
	if err != nil || d.Record.ID != id || len(d.Events) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := uc.Detail(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	w.FailSettings = errors.New("x")
	if _, err := uc.Detail(ctx, id); err == nil {
		t.Fatal("expected settings error")
	}
}

func scanned(t *testing.T, w *attendancetest.World) (*attendanceuc.UseCase, string) {
	t.Helper()
	uc := w.UseCase(true)
	uc.RecordScan(context.Background(), "s1", "d", at(7, 40), 1.0)
	rec, _ := w.FindRecord("s1", monday())
	return uc, rec.ID
}

func TestCorrectionFlow(t *testing.T) {
	ctx := context.Background()
	wali := attendanceuc.Actor{UserID: "wali"}
	admin := attendanceuc.Actor{UserID: "adm", IsAdmin: true}

	t.Run("request approve", func(t *testing.T) {
		w := world()
		uc, recID := scanned(t, w)
		c, err := uc.RequestCorrection(ctx, wali, recID, attendancedomain.AttendanceStatusPresent, " antre panjang ")
		if err != nil || c.Status != attendancedomain.CorrectionStatusPending || c.Reason != "antre panjang" || *c.OldStatus != attendancedomain.AttendanceStatusLate {
			t.Fatalf("%+v %v", c, err)
		}
		// pending correction does not change the official record
		if rec, _ := w.FindRecord("s1", monday()); rec.Status != attendancedomain.AttendanceStatusLate {
			t.Fatal("record changed while pending")
		}
		if _, err := uc.RequestCorrection(ctx, wali, recID, attendancedomain.AttendanceStatusSick, "x"); !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("second pending: %v", err)
		}
		got, err := uc.Review(ctx, "adm", c.ID, true, "")
		if err != nil || got.Status != attendancedomain.CorrectionStatusApproved || got.ReviewedBy == nil {
			t.Fatalf("%+v %v", got, err)
		}
		rec, _ := w.FindRecord("s1", monday())
		if rec.Status != attendancedomain.AttendanceStatusPresent || rec.Source != attendancedomain.AttendanceSourceCorrection {
			t.Fatalf("%+v", rec)
		}
		if len(w.AuditLogs) != 2 || w.AuditLogs[1].Action != "attendance_correction.approve" {
			t.Fatalf("audit %+v", w.AuditLogs)
		}
		if _, err := uc.Review(ctx, "adm", c.ID, true, ""); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("double review: %v", err)
		}
	})
	t.Run("reject requires note", func(t *testing.T) {
		w := world()
		uc, recID := scanned(t, w)
		c, _ := uc.RequestCorrection(ctx, wali, recID, attendancedomain.AttendanceStatusExcused, "izin")
		if _, err := uc.Review(ctx, "adm", c.ID, false, "  "); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal(err)
		}
		got, err := uc.Review(ctx, "adm", c.ID, false, "tidak ada surat")
		if err != nil || got.Status != attendancedomain.CorrectionStatusRejected || *got.ReviewNote != "tidak ada surat" {
			t.Fatalf("%+v %v", got, err)
		}
		if rec, _ := w.FindRecord("s1", monday()); rec.Status != attendancedomain.AttendanceStatusLate {
			t.Fatal("rejected correction must not change the record")
		}
		if _, err := uc.Review(ctx, "adm", "missing", true, ""); !errors.Is(err, domain.ErrNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("validation and permission", func(t *testing.T) {
		w := world()
		uc, recID := scanned(t, w)
		if _, err := uc.RequestCorrection(ctx, wali, recID, attendancedomain.AttendanceStatusPresent, "  "); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal("empty reason", err)
		}
		if _, err := uc.RequestCorrection(ctx, wali, recID, "bogus", "x"); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal("bad status", err)
		}
		if _, err := uc.RequestCorrection(ctx, wali, recID, attendancedomain.AttendanceStatusLate, "x"); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal("same status", err)
		}
		if _, err := uc.RequestCorrection(ctx, wali, "missing", attendancedomain.AttendanceStatusPresent, "x"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatal("unknown record", err)
		}
		if _, err := uc.RequestCorrection(ctx, attendanceuc.Actor{UserID: "other"}, recID, attendancedomain.AttendanceStatusPresent, "x"); !errors.Is(err, domain.ErrForbidden) {
			t.Fatal("other teacher", err)
		}
	})
	t.Run("list scoped to homeroom", func(t *testing.T) {
		w := world()
		uc, recID := scanned(t, w)
		uc.RequestCorrection(ctx, admin, recID, attendancedomain.AttendanceStatusPresent, "x")
		all, _ := uc.ListCorrections(ctx, admin, attendancedomain.CorrectionStatusPending)
		mine, _ := uc.ListCorrections(ctx, wali, "")
		other, _ := uc.ListCorrections(ctx, attendanceuc.Actor{UserID: "other"}, "")
		done, _ := uc.ListCorrections(ctx, admin, attendancedomain.CorrectionStatusApproved)
		if len(all) != 1 || len(mine) != 1 || len(other) != 0 || len(done) != 0 {
			t.Fatalf("%d %d %d %d", len(all), len(mine), len(other), len(done))
		}
	})
}

func TestRunAbsentees(t *testing.T) {
	ctx := context.Background()
	t.Run("disabled", func(t *testing.T) {
		w := world()
		w.Now = at(16, 0)
		if err := w.UseCase(false).RunAbsentees(ctx); err != nil || len(w.Records) != 0 {
			t.Fatal(err)
		}
	})
	t.Run("before cutoff does nothing", func(t *testing.T) {
		w := world()
		w.Now = at(14, 59)
		w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
		if err := w.UseCase(true).RunAbsentees(ctx); err != nil || len(w.Records) != 1 {
			t.Fatalf("%v %d", err, len(w.Records))
		}
	})
	t.Run("after cutoff marks only students without records, idempotent", func(t *testing.T) {
		w := world()
		w.Now = at(15, 0)
		uc := w.UseCase(true)
		uc.RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
		w.Now = at(15, 1)
		for i := 0; i < 2; i++ {
			if err := uc.RunAbsentees(ctx); err != nil {
				t.Fatal(err)
			}
		}
		r1, _ := w.FindRecord("s1", monday())
		r2, _ := w.FindRecord("s2", monday())
		if len(w.Records) != 2 || r1.Status != attendancedomain.AttendanceStatusPresent || r2.Status != attendancedomain.AttendanceStatusAbsent || r2.CheckInAt != nil || r2.Source != attendancedomain.AttendanceSourceDevice {
			t.Fatalf("%+v %+v", r1, r2)
		}
	})
	t.Run("early scan before 07.00 WIB still counts as a scan that day", func(t *testing.T) {
		w := world()
		w.Now = at(6, 30)
		uc := w.UseCase(true)
		uc.RecordScan(ctx, "s1", "d", at(6, 30), 1.0) // 23:30 UTC the previous day
		w.Now = at(15, 5)
		if err := uc.RunAbsentees(ctx); err != nil {
			t.Fatal(err)
		}
		if r, ok := w.FindRecord("s2", monday()); !ok || r.Status != attendancedomain.AttendanceStatusAbsent {
			t.Fatalf("s2 should be alpa: %+v %v", r, ok)
		}
	})
	t.Run("no scans today means no alpa", func(t *testing.T) {
		w := world()
		w.Now = at(16, 0)
		if err := w.UseCase(true).RunAbsentees(ctx); err != nil || len(w.Records) != 0 {
			t.Fatalf("%v %d", err, len(w.Records))
		}
	})
	t.Run("holiday", func(t *testing.T) {
		w := world()
		w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
		w.HolidaySet["2026-12-28"] = attendancedomain.Holiday{Date: monday()}
		w.Now = at(16, 0)
		if err := w.UseCase(true).RunAbsentees(ctx); err != nil || len(w.Records) != 1 {
			t.Fatalf("holiday must add no alpa: %v %d", err, len(w.Records))
		}
	})
	t.Run("lock held by another instance", func(t *testing.T) {
		w := world()
		w.Now = at(7, 0)
		w.UseCase(true).RecordScan(ctx, "s1", "d", at(7, 0), 1.0)
		w.Now, w.LockHeld = at(16, 0), true
		if err := w.UseCase(true).RunAbsentees(ctx); err != nil || len(w.Records) != 1 {
			t.Fatalf("%v %d", err, len(w.Records))
		}
	})
	t.Run("catch up from start date", func(t *testing.T) {
		w := world()
		deps := w.Deps(true)
		deps.StartDate = "2026-12-25" // Friday
		uc := attendanceuc.NewUseCase(deps)
		for _, h := range []int{7} {
			for _, d := range []int{25, 26, 27, 28} {
				ts := time.Date(2026, 12, d, h, 0, 0, 0, jkt).UTC()
				uc.RecordScan(ctx, "s1", "d", ts, 1.0)
			}
		}
		w.Now = at(16, 0)
		if err := uc.RunAbsentees(ctx); err != nil {
			t.Fatal(err)
		}
		for _, d := range []int{25, 26, 27, 28} {
			if r, ok := w.FindRecord("s2", time.Date(2026, 12, d, 0, 0, 0, 0, jkt)); !ok || r.Status != attendancedomain.AttendanceStatusAbsent {
				t.Fatalf("day %d: %+v %v", d, r, ok)
			}
		}
		// a second run starts from the remembered date and stays a no-op
		before := len(w.Records)
		if err := uc.RunAbsentees(ctx); err != nil || len(w.Records) != before {
			t.Fatalf("%v %d/%d", err, len(w.Records), before)
		}
	})
	t.Run("settings failure", func(t *testing.T) {
		w := world()
		w.FailSettings = errors.New("x")
		if err := w.UseCase(true).RunAbsentees(ctx); err == nil {
			t.Fatal("expected error")
		}
	})
}
