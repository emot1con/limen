package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv                 string
	LogLevel               string
	AppPort                int
	PostgresHost           string
	PostgresPort           int
	PostgresUser           string
	PostgresPassword       string
	PostgresDB             string
	PostgresSSLMode        string
	PostgresRetryAttempts  int
	PostgresInitialBackoff time.Duration
	PostgresMaxBackoff     time.Duration
	RedisHost              string
	RedisPort              int
	RedisPassword          string
	RedisDB                int
	RedisRetryAttempts     int
	RedisInitialBackoff    time.Duration
	RedisMaxBackoff        time.Duration
	FingerprintServiceURL  string
	FingerprintAPIKey      string
	CorsAllowedOrigins     []string
	AttendanceFromScan     bool
	AttendanceStartDate    string
	CacheEnabled           bool
	CacheKeyPrefix         string
	CacheTTLSchoolSettings time.Duration
	CacheTTLPassingGrades  time.Duration
	CacheTTLAcademic       time.Duration
	CacheTTLSchedules      time.Duration
	CacheTTLQuiz           time.Duration
	OtelEnabled            bool
	OtelEndpoint           string
	OtelServiceName        string
	LokiEnabled            bool
	LokiURL                string
}

func LoadConfig() (*Config, error) {
	cfg := &Config{
		AppEnv:                 getEnv("APP_ENV", "development"),
		LogLevel:               getEnv("LOG_LEVEL", "info"),
		PostgresHost:           getEnv("POSTGRES_HOST", "localhost"),
		PostgresUser:           getEnv("POSTGRES_USER", "postgres"),
		PostgresPassword:       getEnv("POSTGRES_PASSWORD", ""),
		PostgresDB:             getEnv("POSTGRES_DB", "limen"),
		PostgresSSLMode:        getEnv("POSTGRES_SSLMODE", "disable"),
		RedisHost:              getEnv("REDIS_HOST", "localhost"),
		RedisPassword:          getEnv("REDIS_PASSWORD", ""),
		PostgresInitialBackoff: getEnvDuration("POSTGRES_RETRY_INITIAL_BACKOFF", time.Second),
		PostgresMaxBackoff:     getEnvDuration("POSTGRES_RETRY_MAX_BACKOFF", 10*time.Second),
		RedisInitialBackoff:    getEnvDuration("REDIS_RETRY_INITIAL_BACKOFF", time.Second),
		RedisMaxBackoff:        getEnvDuration("REDIS_RETRY_MAX_BACKOFF", 10*time.Second),
		FingerprintServiceURL:  getEnv("FINGERPRINT_SERVICE_URL", "http://localhost:5001"),
		FingerprintAPIKey:      firstNonEmpty(getEnv("FINGERPRINT_API_KEY", ""), getEnv("ApiKey__Value", "")),
		CorsAllowedOrigins:     getEnvList("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
		AttendanceFromScan:     getEnvBool("ATTENDANCE_FROM_SCAN", false),
		AttendanceStartDate:    getEnv("ATTENDANCE_START_DATE", ""),
		CacheEnabled:           getEnvBool("CACHE_ENABLED", true),
		CacheKeyPrefix:         getEnv("CACHE_KEY_PREFIX", "limen:cache"),
		CacheTTLSchoolSettings: getEnvDuration("CACHE_TTL_SCHOOL_SETTINGS", time.Hour),
		CacheTTLPassingGrades:  getEnvDuration("CACHE_TTL_PASSING_GRADES", 12*time.Hour),
		CacheTTLAcademic:       getEnvDuration("CACHE_TTL_ACADEMIC", 20*time.Minute),
		CacheTTLSchedules:      getEnvDuration("CACHE_TTL_SCHEDULES", 20*time.Minute),
		CacheTTLQuiz:           getEnvDuration("CACHE_TTL_QUIZ", 10*time.Minute),
		OtelEnabled:            getEnv("APP_ENV", "development") == "production" && getEnvBool("OTEL_ENABLED", true),
		OtelEndpoint:           getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		OtelServiceName:        getEnv("OTEL_SERVICE_NAME", "limen-api"),
		LokiEnabled:            getEnv("APP_ENV", "development") == "production" && getEnvBool("LOKI_ENABLED", true),
		LokiURL:                getEnv("LOKI_URL", "http://localhost:3100"),
	}

	var err error
	if cfg.AppPort, err = getEnvInt("APP_PORT", 8000); err != nil {
		return nil, fmt.Errorf("invalid APP_PORT: %w", err)
	}
	if cfg.PostgresPort, err = getEnvInt("POSTGRES_PORT", 5432); err != nil {
		return nil, fmt.Errorf("invalid POSTGRES_PORT: %w", err)
	}
	if cfg.RedisPort, err = getEnvInt("REDIS_PORT", 6379); err != nil {
		return nil, fmt.Errorf("invalid REDIS_PORT: %w", err)
	}
	if cfg.RedisDB, err = getEnvInt("REDIS_DB", 0); err != nil {
		return nil, fmt.Errorf("invalid REDIS_DB: %w", err)
	}
	if cfg.PostgresRetryAttempts, err = getEnvInt("POSTGRES_RETRY_ATTEMPTS", 5); err != nil {
		return nil, fmt.Errorf("invalid POSTGRES_RETRY_ATTEMPTS: %w", err)
	}
	if cfg.RedisRetryAttempts, err = getEnvInt("REDIS_RETRY_ATTEMPTS", 5); err != nil {
		return nil, fmt.Errorf("invalid REDIS_RETRY_ATTEMPTS: %w", err)
	}

	if cfg.PostgresPassword == "" {
		return nil, fmt.Errorf("POSTGRES_PASSWORD is required")
	}
	if cfg.PostgresRetryAttempts < 1 || cfg.RedisRetryAttempts < 1 {
		return nil, fmt.Errorf("retry attempts must be at least 1")
	}
	if cfg.PostgresInitialBackoff <= 0 || cfg.PostgresMaxBackoff <= 0 || cfg.RedisInitialBackoff <= 0 || cfg.RedisMaxBackoff <= 0 {
		return nil, fmt.Errorf("retry backoff durations must be positive")
	}

	return cfg, nil
}

func (c *Config) PostgresDSN() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		quoteDSN(c.PostgresHost), c.PostgresPort, quoteDSN(c.PostgresUser), quoteDSN(c.PostgresPassword), quoteDSN(c.PostgresDB), quoteDSN(c.PostgresSSLMode))
}

func (c *Config) RedisAddr() string {
	return fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort)
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func getEnvList(key string, fallback []string) []string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		return fallback
	}
	return result
}

func getEnvInt(key string, fallback int) (int, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("must be a non-negative integer")
	}
	return parsed, nil
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func quoteDSN(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "\\'") + "'"
}

func getEnvBool(key string, fallback bool) bool {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
