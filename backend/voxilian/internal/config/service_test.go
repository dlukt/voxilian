package config

import (
	"math"
	"net/netip"
	"strings"
	"testing"
)

func TestServeSettings(t *testing.T) {
	clearEnv(t)
	file := writeFile(t, `oidc:
  issuer: https://accounts.example/realms/voxilian
  jwks_url: https://keys.example/voxilian
  client_id: client
pg_runtime_role: game_from_file
trusted_proxies: '10.0.0.0/8, 2001:db8::/32'
worker_id: 3
death_cost: 75
startup_timeout_seconds: 45
shutdown_timeout_seconds: 15
development: true
allow_give: true
`)
	c, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateServe(); err != nil {
		t.Fatal(err)
	}
	a := c.AccessConfig()
	if c.PGRuntimeRole != "game_from_file" || a.ClientID != "client" || a.Audience != "voxilian-server" || a.JWKSURL != "https://keys.example/voxilian" || a.Issuer != "https://accounts.example/realms/voxilian" || c.WorkerID != 3 || c.DeathCost != 75 || !c.Development || !c.AllowGive || c.StartupTimeoutSeconds != 45 || c.ShutdownTimeoutSeconds != 15 {
		t.Fatal("file values")
	}
	p, err := c.ProxyNetworks()
	if err != nil || len(p) != 2 || p[0] != netip.MustParsePrefix("10.0.0.0/8") || p[1] != netip.MustParsePrefix("2001:db8::/32") {
		t.Fatal(p, err)
	}
	for k, v := range map[string]string{
		"PG_RUNTIME_ROLE": "MixedCaseGame", "OIDC_ISSUER": "http://127.0.0.1:8089/realms/v", "OIDC_JWKS_URL": "http://[::1]:8089/keys", "OIDC_CLIENT_ID": "other", "OIDC_AUDIENCE": "api",
		"WORKER_ID": "1023", "DEATH_COST": "1", "STARTUP_TIMEOUT_SECONDS": "300", "SHUTDOWN_TIMEOUT_SECONDS": "1", "TRUSTED_PROXIES": "", "DEVELOPMENT": "false", "ALLOW_GIVE": "false",
	} {
		t.Setenv("VOX_"+k, v)
	}
	c, err = Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateServe(); err != nil {
		t.Fatal(err)
	}
	a = c.AccessConfig()
	if c.PGRuntimeRole != "MixedCaseGame" || a.ClientID != "other" || a.Audience != "api" || a.JWKSURL != "http://[::1]:8089/keys" || a.Issuer != "http://127.0.0.1:8089/realms/v" || c.WorkerID != 1023 || c.DeathCost != 1 || c.Development || c.AllowGive || c.StartupTimeoutSeconds != 300 || c.ShutdownTimeoutSeconds != 1 {
		t.Fatal("overrides")
	}
	if p, err = c.ProxyNetworks(); err != nil || len(p) != 0 {
		t.Fatal(p, err)
	}
}

