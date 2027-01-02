package schedule

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	userdomain "limen/internal/domain/user"
	scheduleuc "limen/internal/usecase/schedule"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

const id = "11111111-1111-4111-8111-111111111111"

type fakeSchedules struct {
	filter academicdomain.ScheduleFilter
	saved  academicdomain.Schedule
	err    error
}

func (f *fakeSchedules) Create(_ context.Context, s academicdomain.Schedule) (string, error) {
	f.saved = s
	return id, f.err
}
func (f *fakeSchedules) FindByID(context.Context, string) (academicdomain.Schedule, error) {
	item := f.saved
	item.ID = id
	return item, nil
}
func (f *fakeSchedules) List(_ context.Context, filter academicdomain.ScheduleFilter, _, _ int) ([]academicdomain.Schedule, int64, error) {
	f.filter = filter
	return []academicdomain.Schedule{f.saved}, 1, f.err
}
func (f *fakeSchedules) Update(_ context.Context, s academicdomain.Schedule) error {
	f.saved = s
	return f.err
}
func (f *fakeSchedules) Delete(context.Context, string) error { return f.err }

type fakeSemesters struct {
	academicdomain.SemesterRepository
}

func (fakeSemesters) FindByID(context.Context, string) (academicdomain.Semester, error) {
	return academicdomain.Semester{}, nil
}

type fakeClasses struct{ academicdomain.ClassRepository }

func (fakeClasses) FindByID(context.Context, string) (academicdomain.Class, error) {
	return academicdomain.Class{}, nil
}

type fakeSubjects struct {
	academicdomain.SubjectRepository
}

func (fakeSubjects) FindByID(context.Context, string) (academicdomain.Subject, error) {
	return academicdomain.Subject{}, nil
}

type fakeUsers struct{ userdomain.UserRepository }

func (fakeUsers) FindByID(context.Context, string) (userdomain.User, error) {
	return userdomain.User{}, nil
}

func serve(repo *fakeSchedules, method, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	h := NewScheduleHandler(scheduleuc.NewUseCase(repo, fakeSemesters{}, fakeClasses{}, fakeSubjects{}, fakeUsers{}, nil, 0, logger))
	r := gin.New()
	r.GET("/schedules", h.ListSchedules)
	r.POST("/schedules", h.CreateSchedule)
	r.PUT("/schedules/:scheduleId", h.UpdateSchedule)
	r.DELETE("/schedules/:scheduleId", h.DeleteSchedule)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func existing() academicdomain.Schedule {
	start, _ := time.Parse("15:04", "07:00")
	return academicdomain.Schedule{SemesterID: id, ClassID: id, SubjectID: id, DayOfWeek: 1, StartTime: start, EndTime: start.Add(time.Hour), Kind: academicdomain.ScheduleKindLesson}
}

func TestListFiltersBySemester(t *testing.T) {
	repo := &fakeSchedules{saved: existing()}
	w := serve(repo, "GET", "/schedules?semesterId="+id+"&kind=pelajaran&classId="+id, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"semesterId":"`+id+`"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if repo.filter.SemesterID != id || repo.filter.Kind != academicdomain.ScheduleKindLesson {
		t.Fatalf("filter not passed: %+v", repo.filter)
	}
}

func TestScheduleHandlerResponses(t *testing.T) {
	create := `{"semesterId":"` + id + `","classId":"` + id + `","subjectId":"` + id + `","teacherUserId":"` + id + `","dayOfWeek":1,"startTime":"07:00","endTime":"08:00","kind":"pelajaran"}`
	item := "/schedules/" + id

	for _, tc := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		contains                 string
	}{
		{"list bad semester", "GET", "/schedules?semesterId=x", "", nil, 422, "semesterId"},
		{"list bad page", "GET", "/schedules?page=0", "", nil, 422, "page"},
		{"list bad kind", "GET", "/schedules?kind=x", "", nil, 422, "kind"},
		{"list bad day", "GET", "/schedules?dayOfWeek=9", "", nil, 422, "dayOfWeek"},
		{"list bad range", "GET", "/schedules?dateFrom=x", "", nil, 422, "dateFrom"},
		{"list range", "GET", "/schedules?dateFrom=2027-01-04&dateTo=2027-01-05", "", nil, 200, `"total":1`},
		{"list day outside range", "GET", "/schedules?dayOfWeek=7&dateFrom=2027-01-04&dateTo=2027-01-04", "", nil, 200, `"total":0`},
		{"list failure", "GET", "/schedules", "", io.ErrUnexpectedEOF, 500, "INTERNAL_ERROR"},
		{"create", "POST", "/schedules", create, nil, 201, `"semesterId":"` + id},
		{"create bad json", "POST", "/schedules", "{", nil, 422, "invalid request body"},
		{"create without semester", "POST", "/schedules", `{}`, nil, 422, "semesterId"},
		{"create bad teacher", "POST", "/schedules", `{"teacherUserId":"x"}`, nil, 422, "teacherUserId"},
		{"create failure", "POST", "/schedules", create, domain.ErrConflict, 409, "CONFLICT"},
		{"update all", "PUT", item, create, nil, 200, `"startTime":"07:00"`},
		{"update bad id", "PUT", "/schedules/x", create, nil, 422, "scheduleId"},
		{"update bad json", "PUT", item, "{", nil, 422, "invalid request body"},
		{"update wrong type", "PUT", item, `{"dayOfWeek":"x"}`, nil, 422, "invalid request body"},
		{"update empty", "PUT", item, `{}`, nil, 422, "at least one field"},
		{"update null semester", "PUT", item, `{"semesterId":null}`, nil, 422, "semesterId"},
		{"update bad semester", "PUT", item, `{"semesterId":"x"}`, nil, 422, "semesterId"},
		{"update null class", "PUT", item, `{"classId":null}`, nil, 422, "classId"},
		{"update bad class", "PUT", item, `{"classId":"x"}`, nil, 422, "classId"},
		{"update null subject", "PUT", item, `{"subjectId":null}`, nil, 422, "subjectId"},
		{"update bad subject", "PUT", item, `{"subjectId":"x"}`, nil, 422, "subjectId"},
		{"update bad teacher", "PUT", item, `{"teacherUserId":"x"}`, nil, 422, "teacherUserId"},
		{"update null day", "PUT", item, `{"dayOfWeek":null}`, nil, 422, "dayOfWeek"},
		{"update bad day", "PUT", item, `{"dayOfWeek":8}`, nil, 422, "dayOfWeek"},
		{"update null start", "PUT", item, `{"startTime":null}`, nil, 422, "invalid request body"},
		{"update null end", "PUT", item, `{"endTime":null}`, nil, 422, "invalid request body"},
		{"update null kind", "PUT", item, `{"kind":null}`, nil, 422, "invalid request body"},
		{"update bad kind", "PUT", item, `{"kind":"x"}`, nil, 422, "kind"},
		{"update failure", "PUT", item, create, domain.ErrNotFound, 404, "NOT_FOUND"},
		{"delete", "DELETE", item, "", nil, 204, ""},
		{"delete bad id", "DELETE", "/schedules/x", "", nil, 422, "scheduleId"},
		{"delete failure", "DELETE", item, "", domain.ErrNotFound, 404, "NOT_FOUND"},
	} {
		w := serve(&fakeSchedules{saved: existing(), err: tc.err}, tc.method, tc.path, tc.body)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: %d %s (want %d %q)", tc.name, w.Code, w.Body, tc.status, tc.contains)
		}
	}
}
