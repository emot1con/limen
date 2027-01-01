package reports

import (
	"context"
	"errors"
	"testing"

	"github.com/sirupsen/logrus"
	academicdomain "limen/internal/domain/academic"
	reportsdomain "limen/internal/domain/reports"
)

type queryRepoMock struct {
	attendanceItems  []reportsdomain.AttendanceSummary
	attendanceErr    error
	gradeItems       []reportsdomain.GradeSummary
	gradeTotal       int64
	gradeErr         error
	cardItems        []reportsdomain.ReportCardSubject
	cardErr          error
	attendanceFilter reportsdomain.AttendanceFilter
	gradeFilter      reportsdomain.GradeFilter
	gradeLimit       int
	gradeOffset      int
	cardStudentID    string
	cardPeriod       string
}

func (m *queryRepoMock) ListAttendanceSummaries(_ context.Context, filter reportsdomain.AttendanceFilter) ([]reportsdomain.AttendanceSummary, error) {
	m.attendanceFilter = filter
	return m.attendanceItems, m.attendanceErr
}
func (m *queryRepoMock) ListGradeSummaries(_ context.Context, filter reportsdomain.GradeFilter, limit, offset int) ([]reportsdomain.GradeSummary, int64, error) {
	m.gradeFilter, m.gradeLimit, m.gradeOffset = filter, limit, offset
	return m.gradeItems, m.gradeTotal, m.gradeErr
}
func (m *queryRepoMock) ListReportCardSubjects(_ context.Context, studentID, period string) ([]reportsdomain.ReportCardSubject, error) {
	m.cardStudentID, m.cardPeriod = studentID, period
	return m.cardItems, m.cardErr
}

type studentRepoMock struct{ err error }

func (m *studentRepoMock) Create(context.Context, academicdomain.Student) (string, error) {
	return "", nil
}
func (m *studentRepoMock) FindByUserID(context.Context, string) (academicdomain.Student, error) {
	return academicdomain.Student{}, m.err
}
func (m *studentRepoMock) FindByNIS(context.Context, string) (academicdomain.Student, error) {
	return academicdomain.Student{}, nil
}
func (m *studentRepoMock) Update(context.Context, academicdomain.Student) error { return nil }
func (m *studentRepoMock) ListByClassID(context.Context, string) ([]academicdomain.Student, error) {
	return nil, nil
}

func TestAttendance(t *testing.T) {
	wantErr := errors.New("attendance query failed")
	for _, tc := range []struct {
		name string
		err  error
	}{{name: "success"}, {name: "error", err: wantErr}} {
		t.Run(tc.name, func(t *testing.T) {
			filter := reportsdomain.AttendanceFilter{ClassID: "class-1"}
			repo := &queryRepoMock{attendanceItems: []reportsdomain.AttendanceSummary{{Key: "class-1"}}, attendanceErr: tc.err}
			uc := NewUseCase(repo, &studentRepoMock{}, logrus.New())
			items, err := uc.Attendance(context.Background(), filter)
			if !errors.Is(err, tc.err) || len(items) != 1 || items[0].Key != "class-1" {
				t.Fatalf("unexpected result: %#v, %v", items, err)
			}
			if repo.attendanceFilter != filter {
				t.Fatalf("unexpected filter: %#v", repo.attendanceFilter)
			}
		})
	}
}

func TestGrades(t *testing.T) {
	wantErr := errors.New("grade query failed")
	for _, tc := range []struct {
		name string
		err  error
	}{{name: "success"}, {name: "error", err: wantErr}} {
		t.Run(tc.name, func(t *testing.T) {
			filter := reportsdomain.GradeFilter{ClassID: "class-1", Period: "  semester 1  "}
			repo := &queryRepoMock{gradeItems: []reportsdomain.GradeSummary{{StudentUserID: "student-1"}}, gradeTotal: 1, gradeErr: tc.err}
			uc := NewUseCase(repo, &studentRepoMock{}, logrus.New())
			items, total, err := uc.Grades(context.Background(), filter, 2, 25)
			if !errors.Is(err, tc.err) || total != 1 || len(items) != 1 {
				t.Fatalf("unexpected result: %#v, %d, %v", items, total, err)
			}
			if repo.gradeFilter.Period != "semester 1" || repo.gradeFilter.ClassID != "class-1" || repo.gradeLimit != 25 || repo.gradeOffset != 25 {
				t.Fatalf("unexpected query args: %#v %d %d", repo.gradeFilter, repo.gradeLimit, repo.gradeOffset)
			}
		})
	}
}

func TestReportCard(t *testing.T) {
	wantErr := errors.New("query failed")
	t.Run("student validation failure", func(t *testing.T) {
		uc := NewUseCase(&queryRepoMock{}, &studentRepoMock{err: wantErr}, logrus.New())
		if _, err := uc.ReportCard(context.Background(), "student-1", "period"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("query failure", func(t *testing.T) {
		repo := &queryRepoMock{cardErr: wantErr}
		uc := NewUseCase(repo, &studentRepoMock{}, logrus.New())
		if _, err := uc.ReportCard(context.Background(), "student-1", " period "); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
		if repo.cardPeriod != "period" {
			t.Fatalf("period not trimmed: %q", repo.cardPeriod)
		}
	})
	t.Run("success", func(t *testing.T) {
		repo := &queryRepoMock{cardItems: []reportsdomain.ReportCardSubject{{SubjectID: "subject-1"}}}
		uc := NewUseCase(repo, &studentRepoMock{}, logrus.New())
		items, err := uc.ReportCard(context.Background(), "student-1", " period ")
		if err != nil || len(items) != 1 || repo.cardStudentID != "student-1" || repo.cardPeriod != "period" {
			t.Fatalf("unexpected result: %#v, %v", items, err)
		}
	})
}

func TestNewUseCaseDefaultLogger(t *testing.T) {
	if NewUseCase(&queryRepoMock{}, &studentRepoMock{}, nil).logger == nil {
		t.Fatal("expected default logger")
	}
}
