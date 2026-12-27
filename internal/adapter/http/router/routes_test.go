package router

import (
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"

	"limen/internal/platform/cache"
	"limen/internal/platform/config"
)

// New panics on conflicting gin routes; this guards route registration.
func TestNewRegistersRoutes(t *testing.T) {
	cfg := &config.Config{CorsAllowedOrigins: []string{"http://localhost"}}
	r := New(nil, redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"}), cache.NewNoop(), cfg, logrus.New(), nil)
	if len(r.Routes()) == 0 {
		t.Fatal("no routes")
	}
}
