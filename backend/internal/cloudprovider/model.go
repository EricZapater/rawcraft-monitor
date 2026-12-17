package cloudprovider

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"rawcraft-monitor/backend/internal/shared"
)

type ProviderType string

const (
	ProviderTypeCloudflare ProviderType = "CLOUDFLARE"
)

type ProviderStatus string

const (
	StatusOK       ProviderStatus = "OK"
	StatusWarning  ProviderStatus = "WARNING"
	StatusCritical ProviderStatus = "CRITICAL"
	StatusError    ProviderStatus = "ERROR"
	StatusUnknown  ProviderStatus = "UNKNOWN"
)

type TriggerSource string

const (
	TriggerStartup   TriggerSource = "STARTUP"
	TriggerScheduled TriggerSource = "SCHEDULED"
	TriggerManual    TriggerSource = "MANUAL"
)

// CloudflareCredentials conté els secrets necessaris per consultar les APIs de Cloudflare.
// Aquesta estructura només s'emmagatzema xifrada a la BBDD i MAI s'envia en clar al frontend.
type CloudflareCredentials struct {
	AccountID string `json:"account_id"`
	APIToken  string `json:"api_token"`
}

// CloudflareR2Config defineix els límits del pla (Free Tier per defecte) per a Cloudflare R2.
type CloudflareR2Config struct {
	Enabled        bool    `json:"enabled"`
	StorageLimitGB float64 `json:"storage_limit_gb"`
	ClassALimit    int64   `json:"class_a_limit"`
	ClassBLimit    int64   `json:"class_b_limit"`
}

// CloudflareAIGatewayConfig defineix els límits del pla (Free Tier per defecte) per a Cloudflare AI Gateway.
type CloudflareAIGatewayConfig struct {
	Enabled    bool     `json:"enabled"`
	LogsLimit  int64    `json:"logs_limit"`
	GatewayIDs []string `json:"gateway_ids"`
}

// AlertThresholdsConfig defineix els percentatges d'avís (WARNING) i criticitat (CRITICAL).
type AlertThresholdsConfig struct {
	WarningPercent  float64 `json:"warning_percent"`
	CriticalPercent float64 `json:"critical_percent"`
}

// ProviderConfig conté tota la configuració funcional i d'alertes d'un proveïdor cloud.
type ProviderConfig struct {
	R2              CloudflareR2Config        `json:"r2"`
	AIGateway       CloudflareAIGatewayConfig `json:"ai_gateway"`
	AlertThresholds AlertThresholdsConfig     `json:"alert_thresholds"`
	SMTP            shared.SMTPConfig         `json:"smtp"`
}

// DefaultCloudflareConfig retorna la configuració inicial basada en el Free Tier de Cloudflare
// (10 GB R2, 1M Class A, 10M Class B, 100k logs AI Gateway) i llindars 80% / 95%.
func DefaultCloudflareConfig() ProviderConfig {
	return ProviderConfig{
		R2: CloudflareR2Config{
			Enabled:        true,
			StorageLimitGB: 10,
			ClassALimit:    1_000_000,
			ClassBLimit:    10_000_000,
		},
		AIGateway: CloudflareAIGatewayConfig{
			Enabled:    true,
			LogsLimit:  100_000,
			GatewayIDs: []string{},
		},
		AlertThresholds: AlertThresholdsConfig{
			WarningPercent:  80,
			CriticalPercent: 95,
		},
		SMTP: shared.SMTPConfig{
			Enabled:       true,
			UseGlobalSMTP: true,
			ToEmails:      []string{},
		},
	}
}

// NormalizeConfig assegura valors per defecte coherents quan falten camps o són <= 0.
func NormalizeConfig(cfg ProviderConfig) ProviderConfig {
	def := DefaultCloudflareConfig()
	if cfg.R2.StorageLimitGB <= 0 {
		cfg.R2.StorageLimitGB = def.R2.StorageLimitGB
	}
	if cfg.R2.ClassALimit <= 0 {
		cfg.R2.ClassALimit = def.R2.ClassALimit
	}
	if cfg.R2.ClassBLimit <= 0 {
		cfg.R2.ClassBLimit = def.R2.ClassBLimit
	}
	if cfg.AIGateway.LogsLimit <= 0 {
		cfg.AIGateway.LogsLimit = def.AIGateway.LogsLimit
	}
	if cfg.AIGateway.GatewayIDs == nil {
		cfg.AIGateway.GatewayIDs = []string{}
	}
	if cfg.AlertThresholds.WarningPercent <= 0 || cfg.AlertThresholds.WarningPercent >= 100 {
		cfg.AlertThresholds.WarningPercent = def.AlertThresholds.WarningPercent
	}
	if cfg.AlertThresholds.CriticalPercent <= cfg.AlertThresholds.WarningPercent || cfg.AlertThresholds.CriticalPercent > 100 {
		cfg.AlertThresholds.CriticalPercent = def.AlertThresholds.CriticalPercent
	}
	if cfg.SMTP.ToEmails == nil {
		cfg.SMTP.ToEmails = []string{}
	}
	return cfg
}

// UsageMetricSummary normalitza cada mètrica vigilada per a barres de progrés i avaluació d'alertes.
type UsageMetricSummary struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Service string         `json:"service"`
	Used    float64        `json:"used"`
	Limit   float64        `json:"limit"`
	Unit    string         `json:"unit"`
	Percent float64        `json:"percent"`
	Status  ProviderStatus `json:"status"`
}

