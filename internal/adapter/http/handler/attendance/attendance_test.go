package attendance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	handler "limen/internal/adapter/http/handler/attendance"
	attendancedomain "limen/internal/domain/attendance"
	"limen/internal/usecase/attendance/attendancetest"
)

var jkt, _ = time.LoadLocation("Asia/Jakarta")

type env struct {
	w      *attendancetest.World
	engine *gin.Engine
}

func setup(t *testing.T) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := attendancetest.NewWorld()
	w.AddStudent("00000000-0000-4000-8000-000000000001", "c1")
	w.AddStudent("00000000-0000-4000-8000-000000000002", "c1")
	w.SetHomeroom("c1", "wali-1")
	uc := w.UseCase(true)
	h := handler.NewHandler(uc, attendancetest.HolidaysFake{W: w})

	r := gin.New()
	r.Use(func(c *gin.Context) { // stands in for the session middleware
		c.Set("user_id", c.GetHeader("X-User"))
		c.Set("user_roles", strings.Split(c.GetHeader("X-Roles"), ","))
	})
	r.GET("/attendance/records", h.List)
	r.GET("/attendance/records/:recordId", h.Get)
	r.PUT("/attendance/records/:userId/:date", h.Fill)
	r.GET("/attendance/corrections", h.ListCorrections)
	r.POST("/attendance/corrections", h.CreateCorrection)
	r.POST("/attendance/corrections/:correctionId/approve", h.Approve)
	r.POST("/attendance/corrections/:correctionId/reject", h.Reject)
	r.GET("/school-holidays", h.ListHolidays)
	r.POST("/school-holidays", h.CreateHoliday)
	r.DELETE("/school-holidays/:date", h.DeleteHoliday)
	return &env{w: w, engine: r}
}

const (
	s1 = "00000000-0000-4000-8000-000000000001"
	s2 = "00000000-0000-4000-8000-000000000002"
)

func (e *env) do(method, path, user, roles string, body any) (int, map[string]any) {
	var rd *bytes.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			rd = bytes.NewReader([]byte(b))
		default:
			raw, _ := json.Marshal(b)
			rd = bytes.NewReader(raw)
		}
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", user)
	req.Header.Set("X-Roles", roles)
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *env) scan(user string, h, m int) {
	e.w.UseCase(true).RecordScan(context.Background(), user, "d", time.Date(2026, 12, 28, h, m, 0, 0, jkt).UTC(), 1.0)
}

func dataOf(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }
func listOf(m map[string]any) []any          { d, _ := m["data"].([]any); return d }
func errField(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	if det, _ := e["details"].(map[string]any); det != nil {
		if f, _ := det["fields"].([]any); len(f) > 0 {
			return f[0].(map[string]any)["field"].(string)
		}
	}
	code, _ := e["code"].(string)
	return code
}

func TestListRecords(t *testing.T) {
	e := setup(t)
	e.scan(s1, 7, 0)
	e.scan(s2, 7, 30)

	code, body := e.do("GET", "/attendance/records?date=2026-12-28&status=terlambat&page=1&pageSize=5", "t", "guru_mapel", nil)
	items := listOf(body)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["studentName"] == nil || items[0].(map[string]any)["status"] != "terlambat" {
		t.Fatalf("%d %v", code, body)
	}
	if code, body = e.do("GET", "/attendance/records?classId=c-none-uuid", "t", "admin", nil); code != 422 || errField(body) != "classId" {
		t.Fatalf("%d %v", code, body)
	}
	for _, q := range []string{"date=bad", "dateFrom=2026-13-01", "status=cuti", "page=0", "pageSize=999"} {
		if code, _ := e.do("GET", "/attendance/records?"+q, "t", "admin", nil); code != 422 {
			t.Errorf("%s: want 422 got %d", q, code)
		}
	}
	if code, body = e.do("GET", "/attendance/records?dateFrom=2026-12-01&dateTo=2026-12-31", "t", "admin", nil); code != 200 || len(listOf(body)) != 2 {
		t.Fatalf("%d %v", code, body)
	}
}

