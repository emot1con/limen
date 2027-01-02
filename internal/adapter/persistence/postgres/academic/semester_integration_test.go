package academic

// Skipped unless LIMEN_TEST_DSN points at a migrated PostgreSQL database.

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestIntegrationSemesterAndScheduleFilter(t *testing.T) {
	dsn := os.Getenv("LIMEN_TEST_DSN")
	if dsn == "" {
		t.Skip("LIMEN_TEST_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	// Everything runs in one transaction that is rolled back at the end.
	tx := db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	ctx := context.Background()
	semesters, schedules := NewSemesterRepository(tx), NewScheduleRepository(tx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	year := 3000 + rand.Intn(5000)
	want := academicdomain.Semester{AcademicYear: fmt.Sprintf("%d/%d", year, year+1), Term: 1, StartDate: time.Date(year, 7, 1, 0, 0, 0, 0, time.UTC), EndDate: time.Date(year, 12, 20, 0, 0, 0, 0, time.UTC)}
	first, err := semesters.Create(ctx, want)
	must(err)
	want.Term = 2
	second, err := semesters.Create(ctx, want)
	must(err)

	got, err := semesters.FindByID(ctx, first)
	must(err)
	if got.AcademicYear != want.AcademicYear || got.StartDate.Format("2006-01-02") != want.StartDate.Format("2006-01-02") {
		t.Fatalf("round trip: %+v", got)
	}
	got.EndDate = got.EndDate.AddDate(0, 0, 1)
	must(semesters.Update(ctx, got))
	if items, total, err := semesters.List(ctx, 1, 0); err != nil || total < 2 || len(items) != 1 {
		t.Fatalf("list: %d %d %v", total, len(items), err)
	}

	var class, subject string
	must(tx.Raw(`INSERT INTO classes(name) VALUES(?) RETURNING id`, fmt.Sprintf("IT-%d", year)).Scan(&class).Error)
	must(tx.Raw(`INSERT INTO subjects(code,name) VALUES(?,?) RETURNING id`, fmt.Sprintf("IT-SEM-%d", year), "IT").Scan(&subject).Error)
	start := time.Date(0, 1, 1, 7, 0, 0, 0, time.UTC)
	item := academicdomain.Schedule{SemesterID: first, ClassID: class, SubjectID: subject, DayOfWeek: 1, StartTime: start, EndTime: start.Add(time.Hour), Kind: academicdomain.ScheduleKindLesson}
	scheduleID, err := schedules.Create(ctx, item)
	must(err)

	count := func(semesterID string) int64 {
		t.Helper()
		_, total, err := schedules.List(ctx, academicdomain.ScheduleFilter{SemesterID: semesterID, ClassID: class}, 10, 0)
		must(err)
		return total
	}
	if count(first) != 1 || count(second) != 0 {
		t.Fatal("semester filter")
	}
	if err := semesters.Delete(ctx, first); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("semester in use: %v", err)
	}

	item.ID, item.SemesterID = scheduleID, second
	must(schedules.Update(ctx, item))
	moved, err := schedules.FindByID(ctx, scheduleID)
	must(err)
	if moved.SemesterID != second || count(first) != 0 {
		t.Fatalf("move: %+v", moved)
	}

	must(schedules.Delete(ctx, scheduleID))
	if _, err := schedules.FindByID(ctx, scheduleID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted schedule: %v", err)
	}
	// A soft-deleted schedule no longer blocks deleting its semester.
	must(semesters.Delete(ctx, second))
	must(semesters.Delete(ctx, first))
	if _, err := semesters.FindByID(ctx, first); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	if err := semesters.Delete(ctx, first); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if err := semesters.Update(ctx, got); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("update deleted: %v", err)
	}
	// The same year and term can be created again after a soft delete.
	want.Term = 1
	_, err = semesters.Create(ctx, want)
	must(err)
	if _, err := semesters.Create(ctx, want); err == nil {
		t.Fatal("duplicate year and term must fail")
	}
}
