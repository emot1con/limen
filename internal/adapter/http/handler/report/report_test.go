package report_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"limen/internal/adapter/http/handler/report"
	reportsdomain "limen/internal/domain/reports"
	reportsuc "limen/internal/usecase/reports"
)

type queries struct {
	reportsdomain.QueryRepository
	got reportsdomain.AttendanceFilter
}

func (q *queries) ListAttendanceSummaries(_ context.Context, f reportsdomain.AttendanceFilter) ([]reportsdomain.AttendanceSummary, error) {
	q.got = f
	return nil, nil
}

const (
	me    = "00000000-0000-4000-8000-000000000001"
	other = "00000000-0000-4000-8000-000000000002"
	class = "00000000-0000-4000-8000-0000000000c1"
)

func call(t *testing.T, roles, query string) (int, reportsdomain.AttendanceFilter) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	q := &queries{}
	h := report.NewReportsHandler(reportsuc.NewUseCase(q, nil, nil))
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", me)
		c.Set("user_roles", strings.Split(roles, ","))
	})
	r.GET("/reports/attendance", h.Attendance)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/reports/attendance"+query, nil))
	return w.Code, q.got
}

func TestStudentReportIsPinnedToSelf(t *testing.T) {
	code, f := call(t, "siswa", "?groupBy=class&classId="+class)
	if code != 200 || f.StudentUserID != me || f.ClassID != "" {
		t.Fatalf("student must be limited to self and lose class scope: %d %+v", code, f)
	}
	if code, f = call(t, "siswa", ""); code != 200 || f.StudentUserID != me {
		t.Fatalf("%d %+v", code, f)
	}
	if code, f = call(t, "siswa", "?studentUserId="+me); code != 200 || f.StudentUserID != me {
		t.Fatalf("own id is allowed: %d %+v", code, f)
	}
	if code, _ = call(t, "siswa", "?studentUserId="+other); code != 403 {
		t.Fatalf("other student's data must be forbidden, got %d", code)
	}
}

func TestStaffReportIsNotRestricted(t *testing.T) {
	for _, roles := range []string{"admin", "guru_wali", "guru_bk", "guru_mapel", "siswa,guru_wali"} {
		code, f := call(t, roles, "?studentUserId="+other+"&classId="+class)
		if code != 200 || f.StudentUserID != other || f.ClassID != class {
			t.Errorf("%s: %d %+v", roles, code, f)
		}
	}
}

func TestReportValidation(t *testing.T) {
	for _, q := range []string{"?classId=x", "?dateFrom=bad", "?dateTo=bad", "?dateFrom=2026-12-31&dateTo=2026-01-01", "?groupBy=week", "?subjectType=alien"} {
		if code, _ := call(t, "admin", q); code != 422 {
			t.Errorf("%s: %d", q, code)
		}
	}
	if code, f := call(t, "admin", "?subjectType=student&dateFrom=2026-12-01&dateTo=2026-12-31"); code != 200 || f.DateFrom == nil || f.DateTo == nil {
		t.Fatalf("%d %+v", code, f)
	}
}
