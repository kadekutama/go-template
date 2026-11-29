// Package config owns the single validated Config struct and its layered
// loader (E01-T03). Load priority: base YAML → overlay YAMLs → APP_ env vars
// → secrets (E09-T05; secret references fail closed here).
//
// Environment overrides use the APP_ prefix with __ nesting, lowercased, e.g.
// APP_DATABASE__HOST=pg.internal sets database.host. Dots in key names are
// produced by splitting on __; a single _ stays literal.
package config

import (
	"maps"
	"time"

	"github.com/kadekutama/go-template/internal/infrastructure/profiling"
)

// Config is the single validated configuration contract for every binary.
// Sections marked `validate:"required"` must be present; scalar fields carry
// their own rules so a bad file fails with every violation listed at once.
type Config struct {
	App           AppConfig           `koanf:"app"           validate:"required"`
	Server        ServerConfig        `koanf:"server"        validate:"required"`
	Database      DatabaseConfig      `koanf:"database"      validate:"required"`
	Cache         CacheConfig         `koanf:"cache"         validate:"required"`
	Auth          AuthConfig          `koanf:"auth"          validate:"required"`
	HTTPClient    HTTPClientConfig    `koanf:"http_client"   validate:"required"`
	NATS          NATSConfig          `koanf:"nats"          validate:"required"`
	Redpanda      RedpandaConfig      `koanf:"redpanda"      validate:"required"`
	Webhook       WebhookConfig       `koanf:"webhook"       validate:"required"`
	Observability ObservabilityConfig `koanf:"observability"`
	FeatureFlags  FeatureFlagConfig   `koanf:"feature_flags"`
	Secrets       SecretsConfig       `koanf:"secrets"`
	Coordination  CoordinationConfig  `koanf:"coordination"  validate:"required"`
	Tenancy       TenancyConfig       `koanf:"tenancy"       validate:"required"`
	FX            FXConfig            `koanf:"fx"            validate:"required"`
	Payments      PaymentsConfig      `koanf:"payments"      validate:"required"`
}

// AppConfig identifies the deployment.
type AppConfig struct {
	Name string `koanf:"name" validate:"required"`
	Env  string `koanf:"env"  validate:"required,oneof=local staging production"`
}

// ServerConfig tunes the API servers.
type ServerConfig struct {
	Host string `koanf:"host" validate:"required,hostname|ip"`
	Port int    `koanf:"port" validate:"required,min=1,max=65535"`
}

// DatabaseConfig points at PostgreSQL (E07 owns pooling/migration behavior).
type DatabaseConfig struct {
	Host               string `koanf:"host"                  validate:"required"`
	Port               int    `koanf:"port"                  validate:"required,min=1,max=65535"`
	User               string `koanf:"user"                  validate:"required"`
	Password           string `koanf:"password"              validate:"required"`
	Name               string `koanf:"name"                  validate:"required"`
	SSLMode            string `koanf:"sslmode"               validate:"required,oneof=disable require verify-full"`
	MaxOpenConns       int    `koanf:"max_open_conns"        validate:"required,min=1"`
	MaxIdleConns       int    `koanf:"max_idle_conns"        validate:"required,min=1"`
	ConnMaxLifetimeSec int    `koanf:"conn_max_lifetime_sec" validate:"required,min=1"`
}

// PoolSettings returns effective pool sizing for database/sql.
func (c DatabaseConfig) PoolSettings() (int, int, time.Duration) {
	return c.MaxOpenConns, c.MaxIdleConns, time.Duration(c.ConnMaxLifetimeSec) * time.Second
}

// CacheConfig points at the Valkey L2 and the hybrid-cache knobs (E08 owns
// L1/L2 behavior).
type CacheConfig struct {
	Host string `koanf:"host" validate:"required"`
	Port int    `koanf:"port" validate:"required,min=1,max=65535"`

	// L1 sizing must be explicitly configured.
	L1MaximumSize int `koanf:"l1_maximum_size" validate:"required,min=1"`

	// Per-data-class staleness bounds in seconds; all required.
	TTLs CacheTTLsConfig `koanf:"ttls" validate:"required"`
}

