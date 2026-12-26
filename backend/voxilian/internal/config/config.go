// Package config loads the Voxilian server configuration (spec §10).
//
// Precedence is strict and total:
//
//	defaults < config.yaml file < VOX_* environment variables
//
// A missing config.yaml at the default path is acceptable; an explicitly
// requested path that does not exist is an error. Every parse/validation
// failure returns a descriptive error and never silently falls back.
package config

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// RateLimitConfig carries per-character inbound caps (spec §7).
type RateLimitConfig struct {
	// MovePerSec caps 102 move intents per second.
	MovePerSec int `yaml:"move_per_sec"`
	// IntentPerSec caps all other gameplay intents per second.
	IntentPerSec int `yaml:"intent_per_sec"`
}

// OutboundConfig carries the frozen per-session outbound queue budgets
// (spec §7.1.1, v0.3.12). Durations are integral milliseconds; no
// floating point. MaxUnackedMessages is frozen now and implemented by
// M3-T5b only.
type OutboundConfig struct {
	// MaxMessages is the total resident outbound messages per session.
	MaxMessages int `yaml:"max_messages"`
	// MaxBytes is the total resident complete-frame bytes per session.
	MaxBytes int `yaml:"max_bytes"`
	// ReliableEnqueueTimeoutMS bounds a synchronous reliable producer's
	// wait for queue capacity before the session fails closed as slow.
	ReliableEnqueueTimeoutMS int `yaml:"reliable_enqueue_timeout_ms"`
	// WriteTimeoutMS bounds one normal queued physical WebSocket write.
	WriteTimeoutMS int `yaml:"write_timeout_ms"`
	// MaxUnackedMessages is the T5b application-level ACK lag window.
	MaxUnackedMessages int `yaml:"max_unacked_messages"`
}

// WorldConfig selects the authored map or a reproducible generator.
type WorldConfig struct {
	Mode string `yaml:"mode"`
	Seed uint64 `yaml:"seed"`
}

// Config is the typed server configuration model (spec §10).
type Config struct {
	ServiceConfig `yaml:",inline"`
	World         WorldConfig `yaml:"world"`
	Atrophy       bool        `yaml:"atrophy"`
	// PGDSN is the PostgreSQL connection string (VOX_PG_DSN).
	PGDSN string `yaml:"pg_dsn"`
	// WSBind is the WebSocket listen address, e.g. ":8080" (VOX_WS_BIND).
	WSBind string `yaml:"ws_bind"`
	// WorldConstantsPath locates world.toml / generated constants (VOX_WORLD_CONSTANTS_PATH).
	WorldConstantsPath string `yaml:"world_constants_path"`
	// TickHz is the simulation tick rate (VOX_TICK_HZ).
	TickHz int `yaml:"tick_hz"`
	// SnapshotIntervalSeconds is the dirty-entity saver period (VOX_SNAPSHOT_INTERVAL_SECONDS).
	SnapshotIntervalSeconds int `yaml:"snapshot_interval_seconds"`
	// RateLimits caps inbound client traffic (VOX_RATE_*).
	RateLimits RateLimitConfig `yaml:"rate_limits"`
	// Outbound bounds each session's outbound queue (VOX_OUTBOUND_*).
	Outbound OutboundConfig `yaml:"outbound"`
	// SeedDataDir locates versioned seed files for `voxilian seed` (VOX_SEED_DATA_DIR).
	SeedDataDir string `yaml:"seed_data_dir"`
	// LogLevel is one of debug|info|warn|error (VOX_LOG_LEVEL).
	LogLevel string `yaml:"log_level"`
}

// DefaultPath is probed when the caller passes an empty path.
const DefaultPath = "config.yaml"

// Defaults returns the base configuration. Every field is usable as-is.
func Defaults() Config {
	return Config{
		ServiceConfig:           defaultService(),
		PGDSN:                   "postgres://vox:voxdev@localhost:5432/voxilian?sslmode=disable",
		WSBind:                  ":8080",
		WorldConstantsPath:      "world.toml",
		World:                   WorldConfig{Mode: "classic"},
		TickHz:                  20,
		SnapshotIntervalSeconds: 60,
		RateLimits:              RateLimitConfig{MovePerSec: 10, IntentPerSec: 10},
		Outbound: OutboundConfig{
			MaxMessages:              1024,
			MaxBytes:                 262144,
			ReliableEnqueueTimeoutMS: 1000,
			WriteTimeoutMS:           5000,
			MaxUnackedMessages:       1024,
		},
		SeedDataDir: "seed",
		LogLevel:    "info",
	}
}

