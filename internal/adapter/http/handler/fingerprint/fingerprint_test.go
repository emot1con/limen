package fingerprint_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"limen/internal/adapter/http/handler/fingerprint"
	"limen/internal/adapter/http/middleware"
	"limen/internal/domain"
	fingerprintdomain "limen/internal/domain/fingerprint"
	userdomain "limen/internal/domain/user"
	attendanceuc "limen/internal/usecase/attendance"
	fingerprintuc "limen/internal/usecase/fingerprint"
)

type gateway struct {
	resp fingerprintdomain.Response
	err  error
}

func (g *gateway) Identify(context.Context, []byte, string) (fingerprintdomain.Response, error) {
	return g.resp, g.err
}
func (g *gateway) Enroll(context.Context, string, string, string) (fingerprintdomain.Response, error) {
	return g.resp, g.err
}
func (g *gateway) EnrollRaw(context.Context, string, []byte, string) (fingerprintdomain.Response, error) {
	return g.resp, g.err
}

type auditRepo struct{ latest map[string]any }

func (a *auditRepo) Save(_ context.Context, r map[string]any) error { a.latest = r; return nil }
func (a *auditRepo) Latest(context.Context) (map[string]any, error) { return a.latest, nil }

type users struct{ userdomain.UserRepository }

func (users) FindByID(context.Context, string) (userdomain.User, error) {
	return userdomain.User{}, domain.ErrNotFound
}

type recorder struct {
	device string
	at     time.Time
}

func (r *recorder) RecordScan(_ context.Context, _ string, device string, at time.Time, _ any) attendanceuc.ScanResult {
	r.device, r.at = device, at
	return attendanceuc.ScanResult{Recorded: true, Status: "hadir"}
}

type templates struct {
	items []fingerprintdomain.TemplateInfo
	err   error
}

func (t templates) ListByUserID(context.Context, string) ([]fingerprintdomain.TemplateInfo, error) {
	return t.items, t.err
}
func (t templates) Delete(context.Context, int64) error { return t.err }

type env struct {
	gw     *gateway
	rec    *recorder
	tpl    *templates
	uc     *fingerprintuc.UseCase
	engine *gin.Engine
}

func setup() *env {
	gin.SetMode(gin.TestMode)
	l := logrus.New()
	l.SetLevel(logrus.PanicLevel)
	e := &env{gw: &gateway{resp: fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": true, "externalUserId": "u1", "score": 70.0}}}, rec: &recorder{}, tpl: &templates{}}
	e.uc = fingerprintuc.NewUseCase(e.gw, &auditRepo{}, users{}, e.rec, l)
	e.uc.SetTemplates(e.tpl)
	h := fingerprint.NewFingerprintHandler(e.uc)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("request_id", "req-1") })
	r.POST("/identify", func(c *gin.Context) {
		c.Set("device_id", "dev-9") // normally set by DeviceAuth
		h.Identify(c)
	})
	r.POST("/identify-noauth", h.Identify)
	r.POST("/enroll", h.Enroll)
	r.POST("/enroll/raw", h.EnrollRaw)
	r.GET("/latest", h.Latest)
	r.GET("/stream", h.Stream)
	r.GET("/subjects/:userId", h.Subject)
	r.DELETE("/templates/:id", h.DeleteTemplate)
	e.engine = r
	return e
}