func TestServeFailsClosed(t *testing.T) {
	clearEnv(t)
	c, err := Load(writeFile(t, "log_level: warn\n"))
	if err != nil || c.PGRuntimeRole != "" || c.WorkerID != 1 || c.DeathCost != 100 || c.OIDC.ClientID != "voxilian-game" || c.Development || c.AllowGive || c.StartupTimeoutSeconds != 60 || c.ShutdownTimeoutSeconds != 30 || c.ValidateServe() == nil {
		t.Fatal("offline defaults", err)
	}
	c.OIDC.Issuer = "https://accounts.example/realm"
	c.OIDC.JWKSURL = "https://accounts.example/keys"
	c.PGDSN = "postgres://user:DO-NOT-PRINT@host/db"
	if err = c.ValidateServe(); err != nil {
		t.Fatal(err)
	}
	for i, invalid := range []func(*Config){
		func(c *Config) { c.OIDC.Issuer = "http://accounts.example" },
		func(c *Config) { c.OIDC.JWKSURL = "https://DO-NOT-PRINT@example/keys" },
		func(c *Config) { c.OIDC.Audience = c.OIDC.ClientID },
		func(c *Config) { c.OIDC.ClientID = " " },
		func(c *Config) { c.AllowGive = true },
		func(c *Config) { c.StartupTimeoutSeconds = 0 },
		func(c *Config) { c.ShutdownTimeoutSeconds = 301 },
		func(c *Config) { c.DeathCost = 0 },
		func(c *Config) { c.DeathCost = 101 },
		func(c *Config) { c.WorkerID = 0 },
		func(c *Config) { c.WorkerID = 1024 },
		func(c *Config) { c.RateLimits.MovePerSec = 11 },
		func(c *Config) { c.SnapshotIntervalSeconds = math.MaxInt },
	} {
		x := c
		invalid(&x)
		if err = x.ValidateServe(); err == nil || strings.Contains(err.Error(), "DO-NOT-PRINT") {
			t.Errorf("variant %d accepted or leaked settings", i)
		}
	}
	for _, raw := range []string{"1.2.3.4", "0.0.0.0/0", "::/0", "192.0.2.1/24", "::ffff:192.0.2.1/128", "192.0.2.0/24,", " ", "abc", "10.0.0.0/8,,::1/128"} {
		c.TrustedProxies = raw
		if c.ValidateServe() == nil {
			t.Error(raw)
		}
	}
}

func TestMalformedServiceFileAndOverrides(t *testing.T) {
	clearEnv(t)
	for _, file := range []string{"oidc: {wat: false}", "log_level: warn\n---\nallow_give: true", "development: invalid", "oidc: [client]", "worker_id: too-many"} {
		if _, err := Load(writeFile(t, file)); err == nil {
			t.Error(file)
		}
	}
	for _, name := range []string{"WORKER_ID", "STARTUP_TIMEOUT_SECONDS", "SHUTDOWN_TIMEOUT_SECONDS", "DEVELOPMENT", "ALLOW_GIVE"} {
		clearEnv(t)
		t.Setenv("VOX_"+name, "not-a-setting")
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), name) {
			t.Error(name, err)
		}
	}
}

func TestProductionSettings(t *testing.T) {
	clearEnv(t)
	path := writeFile(t, `production: true
pg_runtime_role: game
ws_bind: '127.0.0.1:8080'
trusted_proxies: 127.0.0.1/32
oidc:
  issuer: https://login.example/realm
  jwks_url: https://login.example/keys
`)
	c, err := Load(path)
	if err != nil || !c.Production || c.ValidateServe() != nil {
		t.Fatal("valid production config", err)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Development = true },
		func(c *Config) { c.AllowGive = true },
		func(c *Config) { c.PGRuntimeRole = "" },
		func(c *Config) { c.PGRuntimeRole = "   " },
		func(c *Config) { c.WSBind = ":8080" },
		func(c *Config) { c.WSBind = "0.0.0.0:8080" },
		func(c *Config) { c.TrustedProxies = "" },
		func(c *Config) { c.TrustedProxies = "127.0.0.0/8" },
		func(c *Config) { c.TrustedProxies = "192.0.2.1/32" },
		func(c *Config) { c.TrustedProxies = "127.0.0.1/32,192.0.2.1/32" },
		func(c *Config) { c.OIDC.Issuer = "http://127.0.0.1/realm" },
		func(c *Config) { c.OIDC.JWKSURL = "http://127.0.0.1/keys" },
	} {
		b := c
		change(&b)
		if b.ValidateServe() == nil {
			t.Fatal("accepted unsafe production config")
		}
	}
	t.Setenv("VOX_PRODUCTION", "false")
	if c, err = Load(path); err != nil || c.Production {
		t.Fatal("environment override", err)
	}
	t.Setenv("VOX_PRODUCTION", "invalid-secret")
	if _, err = Load(path); err == nil || strings.Contains(err.Error(), "invalid-secret") {
		t.Fatal("invalid mode accepted or leaked")
	}
}
