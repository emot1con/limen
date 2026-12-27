package fingerprint

import (
	"context"
	"errors"
	"testing"
	"time"

	"limen/internal/domain"
	fingerprintdomain "limen/internal/domain/fingerprint"
	userdomain "limen/internal/domain/user"
	attendanceuc "limen/internal/usecase/attendance"
)

type fakeRecorder struct {
	calls  int
	userID string
	device string
	at     time.Time
	score  any
}

func (f *fakeRecorder) RecordScan(_ context.Context, userID, deviceID string, at time.Time, score any) attendanceuc.ScanResult {
	f.calls++
	f.userID, f.device, f.at, f.score = userID, deviceID, at, score
	return attendanceuc.ScanResult{Recorded: true, Status: "hadir", Date: "2026-12-28"}
}

type fakeTemplates struct {
	items  []fingerprintdomain.TemplateInfo
	err    error
	delID  int64
	delErr error
}

func (f *fakeTemplates) ListByUserID(context.Context, string) ([]fingerprintdomain.TemplateInfo, error) {
	return f.items, f.err
}
func (f *fakeTemplates) Delete(_ context.Context, id int64) error { f.delID = id; return f.delErr }

func TestIdentifyAddsAttendance(t *testing.T) {
	uc, gw, repo, users := setupFingerprintUseCase()
	rec := &fakeRecorder{}
	uc.attendance = rec
	users.users["u1"] = userdomain.User{ID: "u1", FullName: "Aulia"}
	received := time.Date(2026, 12, 28, 0, 5, 12, 0, time.UTC)

	gw.identifyResp = fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": true, "externalUserId": "u1", "score": 62.4}}
	resp, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{DeviceID: "dev-1", ReceivedAt: received})
	if err != nil {
		t.Fatal(err)
	}
	body := resp.Body.(map[string]any)
	att, ok := body["attendance"].(map[string]any)
	if !ok || att["recorded"] != true || att["status"] != "hadir" {
		t.Fatalf("attendance missing: %+v", body)
	}
	if rec.userID != "u1" || rec.device != "dev-1" || !rec.at.Equal(received) || rec.score != 62.4 {
		t.Fatalf("recorder got %+v", rec)
	}
	if repo.saved["attendance"] == nil {
		t.Fatal("attendance must reach the audit log / SSE payload")
	}
	if latest, _ := uc.Latest(context.Background()); latest["attendance"] == nil {
		t.Fatal("attendance must reach SSE store")
	}
}

func TestIdentifyAttendanceNullWhenNotMatched(t *testing.T) {
	uc, gw, _, _ := setupFingerprintUseCase()
	rec := &fakeRecorder{}
	uc.attendance = rec
	gw.identifyResp = fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": false}}
	resp, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{})
	if err != nil {
		t.Fatal(err)
	}
	body := resp.Body.(map[string]any)
	if v, present := body["attendance"]; !present || v != nil || rec.calls != 0 {
		t.Fatalf("attendance must be null and recorder untouched: %+v calls=%d", body, rec.calls)
	}
}

func TestIdentifyDefaultsReceivedTimeAndSurvivesNoRecorder(t *testing.T) {
	uc, gw, _, _ := setupFingerprintUseCase()
	gw.identifyResp = fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": true, "externalUserId": "u1"}}
	resp, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{})
	if err != nil || resp.Body.(map[string]any)["attendance"] != nil {
		t.Fatalf("%v %+v", err, resp.Body)
	}
	rec := &fakeRecorder{}
	uc.attendance = rec
	if _, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{}); err != nil || rec.at.IsZero() {
		t.Fatalf("zero ReceivedAt must default to now: %v %v", err, rec.at)
	}
}

func TestIdentifyGatewayErrorAndNonMapBody(t *testing.T) {
	uc, gw, _, _ := setupFingerprintUseCase()
	gw.identifyErr = errors.New("down")
	if _, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{}); err == nil {
		t.Fatal("expected gateway error")
	}
	gw.identifyErr = nil
	gw.identifyResp = fingerprintdomain.Response{Status: 200, Body: "plain"}
	resp, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{})
	if err != nil || resp.Body != "plain" {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestEnrichKeepsResultWhenUserMissing(t *testing.T) {
	uc, gw, _, _ := setupFingerprintUseCase()
	gw.identifyResp = fingerprintdomain.Response{Status: 200, Body: map[string]any{"matched": true, "externalUserId": "ghost"}}
	resp, err := uc.Identify(context.Background(), make([]byte, FingerprintSize), "r", ScanMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, has := resp.Body.(map[string]any)["fullName"]; has {
		t.Fatal("unknown user must not be enriched")
	}
}

func TestTemplates(t *testing.T) {
	uc, _, _, _ := setupFingerprintUseCase()
	tpl := &fakeTemplates{items: []fingerprintdomain.TemplateInfo{{ID: 1}, {ID: 2}}}
	uc.SetTemplates(tpl)
	items, err := uc.Templates(context.Background(), "u1")
	if err != nil || len(items) != 2 {
		t.Fatalf("%v %v", items, err)
	}
	if err := uc.DeleteTemplate(context.Background(), 7); err != nil || tpl.delID != 7 {
		t.Fatalf("%v %d", err, tpl.delID)
	}
	tpl.err, tpl.delErr = errors.New("db"), domain.ErrNotFound
	if _, err := uc.Templates(context.Background(), "u1"); err == nil {
		t.Fatal("expected error")
	}
	if err := uc.DeleteTemplate(context.Background(), 7); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestLatestFallsBackToRepository(t *testing.T) {
	uc, _, repo, _ := setupFingerprintUseCase()
	if _, err := uc.Latest(context.Background()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("empty repo: %v", err)
	}
	repo.latest = map[string]any{"matched": true}
	got, err := uc.Latest(context.Background())
	if err != nil || got["matched"] != true {
		t.Fatalf("%v %v", got, err)
	}
}

func TestEnrollGatewayErrorsAndNilLogger(t *testing.T) {
	uc, gw, _, _ := setupFingerprintUseCase()
	gw.enrollErr = errors.New("down")
	if _, err := uc.Enroll(context.Background(), "u", "tpl", "r"); err == nil {
		t.Fatal("enroll must surface gateway errors")
	}
	if _, err := uc.EnrollRaw(context.Background(), "u", make([]byte, FingerprintSize), "r"); err == nil {
		t.Fatal("enroll raw must surface gateway errors")
	}
	if NewUseCase(gw, nil, nil, nil, nil).logger == nil {
		t.Fatal("nil logger must default")
	}
}