func TestStudentSeesOnlyOwnRecords(t *testing.T) {
	e := setup(t)
	e.scan(s1, 7, 0)
	e.scan(s2, 7, 0)

	_, body := e.do("GET", "/attendance/records", s1, "siswa", nil)
	items := listOf(body)
	if len(items) != 1 || items[0].(map[string]any)["subjectUserId"] != s1 {
		t.Fatalf("student must be pinned to self: %v", body)
	}
	// trying to ask for someone else or a whole class
	if code, _ := e.do("GET", "/attendance/records?subjectUserId="+s2, s1, "siswa", nil); code != 403 {
		t.Fatalf("want 403 got %d", code)
	}
	_, body = e.do("GET", "/attendance/records?classId=00000000-0000-4000-8000-0000000000c1", s1, "siswa", nil)
	if len(listOf(body)) != 1 {
		t.Fatalf("classId must be ignored for students: %v", body)
	}
	// a user who is both student and teacher is not restricted
	_, body = e.do("GET", "/attendance/records", s1, "siswa,guru_wali", nil)
	if len(listOf(body)) != 2 {
		t.Fatalf("%v", body)
	}
}

func TestGetRecord(t *testing.T) {
	e := setup(t)
	e.scan(s1, 7, 0)
	rec, _ := e.w.FindRecord(s1, time.Date(2026, 12, 28, 0, 0, 0, 0, jkt))

	code, body := e.do("GET", "/attendance/records/"+rec.ID, "t", "admin", nil)
	// fake ids are not UUIDs; the handler must reject them like real ones
	if code != 422 {
		t.Fatalf("non-uuid id must be 422, got %d %v", code, body)
	}
	rec.ID = "11111111-1111-4111-8111-111111111111"
	e.w.Records[rec.ID] = rec
	if code, body = e.do("GET", "/attendance/records/"+rec.ID, "t", "admin", nil); code != 200 || len(dataOf(body)["events"].([]any)) != 1 || dataOf(body)["corrections"] == nil {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("GET", "/attendance/records/"+rec.ID, s1, "siswa", nil); code != 200 {
		t.Fatalf("owner must read own record, got %d", code)
	}
	if code, _ = e.do("GET", "/attendance/records/"+rec.ID, s2, "siswa", nil); code != 404 {
		t.Fatalf("other student must get 404, got %d", code)
	}
	if code, _ = e.do("GET", "/attendance/records/22222222-2222-4222-8222-222222222222", "t", "admin", nil); code != 404 {
		t.Fatalf("want 404 got %d", code)
	}
}

func TestFillManual(t *testing.T) {
	e := setup(t)
	code, body := e.do("PUT", "/attendance/records/"+s1+"/2026-12-28", "wali-1", "guru_wali", map[string]any{"status": "sakit", "note": "demam"})
	if code != 200 || dataOf(body)["status"] != "sakit" || dataOf(body)["source"] != "manual" || dataOf(body)["checkInAt"] != nil {
		t.Fatalf("%d %v", code, body)
	}
	// second fill is rejected: must go through a correction
	if code, body = e.do("PUT", "/attendance/records/"+s1+"/2026-12-28", "wali-1", "guru_wali", map[string]any{"status": "izin"}); code != 409 || errField(body) != "ALREADY_RECORDED" {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("PUT", "/attendance/records/"+s2+"/2026-12-28", "other", "guru_wali", map[string]any{"status": "izin"}); code != 403 {
		t.Fatalf("other homeroom teacher: %d", code)
	}
	if code, _ = e.do("PUT", "/attendance/records/"+s2+"/2026-12-28", "adm", "admin", map[string]any{"status": "izin"}); code != 200 {
		t.Fatalf("admin: %d", code)
	}
	for name, tc := range map[string]struct {
		path string
		body any
	}{
		"bad uuid":    {"/attendance/records/nope/2026-12-28", map[string]any{"status": "izin"}},
		"bad date":    {"/attendance/records/" + s1 + "/28-12-2026", map[string]any{"status": "izin"}},
		"bad status":  {"/attendance/records/" + s1 + "/2026-12-27", map[string]any{"status": "hadir"}},
		"future date": {"/attendance/records/" + s1 + "/2027-01-05", map[string]any{"status": "izin"}},
		"bad json":    {"/attendance/records/" + s1 + "/2026-12-27", "{"},
	} {
		if code, _ := e.do("PUT", tc.path, "adm", "admin", tc.body); code != 422 {
			t.Errorf("%s: want 422 got %d", name, code)
		}
	}
}

func TestCorrectionEndpoints(t *testing.T) {
	e := setup(t)
	e.scan(s1, 7, 40) // terlambat
	rec, _ := e.w.FindRecord(s1, time.Date(2026, 12, 28, 0, 0, 0, 0, jkt))
	const recID = "33333333-3333-4333-8333-333333333333"
	delete(e.w.Records, rec.ID)
	rec.ID = recID
	e.w.Records[recID] = rec

	code, body := e.do("POST", "/attendance/corrections", "wali-1", "guru_wali", map[string]any{"attendanceRecordId": recID, "newStatus": "hadir", "reason": "antre"})
	if code != 201 || dataOf(body)["status"] != "pending" || dataOf(body)["oldStatus"] != "terlambat" {
		t.Fatalf("%d %v", code, body)
	}
	corrID := dataOf(body)["id"].(string)
	// real ids are UUIDs; remap the fake id so the route accepts it
	const uuidCorr = "44444444-4444-4444-8444-444444444444"
	c := e.w.Corrections[corrID]
	delete(e.w.Corrections, corrID)
	c.ID = uuidCorr
	e.w.Corrections[uuidCorr] = c

	if code, body = e.do("POST", "/attendance/corrections", "wali-1", "guru_wali", map[string]any{"attendanceRecordId": recID, "newStatus": "sakit", "reason": "x"}); code != 409 || errField(body) != "CORRECTION_PENDING" {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("POST", "/attendance/corrections", "other", "guru_wali", map[string]any{"attendanceRecordId": recID, "newStatus": "sakit", "reason": "x"}); code != 403 {
		t.Fatalf("%d", code)
	}
	if code, body = e.do("POST", "/attendance/corrections", "adm", "admin", map[string]any{"attendanceRecordId": "bad", "newStatus": "hadir", "reason": "x"}); code != 422 || errField(body) != "attendanceRecordId" {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("POST", "/attendance/corrections", "adm", "admin", map[string]any{"attendanceRecordId": recID, "newStatus": "hadir", "reason": ""}); code != 422 {
		t.Fatalf("%d", code)
	}
	if code, _ = e.do("POST", "/attendance/corrections", "adm", "admin", "{"); code != 422 {
		t.Fatalf("%d", code)
	}

	if code, body = e.do("GET", "/attendance/corrections?status=pending", "wali-1", "guru_wali", nil); code != 200 || len(listOf(body)) != 1 {
		t.Fatalf("%d %v", code, body)
	}
	if _, body = e.do("GET", "/attendance/corrections", "other", "guru_wali", nil); len(listOf(body)) != 0 {
		t.Fatalf("other teacher must see none: %v", body)
	}
	if code, _ = e.do("GET", "/attendance/corrections?status=weird", "adm", "admin", nil); code != 422 {
		t.Fatalf("%d", code)
	}

	// reject needs a note
	if code, body = e.do("POST", "/attendance/corrections/"+uuidCorr+"/reject", "adm", "admin", map[string]any{}); code != 422 || errField(body) != "reviewNote" {
		t.Fatalf("%d %v", code, body)
	}
	if code, body = e.do("POST", "/attendance/corrections/bad/approve", "adm", "admin", nil); code != 422 {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("POST", "/attendance/corrections/55555555-5555-4555-8555-555555555555/approve", "adm", "admin", nil); code != 404 {
		t.Fatalf("%d", code)
	}
	if code, body = e.do("POST", "/attendance/corrections/"+uuidCorr+"/approve", "adm", "admin", map[string]any{"reviewNote": "ok"}); code != 200 || dataOf(body)["status"] != "approved" {
		t.Fatalf("%d %v", code, body)
	}
	if got := e.w.Records[recID]; got.Status != attendancedomain.AttendanceStatusPresent || got.Source != attendancedomain.AttendanceSourceCorrection {
		t.Fatalf("%+v", got)
	}
	if code, body = e.do("POST", "/attendance/corrections/"+uuidCorr+"/approve", "adm", "admin", nil); code != 409 || errField(body) != "CORRECTION_REVIEWED" {
		t.Fatalf("%d %v", code, body)
	}
}

func TestRejectCorrection(t *testing.T) {
	e := setup(t)
	const recID = "33333333-3333-4333-8333-333333333333"
	e.w.Records[recID] = attendancedomain.AttendanceRecord{ID: recID, SubjectUserID: s1, Status: attendancedomain.AttendanceStatusAbsent, AttendanceDate: time.Date(2026, 12, 28, 0, 0, 0, 0, jkt)}
	const corrID = "44444444-4444-4444-8444-444444444444"
	e.w.Corrections[corrID] = attendancedomain.AttendanceCorrection{ID: corrID, AttendanceRecordID: recID, Status: attendancedomain.CorrectionStatusPending, NewStatus: attendancedomain.AttendanceStatusSick}
	code, body := e.do("POST", "/attendance/corrections/"+corrID+"/reject", "adm", "admin", map[string]any{"reviewNote": "tanpa surat"})
	if code != 200 || dataOf(body)["status"] != "rejected" || dataOf(body)["reviewNote"] != "tanpa surat" {
		t.Fatalf("%d %v", code, body)
	}
	if e.w.Records[recID].Status != attendancedomain.AttendanceStatusAbsent {
		t.Fatal("rejection must not change the record")
	}
}

func TestHolidays(t *testing.T) {
	e := setup(t)
	if code, _ := e.do("POST", "/school-holidays", "adm", "admin", map[string]any{"date": "2026-12-25", "name": " Natal "}); code != 201 {
		t.Fatalf("create: %d", code)
	}
	if code, body := e.do("POST", "/school-holidays", "adm", "admin", map[string]any{"date": "2026-12-25", "name": "Natal"}); code != 409 {
		t.Fatalf("duplicate: %d %v", code, body)
	}
	for name, b := range map[string]any{"bad date": map[string]any{"date": "x", "name": "n"}, "no name": map[string]any{"date": "2026-12-26", "name": " "}, "bad json": "{"} {
		if code, _ := e.do("POST", "/school-holidays", "adm", "admin", b); code != 422 {
			t.Errorf("%s: %d", name, code)
		}
	}
	code, body := e.do("GET", "/school-holidays?year=2026", "adm", "admin", nil)
	items := listOf(body)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["name"] != "Natal" || items[0].(map[string]any)["date"] != "2026-12-25" {
		t.Fatalf("%d %v", code, body)
	}
	if _, body = e.do("GET", "/school-holidays?year=2027", "adm", "admin", nil); len(listOf(body)) != 0 {
		t.Fatalf("%v", body)
	}
	if code, _ = e.do("GET", "/school-holidays?year=abc", "adm", "admin", nil); code != 422 {
		t.Fatalf("%d", code)
	}
	if code, _ = e.do("DELETE", "/school-holidays/2026-12-25", "adm", "admin", nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ = e.do("DELETE", "/school-holidays/2026-12-25", "adm", "admin", nil); code != 404 {
		t.Fatalf("delete again: %d", code)
	}
	if code, _ = e.do("DELETE", "/school-holidays/nope", "adm", "admin", nil); code != 422 {
		t.Fatalf("bad date: %d", code)
	}
}