// CacheTTLsConfig defines per-data-class cache TTLs in seconds.
type CacheTTLsConfig struct {
	BalanceSec         int `koanf:"balance_sec"          validate:"required,min=1"`
	BalanceCursorSec   int `koanf:"balance_cursor_sec"   validate:"required,min=1"`
	ConfigSec          int `koanf:"config_sec"           validate:"required,min=1"`
	ConfigLongSec      int `koanf:"config_long_sec"      validate:"required,min=1"`
	FXSec              int `koanf:"fx_sec"               validate:"required,min=1"`
	IdempotencyHintSec int `koanf:"idempotency_hint_sec" validate:"required,min=1"`
	RateLimitSec       int `koanf:"rate_limit_sec"       validate:"required,min=1"`
	L1PopulateSec      int `koanf:"l1_populate_sec"      validate:"required,min=1"`
}

// RedpandaConfig points at the Redpanda event backbone (ADR-014).
type RedpandaConfig struct {
	Brokers       []string `koanf:"brokers"             validate:"required,min=1,dive,hostname_port"`
	LedgerEvents  string   `koanf:"topic_ledger_events" validate:"required"`
	OutboxFacts   string   `koanf:"topic_outbox_facts"  validate:"required"`
	WebhookJobs   string   `koanf:"topic_webhook_jobs"  validate:"required"`
	AuditStreams  string   `koanf:"topic_audit_streams" validate:"required"`
	Partitions    int      `koanf:"partitions"          validate:"required,min=1"`
	RetentionHrs  int      `koanf:"retention_hours"     validate:"required,min=1"`
	PartitionKeys string   `koanf:"partition_keys"      validate:"required"`
	DLQSuffix     string   `koanf:"dlq_suffix"          validate:"required"`
}

// WebhookConfig carries the configurable retry backoff (seconds per step) and signature tolerance.
type WebhookConfig struct {
	RetryStepsSec []int `koanf:"retry_steps_sec" validate:"required,min=1,dive,min=1"`
	ToleranceSec  int   `koanf:"tolerance_sec"   validate:"required,min=1"`
}

// AuthConfig carries JWT issuer parameters and API key cost settings.
type AuthConfig struct {
	Issuer         string       `koanf:"issuer"           validate:"required,url"`
	AccessTTLMin   int          `koanf:"access_ttl_min"   validate:"required,min=1"`
	RefreshTTLDays int          `koanf:"refresh_ttl_days" validate:"required,min=1"`
	APIKey         APIKeyConfig `koanf:"api_key"          validate:"required"`
}

// APIKeyConfig tunes the Argon2id cost parameters for API keys.
type APIKeyConfig struct {
	Time      int `koanf:"time"       validate:"required,min=1,max=16"`
	MemoryKiB int `koanf:"memory_kib" validate:"required,min=8192"`
	Threads   int `koanf:"threads"    validate:"required,min=1,max=16"`
	KeyLen    int `koanf:"key_len"    validate:"required,min=16,max=64"`
	SaltLen   int `koanf:"salt_len"   validate:"required,min=8,max=64"`
}

// HTTPClientConfig tunes the shared outbound HTTP transport.
type HTTPClientConfig struct {
	TimeoutSec          int `koanf:"timeout_sec"             validate:"required,min=1"`
	MaxIdleConns        int `koanf:"max_idle_conns"          validate:"required,min=1"`
	MaxIdleConnsPerHost int `koanf:"max_idle_conns_per_host" validate:"required,min=1"`
	IdleConnTimeoutSec  int `koanf:"idle_conn_timeout_sec"   validate:"required,min=1"`
}

// NATSConfig points at NATS Core (E08/E14 own edge fanout/consumers; ADR-014).
type NATSConfig struct {
	URL string `koanf:"url" validate:"required,url"`
}