// fileRateLimitConfig mirrors RateLimitConfig field-wise so omitted
// nested keys retain defaults instead of zeroing the whole struct.
type fileRateLimitConfig struct {
	MovePerSec   *int `yaml:"move_per_sec"`
	IntentPerSec *int `yaml:"intent_per_sec"`
}

// fileOutboundConfig mirrors OutboundConfig field-wise so omitted
// nested keys retain defaults instead of zeroing the whole struct.
type fileOutboundConfig struct {
	MaxMessages              *int `yaml:"max_messages"`
	MaxBytes                 *int `yaml:"max_bytes"`
	ReliableEnqueueTimeoutMS *int `yaml:"reliable_enqueue_timeout_ms"`
	WriteTimeoutMS           *int `yaml:"write_timeout_ms"`
	MaxUnackedMessages       *int `yaml:"max_unacked_messages"`
}

// fileConfig mirrors Config with pointer fields so YAML overlay can
// distinguish "absent" from "explicit zero".
type fileConfig struct {
	ServiceConfig `yaml:",inline"`
	World         struct {
		Mode yaml.Node `yaml:"mode"`
		Seed yaml.Node `yaml:"seed"`
	} `yaml:"world"`
	Atrophy                 *bool                `yaml:"atrophy"`
	PGDSN                   *string              `yaml:"pg_dsn"`
	WSBind                  *string              `yaml:"ws_bind"`
	WorldConstantsPath      *string              `yaml:"world_constants_path"`
	TickHz                  *int                 `yaml:"tick_hz"`
	SnapshotIntervalSeconds *int                 `yaml:"snapshot_interval_seconds"`
	RateLimits              *fileRateLimitConfig `yaml:"rate_limits"`
	Outbound                *fileOutboundConfig  `yaml:"outbound"`
	SeedDataDir             *string              `yaml:"seed_data_dir"`
	LogLevel                *string              `yaml:"log_level"`
}

// Load builds the effective configuration: defaults, then the YAML file
// at path (or DefaultPath when path is ""), then VOX_* environment.
// An explicit path that does not exist is an error; a missing default
// path is not.
func Load(path string) (Config, error) {
	cfg := Defaults()

	explicit := path != ""
	if path == "" {
		path = DefaultPath
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !explicit && os.IsNotExist(err) {
			raw = nil // no file: defaults + environment only
		} else {
			return Config{}, fmt.Errorf("config: read %s: %w", path, err)
		}
	}
	if raw != nil {
		fc := fileConfig{ServiceConfig: cfg.ServiceConfig}
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&fc); err != nil {
			// A YAML type error may include a value or a secret-looking key.
			// Keep the numeric location when available.
			if _, part, ok := strings.Cut(err.Error(), "line "); ok {
				line, _, _ := strings.Cut(part, ":")
				if n, e := strconv.ParseUint(strings.TrimSpace(line), 10, 32); e == nil {
					return Config{}, fmt.Errorf("config: invalid YAML field or value at line %d of %s", n, path)
				}
			}
			return Config{}, fmt.Errorf("config: invalid YAML or unknown setting in %s", path)
		}
		if err := dec.Decode(&yaml.Node{}); err != io.EOF {
			return Config{}, fmt.Errorf("config: expected one YAML document in %s", path)
		}
		cfg.ServiceConfig = fc.ServiceConfig
		if fc.PGDSN != nil {
			cfg.PGDSN = *fc.PGDSN
		}
		if fc.WSBind != nil {
			cfg.WSBind = *fc.WSBind
		}
		if n := fc.World.Mode; n.Kind != 0 {
			if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
				return Config{}, fmt.Errorf("config: world.mode must be a string")
			}
			cfg.World.Mode = n.Value
		}
		if n := fc.World.Seed; n.Kind != 0 {
			// Parse the original decimal digits, including leading zeroes.
			// YAML's automatic integer decoder also accepts hex and octal.
			if n.Kind != yaml.ScalarNode {
				return Config{}, fmt.Errorf("config: world.seed must be an unsigned integer")
			}
			cfg.World.Seed, err = strconv.ParseUint(n.Value, 10, 64)
			if err != nil {
				return Config{}, fmt.Errorf("config: invalid world.seed, expected unsigned decimal")
			}
		}
		if fc.WorldConstantsPath != nil {
			cfg.WorldConstantsPath = *fc.WorldConstantsPath
		}
		if fc.Atrophy != nil {
			cfg.Atrophy = *fc.Atrophy
		}
		if fc.TickHz != nil {
			cfg.TickHz = *fc.TickHz
		}
		if fc.SnapshotIntervalSeconds != nil {
			cfg.SnapshotIntervalSeconds = *fc.SnapshotIntervalSeconds
		}
		if fc.RateLimits != nil {
			if fc.RateLimits.MovePerSec != nil {
				cfg.RateLimits.MovePerSec = *fc.RateLimits.MovePerSec
			}
			if fc.RateLimits.IntentPerSec != nil {
				cfg.RateLimits.IntentPerSec = *fc.RateLimits.IntentPerSec
			}
		}
		if fc.Outbound != nil {
			if fc.Outbound.MaxMessages != nil {
				cfg.Outbound.MaxMessages = *fc.Outbound.MaxMessages
			}
			if fc.Outbound.MaxBytes != nil {
				cfg.Outbound.MaxBytes = *fc.Outbound.MaxBytes
			}
			if fc.Outbound.ReliableEnqueueTimeoutMS != nil {
				cfg.Outbound.ReliableEnqueueTimeoutMS = *fc.Outbound.ReliableEnqueueTimeoutMS
			}
			if fc.Outbound.WriteTimeoutMS != nil {
				cfg.Outbound.WriteTimeoutMS = *fc.Outbound.WriteTimeoutMS
			}
			if fc.Outbound.MaxUnackedMessages != nil {
				cfg.Outbound.MaxUnackedMessages = *fc.Outbound.MaxUnackedMessages
			}
		}
		if fc.SeedDataDir != nil {
			cfg.SeedDataDir = *fc.SeedDataDir
		}
		if fc.LogLevel != nil {
			cfg.LogLevel = *fc.LogLevel
		}
	}

	cfg, err = applyEnv(cfg)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// lookupEnv reports whether name is set (even to empty).
