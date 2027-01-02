package semester

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	semesteruc "limen/internal/usecase/semester"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

const id = "11111111-1111-4111-8111-111111111111"

type fakeRepo struct{ err error }

func (f *fakeRepo) Create(context.Context, academicdomain.Semester) (string, error) {
	return id, f.err
}
func (f *fakeRepo) FindByID(context.Context, string) (academicdomain.Semester, error) {
	return academicdomain.Semester{ID: id, AcademicYear: "2026/2027", Term: 1}, nil
}
func (f *fakeRepo) List(context.Context, int, int) ([]academicdomain.Semester, int64, error) {
	return []academicdomain.Semester{{ID: id}}, 1, f.err
}
func (f *fakeRepo) Update(context.Context, academicdomain.Semester) error { return f.err }
func (f *fakeRepo) Delete(context.Context, string) error                  { return f.err }

func TestSemesterHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	body := `{"academicYear":"2026/2027","term":1,"startDate":"2026-07-13","endDate":"2026-12-19"}`
	dates := `{"startDate":"2026-07-13","endDate":"2026-12-19"}`

	for _, tc := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		contains                 string
	}{
		{"list", "GET", "/semesters", "", nil, 200, `"total":1`},
		{"list bad page", "GET", "/semesters?page=0", "", nil, 422, "page"},
		{"list failure", "GET", "/semesters", "", io.ErrUnexpectedEOF, 500, "INTERNAL_ERROR"},
		{"create", "POST", "/semesters", body, nil, 201, `"startDate":"2026-07-13"`},
		{"create bad json", "POST", "/semesters", "{", nil, 422, "invalid request body"},
		{"create missing fields", "POST", "/semesters", "{}", nil, 422, "VALIDATION_ERROR"},
		{"create duplicate", "POST", "/semesters", body, domain.ErrAlreadyExists, 409, `"field":"term"`},
		{"update", "PUT", "/semesters/" + id, dates, nil, 200, `"endDate":"2026-12-19"`},
		{"update bad id", "PUT", "/semesters/x", dates, nil, 422, "semesterId"},
		{"update bad json", "PUT", "/semesters/" + id, "{", nil, 422, "invalid request body"},
		{"update empty", "PUT", "/semesters/" + id, "{}", nil, 422, "at least one field"},
		{"update failure", "PUT", "/semesters/" + id, dates, domain.ErrNotFound, 404, "NOT_FOUND"},
		{"delete", "DELETE", "/semesters/" + id, "", nil, 204, ""},
		{"delete bad id", "DELETE", "/semesters/x", "", nil, 422, "semesterId"},
		{"delete in use", "DELETE", "/semesters/" + id, "", domain.ErrConflict, 409, "resource is in use"},
	} {
		h := NewSemesterHandler(semesteruc.NewUseCase(&fakeRepo{err: tc.err}, logger))
		r := gin.New()
		r.GET("/semesters", h.List)
		r.POST("/semesters", h.Create)
		r.PUT("/semesters/:semesterId", h.Update)
		r.DELETE("/semesters/:semesterId", h.Delete)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: %d %s (want %d %q)", tc.name, w.Code, w.Body, tc.status, tc.contains)
		}
	}
}
