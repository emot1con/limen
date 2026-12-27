package config

import "testing"

func TestAttendanceFromScanDefaultsOffAndReadsEnv(t *testing.T) {
	t.Setenv("POSTGRES_PASSWORD", "x")
	t.Setenv("ATTENDANCE_FROM_SCAN", "")
	cfg, err := LoadConfig()
	if err != nil || cfg.AttendanceFromScan || cfg.AttendanceStartDate != "" {
		t.Fatalf("must default to off: %v %+v", err, cfg)
	}
	t.Setenv("ATTENDANCE_FROM_SCAN", "true")
	t.Setenv("ATTENDANCE_START_DATE", "2026-12-28")
	cfg, err = LoadConfig()
	if err != nil || !cfg.AttendanceFromScan || cfg.AttendanceStartDate != "2026-12-28" {
		t.Fatalf("%v %+v", err, cfg)
	}
}

func TestLoadConfigRejectsInvalidValues(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"bad port":          {"APP_PORT": "abc"},
		"bad postgres port": {"POSTGRES_PORT": "-1"},
		"bad redis port":    {"REDIS_PORT": "x"},
		"bad redis db":      {"REDIS_DB": "x"},
		"bad pg retries":    {"POSTGRES_RETRY_ATTEMPTS": "x"},
		"bad redis retries": {"REDIS_RETRY_ATTEMPTS": "x"},
		"zero pg retries":   {"POSTGRES_RETRY_ATTEMPTS": "0"},
		"no password":       {"POSTGRES_PASSWORD": ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("POSTGRES_PASSWORD", "x")
			for k, v := range env {
				t.Setenv(k, v)
			}
			if _, err := LoadConfig(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestEnvHelpers(t *testing.T) {
	t.Setenv("X_BOOL", "maybe")
	if !getEnvBool("X_BOOL", true) || getEnvBool("X_MISSING", false) {
		t.Fatal("unparsable or missing bool must use the fallback")
	}
	t.Setenv("X_LIST", " a, ,b ")
	if got := getEnvList("X_LIST", nil); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("%v", got)
	}
	t.Setenv("X_EMPTY_LIST", " , ")
	if got := getEnvList("X_EMPTY_LIST", []string{"d"}); len(got) != 1 || got[0] != "d" {
		t.Fatalf("%v", got)
	}
	t.Setenv("X_DUR", "bad")
	if getEnvDuration("X_DUR", 5) != 5 {
		t.Fatal("bad duration must fall back")
	}
}
