package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"

	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
)

type fakeDevices struct {
	attendancedomain.DeviceRepository
	byHash   map[string]attendancedomain.Device
	touched  string
	touchErr error
}

func (f *fakeDevices) FindByCredentialRef(_ context.Context, ref string) (attendancedomain.Device, error) {
	d, ok := f.byHash[ref]
	if !ok {
		return attendancedomain.Device{}, domain.ErrNotFound
	}
	return d, nil
}
func (f *fakeDevices) TouchLastSeen(_ context.Context, id string, _ time.Time) error {
	f.touched = id
	return f.touchErr
}

func hashOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func run(repo *fakeDevices, header string) (*httptest.ResponseRecorder, map[string]any) {
	gin.SetMode(gin.TestMode)
	seen := map[string]any{}
	logger := logrus.New()
	logger.SetLevel(logrus.PanicLevel)
	r := gin.New()
	r.POST("/identify", DeviceAuth(repo, logger), func(c *gin.Context) {
		id, ok := GetDeviceID(c)
		seen["id"], seen["ok"], seen["at"] = id, ok, GetReceivedAt(c)
		c.Status(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodPost, "/identify", nil)
	if header != "" {
		req.Header.Set("X-Device-Key", header)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w, seen
}

func TestDeviceAuth(t *testing.T) {
	repo := &fakeDevices{byHash: map[string]attendancedomain.Device{
		hashOf("good-key"):    {ID: "dev-1", IsActive: true},
		hashOf("retired-key"): {ID: "dev-2", IsActive: false},
	}}
	before := time.Now()

	w, seen := run(repo, "good-key")
	if w.Code != http.StatusNoContent || seen["id"] != "dev-1" || repo.touched != "dev-1" {
		t.Fatalf("valid key rejected: %d %v", w.Code, seen)
	}
	if at := seen["at"].(time.Time); at.Before(before) || time.Since(at) > time.Minute {
		t.Fatalf("received time must be server time, got %v", at)
	}

	for name, key := range map[string]string{"missing": "", "unknown": "wrong", "inactive": "retired-key", "blank": "   "} {
		w, seen := run(repo, key)
		if w.Code != http.StatusUnauthorized || len(seen) != 0 {
			t.Fatalf("%s: want 401 and handler not called, got %d", name, w.Code)
		}
	}

	// a failing last_seen update must not block a valid scan
	repo.touchErr = errors.New("db")
	if w, _ := run(repo, "good-key"); w.Code != http.StatusNoContent {
		t.Fatalf("touch failure blocked request: %d", w.Code)
	}
}

func TestDeviceContextHelpersWithoutAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if _, ok := GetDeviceID(c); ok {
		t.Fatal("no device expected")
	}
	if time.Since(GetReceivedAt(c)) > time.Minute {
		t.Fatal("fallback must be now")
	}
	c.Set(ctxDeviceID, 42)
	if _, ok := GetDeviceID(c); ok {
		t.Fatal("wrong type must not pass")
	}
	c.Set(ctxReceivedAt, "bad")
	if time.Since(GetReceivedAt(c)) > time.Minute {
		t.Fatal("wrong type falls back to now")
	}
}

func TestDeviceRateLimiterKeysPerDeviceAndFailsOpen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	for name, tc := range map[string]struct {
		cfg    *RateLimiterConfig
		device bool
		want   int
	}{
		"fail open with device":    {CustomRateLimiter(30, 2), true, http.StatusNoContent},
		"fail open without device": {CustomRateLimiter(30, 2), false, http.StatusNoContent},
		"fail closed":              {CustomRateLimiter(30, 2).WithFailClosed(), true, http.StatusServiceUnavailable},
		"limiter disabled":         {nil, true, http.StatusNoContent},
	} {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if tc.device {
				c.Set(ctxDeviceID, "dev-1")
			}
		})
		r.GET("/", DeviceRateLimiter(rdb, tc.cfg), func(c *gin.Context) { c.Status(http.StatusNoContent) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != tc.want {
			t.Errorf("%s: got %d want %d", name, w.Code, tc.want)
		}
	}
}