type R2BucketUsage struct {
	Name         string  `json:"name"`
	StorageBytes int64   `json:"storage_bytes"`
	StorageGB    float64 `json:"storage_gb"`
	ObjectCount  int64   `json:"object_count"`
	ClassAOps    int64   `json:"class_a_ops"`
	ClassBOps    int64   `json:"class_b_ops"`
}

type R2UsageSnapshot struct {
	Enabled           bool            `json:"enabled"`
	Error             string          `json:"error,omitempty"`
	TotalStorageBytes int64           `json:"total_storage_bytes"`
	TotalStorageGB    float64         `json:"total_storage_gb"`
	TotalObjects      int64           `json:"total_objects"`
	ClassAOps         int64           `json:"class_a_ops"`
	ClassBOps         int64           `json:"class_b_ops"`
	Buckets           []R2BucketUsage `json:"buckets"`
}

type AIGatewayModelUsage struct {
	Gateway         string  `json:"gateway"`
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	Requests        int64   `json:"requests"`
	CachedRequests  int64   `json:"cached_requests"`
	ErroredRequests int64   `json:"errored_requests"`
	TokensIn        int64   `json:"tokens_in"`
	TokensOut       int64   `json:"tokens_out"`
	EstimatedCost   float64 `json:"estimated_cost"`
}

type AIGatewayItemUsage struct {
	ID              string  `json:"id"`
	StoredLogs      int64   `json:"stored_logs"`
	MonthlyRequests int64   `json:"monthly_requests"`
	CachedRequests  int64   `json:"cached_requests"`
	ErroredRequests int64   `json:"errored_requests"`
	TokensIn        int64   `json:"tokens_in"`
	TokensOut       int64   `json:"tokens_out"`
	EstimatedCost   float64 `json:"estimated_cost"`
}

type AIGatewayUsageSnapshot struct {
	Enabled              bool                  `json:"enabled"`
	Error                string                `json:"error,omitempty"`
	TotalStoredLogs      int64                 `json:"total_stored_logs"`
	TotalMonthlyRequests int64                 `json:"total_monthly_requests"`
	TotalCachedRequests  int64                 `json:"total_cached_requests"`
	TotalErroredRequests int64                 `json:"total_errored_requests"`
	TotalTokensIn        int64                 `json:"total_tokens_in"`
	TotalTokensOut       int64                 `json:"total_tokens_out"`
	TotalEstimatedCost   float64               `json:"total_estimated_cost"`
	Gateways             []AIGatewayItemUsage  `json:"gateways"`
	Models               []AIGatewayModelUsage `json:"models"`
}

type UsageMetricsPayload struct {
	Summaries []UsageMetricSummary    `json:"summaries"`
	R2        *R2UsageSnapshot        `json:"r2,omitempty"`
	AIGateway *AIGatewayUsageSnapshot `json:"ai_gateway,omitempty"`
}

type UsageSnapshot struct {
	ID              uuid.UUID           `json:"id"`
	CloudProviderID uuid.UUID           `json:"cloud_provider_id"`
	RecordedAt      time.Time           `json:"recorded_at"`
	BillingPeriod   string              `json:"billing_period"`
	TriggerSource   TriggerSource       `json:"trigger_source"`
	Metrics         UsageMetricsPayload `json:"metrics"`
}

type CloudProvider struct {
	ID                  uuid.UUID      `json:"id"`
	Name                string         `json:"name"`
	ProviderType        ProviderType   `json:"provider_type"`
	Description         string         `json:"description"`
	Enabled             bool           `json:"enabled"`
	PollIntervalMinutes int            `json:"poll_interval_minutes"`
	AccountID           string         `json:"account_id"`
	HasAPIToken         bool           `json:"has_api_token"`
	CredentialsPreview  string         `json:"credentials_preview"`
	Config              ProviderConfig `json:"config"`
	Status              ProviderStatus `json:"status"`
	LastCheckedAt       *time.Time     `json:"last_checked_at"`
	LastError           *string        `json:"last_error"`
	LatestSnapshot      *UsageSnapshot `json:"latest_snapshot,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	DeletedAt           *time.Time     `json:"-"`

	// Camp intern només usat pel repository/service per desxifrar credencials.
	credentialsEncrypted string
}

type CreateProviderRequest struct {
	Name                string         `json:"name"`
	ProviderType        ProviderType   `json:"provider_type"`
	Description         string         `json:"description"`
	Enabled             *bool          `json:"enabled,omitempty"`
	PollIntervalMinutes int            `json:"poll_interval_minutes"`
	AccountID           string         `json:"account_id"`
	APIToken            string         `json:"api_token"`
	Config              ProviderConfig `json:"config"`
}

type UpdateProviderRequest struct {
	Name                string         `json:"name"`
	Description         string         `json:"description"`
	Enabled             bool           `json:"enabled"`
	PollIntervalMinutes int            `json:"poll_interval_minutes"`
	AccountID           string         `json:"account_id"`
	APIToken            string         `json:"api_token"`
	Config              ProviderConfig `json:"config"`
}

// MaskCloudflarePreview genera una vista prèvia segura dels identificadors sense exposar el token complet.
func MaskCloudflarePreview(accountID, apiToken string) string {
	acc := strings.TrimSpace(accountID)
	tok := strings.TrimSpace(apiToken)

	accMask := acc
	if len(acc) > 10 {
		accMask = acc[:4] + "…" + acc[len(acc)-4:]
	}
	tokMask := "••••"
	if len(tok) >= 4 {
		tokMask = "••••" + tok[len(tok)-4:]
	}
	if accMask == "" {
		return fmt.Sprintf("token: %s", tokMask)
	}
	return fmt.Sprintf("account: %s • token: %s", accMask, tokMask)
}
