package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"

	"limen/internal/adapter/http/response"
	attendancedomain "limen/internal/domain/attendance"
)

const (
	ctxDeviceID   = "device_id"
	ctxReceivedAt = "device_received_at"
)

// DeviceAuth authenticates a gate by its X-Device-Key. The stored credential is
// the hex SHA-256 of the key. The server receive time is captured here, before
// any upstream call, so the gate clock is never trusted.
func DeviceAuth(devices attendancedomain.DeviceRepository, logger *logrus.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		received := time.Now()
		key := strings.TrimSpace(c.GetHeader("X-Device-Key"))
		if key == "" {
			response.AbortError(c, http.StatusUnauthorized, "UNAUTHENTICATED", "device key required")
			return
		}
		sum := sha256.Sum256([]byte(key))
		device, err := devices.FindByCredentialRef(c.Request.Context(), hex.EncodeToString(sum[:]))
		if err != nil || !device.IsActive {
			response.AbortError(c, http.StatusUnauthorized, "UNAUTHENTICATED", "invalid device key")
			return
		}
		if err := devices.TouchLastSeen(c.Request.Context(), device.ID, received); err != nil && logger != nil {
			logger.WithError(err).WithField("device_id", device.ID).Warn("device last_seen update failed")
		}
		c.Set(ctxDeviceID, device.ID)
		c.Set(ctxReceivedAt, received)
		c.Next()
	}
}

// DeviceRateLimiter limits requests per device; place it after DeviceAuth.
func DeviceRateLimiter(redisClient *redis.Client, config *RateLimiterConfig) gin.HandlerFunc {
	return rateLimiterMiddleware(redisClient, config, func(c *gin.Context) string {
		if id, ok := GetDeviceID(c); ok {
			return "rate_limiter:device:" + id
		}
		return "rate_limiter:device_fallback_ip:" + ipKeyPart(c.ClientIP())
	})
}

func GetDeviceID(c *gin.Context) (string, bool) {
	id, ok := c.Get(ctxDeviceID)
	if !ok {
		return "", false
	}
	s, ok := id.(string)
	return s, ok && s != ""
}

func GetReceivedAt(c *gin.Context) time.Time {
	if v, ok := c.Get(ctxReceivedAt); ok {
		if t, ok := v.(time.Time); ok {
			return t
		}
	}
	return time.Now()
}
