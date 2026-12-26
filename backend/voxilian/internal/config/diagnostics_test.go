package config

import (
	"strings"
	"testing"
)

func TestDiagnosticsOmitValues(t *testing.T) {
	clearEnv(t)
	const secret = "MARKER"
	for _, s := range []string{"pg_dsn: postgres://user:MARKER@host/db\ntick_hz: MARKER\n", "MARKER: true\n", "log_level: MARKER\n"} {
		_, err := Load(writeFile(t, s))
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Error("configuration value exposed")
		}
	}
	for _, k := range []string{"VOX_TICK_HZ", "VOX_RATE_MOVE_PER_SEC", "VOX_OUTBOUND_MAX_BYTES", "VOX_SNAPSHOT_INTERVAL_SECONDS", "VOX_LOG_LEVEL"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, secret)
			if _, err := Load(writeFile(t, "{}")); err == nil || strings.Contains(err.Error(), secret) {
				t.Fatal("environment value exposed")
			}
		})
	}
}