func (e *env) req(method, path, ctype string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

var capture = bytes.Repeat([]byte{7}, fingerprintuc.FingerprintSize)

func TestIdentifyPassesDeviceAndReturnsAttendance(t *testing.T) {
	e := setup()
	w := e.req("POST", "/identify", "application/octet-stream", capture)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"attendance":{`) || !strings.Contains(w.Body.String(), `"recorded":true`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if e.rec.device != "dev-9" || e.rec.at.IsZero() {
		t.Fatalf("device and receive time must reach the recorder: %+v", e.rec)
	}
}

func TestIdentifyValidation(t *testing.T) {
	e := setup()
	for name, tc := range map[string]struct {
		ctype string
		body  []byte
		want  int
	}{
		"json instead of binary": {"application/json", capture, 400},
		"wrong size":             {"application/octet-stream", []byte("short"), 400},
		"too large":              {"application/octet-stream", bytes.Repeat([]byte{1}, 70*1024), 413},
	} {
		if w := e.req("POST", "/identify-noauth", tc.ctype, tc.body); w.Code != tc.want {
			t.Errorf("%s: got %d want %d (%s)", name, w.Code, tc.want, w.Body.String())
		}
	}
}

func TestUpstreamErrorsAreRelayed(t *testing.T) {
	e := setup()
	e.gw.resp = fingerprintdomain.Response{Status: 409, Body: map[string]any{"success": false, "error": map[string]any{"code": "DUPLICATE_FINGERPRINT", "message": "x"}}}
	w := e.req("POST", "/identify", "application/octet-stream", capture)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "DUPLICATE_FINGERPRINT") {
		t.Fatalf("upstream error.code must be relayed: %d %s", w.Code, w.Body.String())
	}
	e.gw.resp = fingerprintdomain.Response{Status: 500, Body: "oops"}
	if w = e.req("POST", "/identify", "application/octet-stream", capture); w.Code != 500 || !strings.Contains(w.Body.String(), "UPSTREAM_ERROR") {
		t.Fatalf("fallback code: %d %s", w.Code, w.Body.String())
	}
	e.gw.err = errors.New("connection refused")
	if w = e.req("POST", "/identify", "application/octet-stream", capture); w.Code != 502 {
		t.Fatalf("%d", w.Code)
	}
	e.gw.err, e.gw.resp = nil, fingerprintdomain.Response{Status: 200}
	if w = e.req("POST", "/identify-noauth", "application/octet-stream", capture); w.Code != 204 {
		t.Fatalf("empty upstream body: %d", w.Code)
	}
}

func TestEnrollEndpoints(t *testing.T) {
	e := setup()
	e.gw.resp = fingerprintdomain.Response{Status: 200, Body: map[string]any{"ok": true}}
	if w := e.req("POST", "/enroll", "application/json", []byte(`{"externalUserId":"u1","template":"abc"}`)); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, b := range []string{`{`, `{"externalUserId":" ","template":"x"}`, `{"externalUserId":"u1","template":" "}`} {
		if w := e.req("POST", "/enroll", "application/json", []byte(b)); w.Code != 400 {
			t.Errorf("%s: %d", b, w.Code)
		}
	}
	if w := e.req("POST", "/enroll/raw?externalUserId=u1", "application/octet-stream", capture); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if w := e.req("POST", "/enroll/raw", "application/octet-stream", capture); w.Code != 400 {
		t.Fatalf("missing externalUserId: %d", w.Code)
	}
	if w := e.req("POST", "/enroll/raw?externalUserId=u1", "application/octet-stream", []byte("x")); w.Code != 400 {
		t.Fatalf("bad size: %d", w.Code)
	}
	if w := e.req("POST", "/enroll", "application/json", append([]byte(`{"externalUserId":"u","template":"`), bytes.Repeat([]byte("a"), 200*1024)...)); w.Code != 413 {
		t.Fatalf("oversize json: %d", w.Code)
	}
}

func TestSubjectAndTemplateDeletion(t *testing.T) {
	e := setup()
	e.tpl.items = []fingerprintdomain.TemplateInfo{{ID: 4, CreatedAt: time.Unix(1, 0)}, {ID: 5}}
	const uid = "00000000-0000-4000-8000-000000000001"
	w := e.req("GET", "/subjects/"+uid, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"templateCount":2`) || !strings.Contains(w.Body.String(), `"fingerprintId":4`) || strings.Contains(w.Body.String(), `"id":`) || strings.Contains(w.Body.String(), "template\":\"") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	e.tpl.items = nil
	if w = e.req("GET", "/subjects/"+uid, "", nil); !strings.Contains(w.Body.String(), `"templates":[]`) {
		t.Fatalf("empty list must be [] not null: %s", w.Body.String())
	}
	if w = e.req("GET", "/subjects/not-a-uuid", "", nil); w.Code != 422 {
		t.Fatalf("%d", w.Code)
	}
	e.tpl.err = errors.New("db")
	if w = e.req("GET", "/subjects/"+uid, "", nil); w.Code != 500 {
		t.Fatalf("%d", w.Code)
	}
	e.tpl.err = nil
	if w = e.req("DELETE", "/templates/4", "", nil); w.Code != 204 {
		t.Fatalf("%d", w.Code)
	}
	e.tpl.err = domain.ErrNotFound
	if w = e.req("DELETE", "/templates/4", "", nil); w.Code != 404 {
		t.Fatalf("%d", w.Code)
	}
	for _, id := range []string{"abc", "0", "-3"} {
		if w = e.req("DELETE", "/templates/"+id, "", nil); w.Code != 422 {
			t.Errorf("id %s: %d", id, w.Code)
		}
	}
}

func TestLatest(t *testing.T) {
	e := setup()
	e.req("POST", "/identify", "application/octet-stream", capture)
	if w := e.req("GET", "/latest", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "scanId") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// syncWriter lets the test read the SSE body while the handler is still writing.
type syncWriter struct {
	mu   sync.Mutex
	hdr  http.Header
	buf  bytes.Buffer
	code int
}

func newSyncWriter() *syncWriter          { return &syncWriter{hdr: http.Header{}, code: http.StatusOK} }
func (w *syncWriter) Header() http.Header { return w.hdr }
func (w *syncWriter) WriteHeader(c int) {
	w.mu.Lock()
	w.code = c
	w.mu.Unlock()
}
func (w *syncWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(b)
}
func (w *syncWriter) Flush() {}
func (w *syncWriter) body() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestStreamSendsHeadersLatestAndLiveEvents(t *testing.T) {
	e := setup()
	e.req("POST", "/identify", "application/octet-stream", capture) // becomes "latest"

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/stream", nil).WithContext(ctx)
	w := newSyncWriter()
	done := make(chan struct{})
	go func() { e.engine.ServeHTTP(w, req); close(done) }()

	deadline := time.After(2 * time.Second)
	for !strings.Contains(w.body(), "scanId") {
		select {
		case <-deadline:
			t.Fatalf("latest event not sent: %q", w.body())
		case <-time.After(5 * time.Millisecond):
		}
	}
	e.uc.Store().Record(map[string]any{"matched": false, "marker": "live"})
	for !strings.Contains(w.body(), "live") {
		select {
		case <-deadline:
			t.Fatalf("live event not sent: %q", w.body())
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not stop after client left")
	}
	h := w.Header()
	if h.Get("Content-Type") != "text/event-stream" || h.Get("X-Accel-Buffering") != "no" || h.Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers: %v", h)
	}
	if w.code != http.StatusOK || !strings.HasPrefix(w.body(), ": connected") {
		t.Fatalf("%d %q", w.code, w.body())
	}
}

var _ = middleware.GetDeviceID

type captureGateway struct {
	gateway
	requestID string
}

func (g *captureGateway) Identify(_ context.Context, _ []byte, id string) (fingerprintdomain.Response, error) {
	g.requestID = id
	return fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": false}}, nil
}

func TestCorrelationIDIsForwardedUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	l := logrus.New()
	l.SetLevel(logrus.PanicLevel)
	for header, want := range map[string]string{"X-Request-Id": "r-1", "X-Correlation-Id": "c-1", "X-Trace-Id": "t-1", "": ""} {
		gw := &captureGateway{}
		h := fingerprint.NewFingerprintHandler(fingerprintuc.NewUseCase(gw, &auditRepo{}, users{}, nil, l))
		r := gin.New()
		r.POST("/identify", h.Identify)
		req := httptest.NewRequest("POST", "/identify", bytes.NewReader(capture))
		req.Header.Set("Content-Type", "application/octet-stream")
		if header != "" {
			req.Header.Set(header, want)
		}
		r.ServeHTTP(httptest.NewRecorder(), req)
		if gw.requestID != want {
			t.Errorf("%q: got %q want %q", header, gw.requestID, want)
		}
	}
}