func lookupEnv(name string) (string, bool) {
	return os.LookupEnv(name)
}

func applyEnv(cfg Config) (Config, error) {
	if err := cfg.applyServiceEnv(); err != nil {
		return Config{}, err
	}
	if v, ok := lookupEnv("VOX_PG_DSN"); ok {
		cfg.PGDSN = v
	}
	if v, ok := lookupEnv("VOX_WS_BIND"); ok {
		cfg.WSBind = v
	}
	if v, ok := lookupEnv("VOX_WORLD_MODE"); ok {
		cfg.World.Mode = v
	}
	if v, ok := lookupEnv("VOX_WORLD_SEED"); ok {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_WORLD_SEED, expected unsigned decimal")
		}
		cfg.World.Seed = n
	}
	if v, ok := lookupEnv("VOX_WORLD_CONSTANTS_PATH"); ok {
		cfg.WorldConstantsPath = v
	}
	if v, ok := lookupEnv("VOX_ATROPHY"); ok {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_ATROPHY, expected boolean")
		}
		cfg.Atrophy = b
	}
	if v, ok := lookupEnv("VOX_TICK_HZ"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_TICK_HZ: must be an integer")
		}
		cfg.TickHz = n
	}
	if v, ok := lookupEnv("VOX_SNAPSHOT_INTERVAL_SECONDS"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_SNAPSHOT_INTERVAL_SECONDS: must be an integer")
		}
		cfg.SnapshotIntervalSeconds = n
	}
	if v, ok := lookupEnv("VOX_RATE_MOVE_PER_SEC"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_RATE_MOVE_PER_SEC: must be an integer")
		}
		cfg.RateLimits.MovePerSec = n
	}
	if v, ok := lookupEnv("VOX_RATE_INTENT_PER_SEC"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_RATE_INTENT_PER_SEC: must be an integer")
		}
		cfg.RateLimits.IntentPerSec = n
	}
	if v, ok := lookupEnv("VOX_OUTBOUND_MAX_MESSAGES"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_OUTBOUND_MAX_MESSAGES: must be an integer")
		}
		cfg.Outbound.MaxMessages = n
	}
	if v, ok := lookupEnv("VOX_OUTBOUND_MAX_BYTES"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_OUTBOUND_MAX_BYTES: must be an integer")
		}
		cfg.Outbound.MaxBytes = n
	}
	if v, ok := lookupEnv("VOX_OUTBOUND_RELIABLE_ENQUEUE_TIMEOUT_MS"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_OUTBOUND_RELIABLE_ENQUEUE_TIMEOUT_MS: must be an integer")
		}
		cfg.Outbound.ReliableEnqueueTimeoutMS = n
	}
	if v, ok := lookupEnv("VOX_OUTBOUND_WRITE_TIMEOUT_MS"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_OUTBOUND_WRITE_TIMEOUT_MS: must be an integer")
		}
		cfg.Outbound.WriteTimeoutMS = n
	}
	if v, ok := lookupEnv("VOX_OUTBOUND_MAX_UNACKED_MESSAGES"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid VOX_OUTBOUND_MAX_UNACKED_MESSAGES: must be an integer")
		}
		cfg.Outbound.MaxUnackedMessages = n
	}
	if v, ok := lookupEnv("VOX_SEED_DATA_DIR"); ok {
		cfg.SeedDataDir = v
	}
	if v, ok := lookupEnv("VOX_LOG_LEVEL"); ok {
		cfg.LogLevel = strings.ToLower(strings.TrimSpace(v))
	}
	return cfg, nil
}