// ObservabilityConfig tunes tracing/metrics endpoints (E15 owns the pipeline).
type ObservabilityConfig struct {
	LogLevel       string          `koanf:"log_level"        validate:"required,oneof=debug info warn error"`
	LogOutput      string          `koanf:"log_output"       validate:"omitempty,oneof=stdout file both"`
	LogFile        string          `koanf:"log_file"         validate:"omitempty"`
	LogMaxSizeMB   int             `koanf:"log_max_size_mb"  validate:"omitempty,min=1"`
	LogMaxBackups  int             `koanf:"log_max_backups"  validate:"omitempty,min=0"`
	LogMaxAgeDays  int             `koanf:"log_max_age_days" validate:"omitempty,min=0"`
	LogCompress    bool            `koanf:"log_compress"`
	OTLPEndpoint   string          `koanf:"otlp_endpoint"    validate:"omitempty,url"`
	SampleRatio    float64         `koanf:"sample_ratio"     validate:"gt=0,lte=1"`
	ExcludedRoutes []string        `koanf:"excluded_routes"  validate:"required,min=1,dive,required"`
	Profiling      ProfilingConfig `koanf:"profiling"`
}

// ProfilingConfig is the validated observability.profiling section. It maps
// onto the profiling adapter's constructor contract; profiling is disabled by
// default and no runtime sampling starts until explicitly enabled.
type ProfilingConfig struct {
	Enabled              bool              `json:"enabled"                koanf:"enabled"`
	ServerAddress        string            `json:"server_address"         koanf:"server_address"         validate:"required_if=Enabled true,omitempty,url"`
	ApplicationName      string            `json:"application_name"       koanf:"application_name"       validate:"required_if=Enabled true"`
	Environment          string            `json:"environment"            koanf:"environment"`
	UploadRate           time.Duration     `json:"upload_rate"            koanf:"upload_rate"            validate:"min=0"`
	MutexProfileFraction int               `json:"mutex_profile_fraction" koanf:"mutex_profile_fraction" validate:"min=0"`
	BlockProfileRate     int               `json:"block_profile_rate"     koanf:"block_profile_rate"     validate:"min=0"`
	DisableGCRuns        bool              `json:"disable_gc_runs"        koanf:"disable_gc_runs"`
	Tags                 map[string]string `json:"tags"                   koanf:"tags"`
}

// Profiling maps the validated app section onto the profiling adapter's
// Parameter Object. The adapter re-validates the result, so direct callers get
// the same tag policy and bounds as the YAML loader.
func (c ProfilingConfig) Profiling() (profiling.Config, error) {
	cfg := profiling.Config{
		Enabled:              c.Enabled,
		ServerAddress:        c.ServerAddress,
		ApplicationName:      c.ApplicationName,
		Environment:          c.Environment,
		UploadRate:           c.UploadRate,
		MutexProfileFraction: c.MutexProfileFraction,
		BlockProfileRate:     c.BlockProfileRate,
		DisableGCRuns:        c.DisableGCRuns,
		Tags:                 maps.Clone(c.Tags),
	}

	if err := cfg.Validate(); err != nil {
		return profiling.Config{}, err
	}

	return cfg, nil
}

// FeatureFlagConfig points at Unleash (E10 owns the provider).
type FeatureFlagConfig struct {
	UnleashURL string `koanf:"unleash_url" validate:"omitempty,url"`
}

// SecretsConfig locates the secret manager (E09-T05 implements resolution;
// any {{ secret:… }} value fails closed in the E01-T03 loader).
type SecretsConfig struct {
	Provider string `koanf:"provider" validate:"omitempty,oneof=openbao bitwarden env"`
}

