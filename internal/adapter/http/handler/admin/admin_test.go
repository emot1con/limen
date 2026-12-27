package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"limen/internal/adapter/http/handler/admin"
	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
	"limen/internal/platform/cache"
	deviceuc "limen/internal/usecase/device"
	settingsuc "limen/internal/usecase/settings"
)

type settingsRepo struct {
	s attendancedomain.SchoolSettings
}

func (r *settingsRepo) Create(_ context.Context, s attendancedomain.SchoolSettings) error {
	r.s = s
	return nil
}
func (r *settingsRepo) Get(context.Context) (attendancedomain.SchoolSettings, error) { return r.s, nil }
func (r *settingsRepo) Update(_ context.Context, s attendancedomain.SchoolSettings) error {
	r.s = s
	return nil
}

type deviceRepo struct {
	attendancedomain.DeviceRepository
	d attendancedomain.Device
}

func (r *deviceRepo) FindByID(_ context.Context, id string) (attendancedomain.Device, error) {
	if id != r.d.ID {
		return attendancedomain.Device{}, domain.ErrNotFound
	}
	return r.d, nil
}
func (r *deviceRepo) Update(_ context.Context, d attendancedomain.Device) error { r.d = d; return nil }

const devID = "00000000-0000-4000-8000-0000000000d1"

func setup() (*gin.Engine, *settingsRepo, *deviceRepo) {
	gin.SetMode(gin.TestMode)
	clock := func(s string) time.Time { t, _ := time.Parse("15:04", s); return t }
	sr := &settingsRepo{s: attendancedomain.SchoolSettings{ID: 1, FirstEntryTime: clock("07:00"), AbsentCutoffTime: clock("15:00"), Timezone: "Asia/Jakarta"}}
	hash := deviceuc.HashKey("old-key")
	dr := &deviceRepo{d: attendancedomain.Device{ID: devID, Name: "Gerbang", IsActive: true, CredentialRef: &hash}}
	h := admin.NewAdminHandler(
		settingsuc.NewUseCase(sr, cache.NewNoop(), time.Hour, nil),
		deviceuc.NewUseCase(dr, cache.NewNoop(), time.Hour, nil),
		nil,
	)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user_id", "adm") })
	r.GET("/settings/school", h.GetSettings)
	r.PUT("/settings/school", h.UpdateSettings)
	r.POST("/devices/:deviceId/rotate-key", h.RotateDeviceKey)
	return r, sr, dr
}

func do(r *gin.Engine, method, path string, body any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestSettingsExposeAndUpdateCutoff(t *testing.T) {
	r, repo, _ := setup()
	code, body := do(r, "GET", "/settings/school", nil)
	if code != 200 || body["data"].(map[string]any)["absentCutoffTime"] != "15:00" {
		t.Fatalf("%d %v", code, body)
	}
	code, body = do(r, "PUT", "/settings/school", map[string]any{"firstEntryTime": "07:15", "lateToleranceMinutes": 10, "absentCutoffTime": "14:00"})
	d := body["data"].(map[string]any)
	if code != 200 || d["absentCutoffTime"] != "14:00" || d["firstEntryTime"] != "07:15" || repo.s.AbsentCutoffTime.Format("15:04") != "14:00" {
		t.Fatalf("%d %v", code, body)
	}
	// cutoff must come after the first entry time
	if code, _ = do(r, "PUT", "/settings/school", map[string]any{"firstEntryTime": "07:15", "absentCutoffTime": "07:00"}); code != 422 {
		t.Fatalf("cutoff before entry: %d", code)
	}
	if code, _ = do(r, "PUT", "/settings/school", map[string]any{"firstEntryTime": "07:15", "absentCutoffTime": "late"}); code != 422 {
		t.Fatalf("malformed cutoff: %d", code)
	}
	if code, _ = do(r, "PUT", "/settings/school", map[string]any{"firstEntryTime": ""}); code != 422 {
		t.Fatalf("missing entry: %d", code)
	}
}

func TestRotateDeviceKey(t *testing.T) {
	r, _, repo := setup()
	oldHash := *repo.d.CredentialRef
	code, body := do(r, "POST", "/devices/"+devID+"/rotate-key", nil)
	d, _ := body["data"].(map[string]any)
	key, _ := d["deviceKey"].(string)
	if code != 200 || key == "" || *repo.d.CredentialRef == oldHash || *repo.d.CredentialRef != deviceuc.HashKey(key) {
		t.Fatalf("%d %v", code, body)
	}
	if _, leaked := d["credentialRef"]; leaked {
		t.Fatal("hash must never be returned")
	}
	if code, _ = do(r, "POST", "/devices/00000000-0000-4000-8000-0000000000d2/rotate-key", nil); code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", code)
	}
	if code, _ = do(r, "POST", "/devices/not-a-uuid/rotate-key", nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("bad id: %d", code)
	}
}

func TestUpdateSettingsRejectsBadInput(t *testing.T) {
	r, _, _ := setup()
	for name, body := range map[string]any{
		"malformed json":     "{",
		"negative tolerance": map[string]any{"firstEntryTime": "07:00", "lateToleranceMinutes": -1},
		"bad time":           map[string]any{"firstEntryTime": "7am"},
	} {
		if code, _ := do(r, "PUT", "/settings/school", body); code != 422 {
			t.Errorf("%s: got %d", name, code)
		}
	}
}