// Validate performs structural checks only. Gameplay-semantic validation
// belongs to later milestones that own those domains.
func (c Config) Validate() error {
	if strings.TrimSpace(c.PGDSN) == "" {
		return fmt.Errorf("config: pg_dsn must not be empty")
	}
	if strings.TrimSpace(c.WSBind) == "" {
		return fmt.Errorf("config: ws_bind must not be empty")
	}
	if c.World.Mode != "classic" && c.World.Mode != "procedural" {
		return fmt.Errorf("config: world.mode must be classic or procedural")
	}
	if c.World.Mode == "classic" && c.World.Seed != 0 {
		return fmt.Errorf("config: world.seed must be zero in classic mode")
	}
	if strings.TrimSpace(c.WorldConstantsPath) == "" {
		return fmt.Errorf("config: world_constants_path must not be empty")
	}
	if c.TickHz < 1 || c.TickHz > 120 {
		return fmt.Errorf("config: tick_hz %d out of range 1..120", c.TickHz)
	}
	if c.SnapshotIntervalSeconds < 1 {
		return fmt.Errorf("config: snapshot_interval_seconds %d must be >= 1", c.SnapshotIntervalSeconds)
	}
	if c.RateLimits.MovePerSec < 1 {
		return fmt.Errorf("config: rate_limits.move_per_sec %d must be >= 1", c.RateLimits.MovePerSec)
	}
	if c.RateLimits.IntentPerSec < 1 {
		return fmt.Errorf("config: rate_limits.intent_per_sec %d must be >= 1", c.RateLimits.IntentPerSec)
	}
	if err := c.Outbound.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.SeedDataDir) == "" {
		return fmt.Errorf("config: seed_data_dir must not be empty")
	}
	switch strings.ToLower(strings.TrimSpace(c.LogLevel)) {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("config: log_level must be one of debug|info|warn|error")
	}
	return nil
}

// validate enforces the frozen outbound ranges (spec §7.1.1): the byte
// floor guarantees any one valid ≤64 KiB frame fits the queue budget,
// and the ceilings bound per-session memory. max_unacked stays far
// below the 2^31 serial-ambiguity boundary.
func (o OutboundConfig) validate() error {
	if o.MaxMessages < 1 || o.MaxMessages > 65535 {
		return fmt.Errorf("config: outbound.max_messages %d out of range 1..65535", o.MaxMessages)
	}
	if o.MaxBytes < 65536 {
		return fmt.Errorf("config: outbound.max_bytes %d must be >= 65536", o.MaxBytes)
	}
	if o.MaxBytes > 67108864 {
		return fmt.Errorf("config: outbound.max_bytes %d must be <= 67108864 (64 MiB)", o.MaxBytes)
	}
	if o.ReliableEnqueueTimeoutMS < 1 || o.ReliableEnqueueTimeoutMS > 60000 {
		return fmt.Errorf("config: outbound.reliable_enqueue_timeout_ms %d out of range 1..60000", o.ReliableEnqueueTimeoutMS)
	}
	if o.WriteTimeoutMS < 1 || o.WriteTimeoutMS > 60000 {
		return fmt.Errorf("config: outbound.write_timeout_ms %d out of range 1..60000", o.WriteTimeoutMS)
	}
	if o.MaxUnackedMessages < 1 || o.MaxUnackedMessages > 1000000 {
		return fmt.Errorf("config: outbound.max_unacked_messages %d out of range 1..1000000", o.MaxUnackedMessages)
	}
	return nil
}