// FXConfig pins the FX rate provider adapter (E10-T02). APIKeyEnv names the
// environment variable holding the provider credential; the value itself is
// never stored in Config, YAML, or logs. Every runtime adapter setting lives
// here so no Go constant shadows an operator-owned value.
type FXConfig struct {
	BaseURL           string `koanf:"base_url"            validate:"required,url"`
	APIKeyEnv         string `koanf:"api_key_env"         validate:"required"`
	Source            string `koanf:"source"              validate:"required,min=1,max=64"`
	LivePath          string `koanf:"live_path"           validate:"required,startswith=/"`
	FetchTimeoutSec   int    `koanf:"fetch_timeout_sec"   validate:"required,min=1"`
	MaxResponseBytes  int64  `koanf:"max_response_bytes"  validate:"required,min=1"`
	MaxFutureSkewSec  int    `koanf:"max_future_skew_sec" validate:"min=0"`
	MaxDecimalLen     int    `koanf:"max_decimal_len"     validate:"required,min=1"`
	StaleRetentionSec int    `koanf:"stale_retention_sec" validate:"required,min=1"`
	MaxQuoteAgeSec    int    `koanf:"max_quote_age_sec"   validate:"required,min=1"`
}

// PaymentsConfig adapts the E10-T03 payment processor. The credential is an
// environment variable NAME; its value is resolved at wiring time and never
// stored in Config, YAML, or logs. Mode selects the credential-free sandbox
// for dev/test or the credentialed live provider.
type PaymentsConfig struct {
	Mode                string                   `koanf:"mode"                  validate:"required,oneof=sandbox live"`
	BaseURL             string                   `koanf:"base_url"              validate:"required,url"`
	APIKeyEnv           string                   `koanf:"api_key_env"           validate:"required"`
	Source              string                   `koanf:"source"                validate:"required,min=1,max=64"`
	ChargePath          string                   `koanf:"charge_path"           validate:"required,startswith=/"`
	RefundPath          string                   `koanf:"refund_path"           validate:"required,startswith=/"`
	StatusPath          string                   `koanf:"status_path"           validate:"required,startswith=/"`
	ChallengePath       string                   `koanf:"challenge_path"        validate:"required,startswith=/"`
	WebhookPath         string                   `koanf:"webhook_path"          validate:"required,startswith=/"`
	CallTimeoutSec      int                      `koanf:"call_timeout_sec"      validate:"required,min=1"`
	MaxResponseBytes    int64                    `koanf:"max_response_bytes"    validate:"required,min=1"`
	WebhookToleranceSec int                      `koanf:"webhook_tolerance_sec" validate:"required,min=1"`
	SandboxLatencyMS    int                      `koanf:"sandbox_latency_ms"    validate:"min=0"`
	Settlement          PaymentsSettlementConfig `koanf:"settlement"            validate:"required"`
}

// PaymentsSettlementConfig maps each rail to its operator-configurable
// expected settlement window. Base defaults mirror docs/money-flow.md §5.
type PaymentsSettlementConfig struct {
	Card   SettlementWindowConfig `koanf:"card"`
	ACH    SettlementWindowConfig `koanf:"ach"`
	Wire   SettlementWindowConfig `koanf:"wire"`
	RTP    SettlementWindowConfig `koanf:"rtp"`
	Crypto SettlementWindowConfig `koanf:"crypto"`
	Wallet SettlementWindowConfig `koanf:"wallet"`
}

// SettlementWindowConfig is an inclusive hour range. Max may equal Min for
// rails with a single expected window; Min must never exceed Max.
type SettlementWindowConfig struct {
	MinHours int64 `koanf:"min_hours" validate:"min=0"`
	MaxHours int64 `koanf:"max_hours" validate:"min=0"`
}

// CoordinationConfig points at the etcd coordination plane.
type CoordinationConfig struct {
	EtcdEndpoints          []string `koanf:"etcd_endpoints"        validate:"required,min=1"`
	EtcdDialTimeoutSec     int      `koanf:"etcd_dial_timeout_sec" validate:"required,min=1"`
	EtcdElectionTTLSeconds int      `koanf:"etcd_election_ttl_sec" validate:"required,min=1"`
	LeaderKeyPrefix        string   `koanf:"leader_key_prefix"     validate:"required"`
}

// TenancyConfig pins tenant-lifecycle policy (E05-T01). E11 wiring maps
// MaxOnboardingAssets into TenantServiceParams; no Go file hardcodes it.
type TenancyConfig struct {
	MaxOnboardingAssets int `koanf:"max_onboarding_assets" validate:"required,min=1"`
}
