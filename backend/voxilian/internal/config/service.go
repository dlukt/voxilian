package config

import (
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
)

type OIDCConfig struct {
	Issuer   string `yaml:"issuer"`
	JWKSURL  string `yaml:"jwks_url"`
	Audience string `yaml:"audience"`
	ClientID string `yaml:"client_id"`
}

type ServiceConfig struct {
	Production bool `yaml:"production"`
	// Empty only for local deployments that share a single PG account.
	PGRuntimeRole          string     `yaml:"pg_runtime_role"`
	DeathCost              int        `yaml:"death_cost"`
	OIDC                   OIDCConfig `yaml:"oidc"`
	TrustedProxies         string     `yaml:"trusted_proxies"`
	WorkerID               int        `yaml:"worker_id"`
	Development            bool       `yaml:"development"`
	AllowGive              bool       `yaml:"allow_give"`
	StartupTimeoutSeconds  int        `yaml:"startup_timeout_seconds"`
	ShutdownTimeoutSeconds int        `yaml:"shutdown_timeout_seconds"`
}

func defaultService() ServiceConfig {
	return ServiceConfig{
		OIDC:     OIDCConfig{Audience: "voxilian-server", ClientID: "voxilian-game"},
		WorkerID: 1, DeathCost: 100, StartupTimeoutSeconds: 60, ShutdownTimeoutSeconds: 30,
	}
}

func (c *ServiceConfig) applyServiceEnv() error {
	for _, v := range []struct {
		name  string
		value *string
	}{
		{"VOX_OIDC_ISSUER", &c.OIDC.Issuer}, {"VOX_OIDC_JWKS_URL", &c.OIDC.JWKSURL},
		{"VOX_OIDC_AUDIENCE", &c.OIDC.Audience}, {"VOX_OIDC_CLIENT_ID", &c.OIDC.ClientID},
		{"VOX_TRUSTED_PROXIES", &c.TrustedProxies},
		{"VOX_PG_RUNTIME_ROLE", &c.PGRuntimeRole},
	} {
		if raw, ok := lookupEnv(v.name); ok {
			*v.value = raw
		}
	}
	for _, v := range []struct {
		name  string
		value *int
	}{
		{"VOX_WORKER_ID", &c.WorkerID},
		{"VOX_DEATH_COST", &c.DeathCost},
		{"VOX_STARTUP_TIMEOUT_SECONDS", &c.StartupTimeoutSeconds},
		{"VOX_SHUTDOWN_TIMEOUT_SECONDS", &c.ShutdownTimeoutSeconds},
	} {
		if raw, ok := lookupEnv(v.name); ok {
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil {
				return fmt.Errorf("config: %s requires an integer", v.name)
			}
			*v.value = n
		}
	}
	for _, v := range []struct {
		name  string
		value *bool
	}{
		{"VOX_PRODUCTION", &c.Production},
		{"VOX_DEVELOPMENT", &c.Development}, {"VOX_ALLOW_GIVE", &c.AllowGive},
	} {
		if raw, ok := lookupEnv(v.name); ok {
			b, err := strconv.ParseBool(strings.TrimSpace(raw))
			if err != nil {
				return fmt.Errorf("config: %s requires a boolean", v.name)
			}
			*v.value = b
		}
	}
	return nil
}

func (c ServiceConfig) AccessConfig() auth.AccessConfig {
	return auth.AccessConfig{
		ValidatorConfig: auth.ValidatorConfig{Issuer: c.OIDC.Issuer, JWKSURL: c.OIDC.JWKSURL, Audience: c.OIDC.Audience},
		ClientID:        c.OIDC.ClientID,
	}
}

// ProxyNetworks rejects host bits to avoid silently widening the
// operator's trust boundary. The gateway compares unmapped peers.
func (c ServiceConfig) ProxyNetworks() ([]netip.Prefix, error) {
	if c.TrustedProxies == "" {
		return nil, nil
	}
	var networks []netip.Prefix
	for raw := range strings.SplitSeq(c.TrustedProxies, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil || p.Bits() == 0 || p.Addr().Is4In6() || p != p.Masked() {
			return nil, fmt.Errorf("config: trusted_proxies requires explicit network prefixes")
		}
		networks = append(networks, p)
	}
	return networks, nil
}

// ValidateServe adds the world process requirements without making
// migrations or offline seed validation depend on a configured realm.
func (c Config) ValidateServe() error {
	if err := c.Validate(); err != nil {
		return err
	}
	switch {
	case c.Production && (c.Development || c.AllowGive):
		return fmt.Errorf("config: production forbids development and item grants")
	case c.Production && strings.TrimSpace(c.PGRuntimeRole) == "":
		return fmt.Errorf("config: production requires pg_runtime_role")
	case c.Production && (!strings.HasPrefix(c.OIDC.Issuer, "https://") || !strings.HasPrefix(c.OIDC.JWKSURL, "https://")):
		return fmt.Errorf("config: production requires HTTPS identity endpoints")
	case c.DeathCost < 1 || c.DeathCost > 100:
		return fmt.Errorf("config: death_cost out of range 1..100")
	case c.WorkerID < 1 || c.WorkerID > 1023:
		return fmt.Errorf("config: worker_id out of range 1..1023")
	case c.StartupTimeoutSeconds < 1 || c.StartupTimeoutSeconds > 300:
		return fmt.Errorf("config: startup_timeout_seconds out of range 1..300")
	case c.ShutdownTimeoutSeconds < 1 || c.ShutdownTimeoutSeconds > 300:
		return fmt.Errorf("config: shutdown_timeout_seconds out of range 1..300")
	case c.AllowGive && !c.Development:
		return fmt.Errorf("config: allow_give requires development mode")
	case c.RateLimits.MovePerSec > 10:
		return fmt.Errorf("config: move_per_sec exceeds 10")
	case int64(c.SnapshotIntervalSeconds) > math.MaxInt64/int64(time.Second):
		return fmt.Errorf("config: snapshot_interval_seconds exceeds timer range")
	}
	trusted, err := c.ProxyNetworks()
	if err != nil {
		return err
	}
	if c.Production {
		bind, err := netip.ParseAddrPort(c.WSBind)
		if err != nil || !bind.Addr().IsLoopback() || len(trusted) != 1 || trusted[0] != netip.PrefixFrom(bind.Addr(), bind.Addr().BitLen()) {
			return fmt.Errorf("config: production requires a loopback listener and its single trusted proxy address")
		}
	}
	return c.AccessConfig().Validate()
}
