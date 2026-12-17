package alert

import (
	"time"

	"github.com/google/uuid"

	"rawcraft-monitor/backend/internal/shared"
)

type AlertStatus string

const (
	StatusFiring   AlertStatus = "FIRING"
	StatusResolved AlertStatus = "RESOLVED"
)

type AlertType string

const (
	AlertTypeServer        AlertType = "SERVER"
	AlertTypeCloudProvider AlertType = "CLOUD_PROVIDER"
)

type AlertCategory string

const (
	CategoryHost         AlertCategory = "HOST"
	CategoryDocker       AlertCategory = "DOCKER"
	CategoryHttpEndpoint AlertCategory = "HTTP_ENDPOINT"
	CategoryPostgres     AlertCategory = "POSTGRES"
	CategoryHeartbeat    AlertCategory = "HEARTBEAT"
	CategoryCloudUsage   AlertCategory = "CLOUD_USAGE"
)

type AlertSeverity string

const (
	SeverityWarning  AlertSeverity = "WARNING"
	SeverityCritical AlertSeverity = "CRITICAL"
)

type AgentAlertEventRequest struct {
	ServerID        uuid.UUID     `json:"server_id"`
	Fingerprint     string        `json:"fingerprint"`
	Status          AlertStatus   `json:"status"`
	Category        AlertCategory `json:"category"`
	Severity        AlertSeverity `json:"severity"`
	TargetName      string        `json:"target_name"`
	Title           string        `json:"title"`
	Message         string        `json:"message"`
	CurrentValue    *string       `json:"current_value"`
	ThresholdValue  *string       `json:"threshold_value"`
	SMTPSentByAgent bool          `json:"smtp_sent_by_agent"`
	OccurredAt      time.Time     `json:"occurred_at"`
}

// CloudAlertEventRequest representa un esdeveniment d'alerta (FIRING/RESOLVED) originat per un proveïdor cloud.
type CloudAlertEventRequest struct {
	CloudProviderID   uuid.UUID         `json:"cloud_provider_id"`
	CloudProviderName string            `json:"cloud_provider_name"`
	Fingerprint       string            `json:"fingerprint"`
	Status            AlertStatus       `json:"status"`
	Category          AlertCategory     `json:"category"`
	Severity          AlertSeverity     `json:"severity"`
	TargetName        string            `json:"target_name"`
	Title             string            `json:"title"`
	Message           string            `json:"message"`
	CurrentValue      *string           `json:"current_value"`
	ThresholdValue    *string           `json:"threshold_value"`
	SMTP              shared.SMTPConfig `json:"-"`
	OccurredAt        time.Time         `json:"occurred_at"`
}

type Alert struct {
	ID                uuid.UUID     `json:"id"`
	AlertType         AlertType     `json:"alert_type"`
	ServerID          *uuid.UUID    `json:"server_id"`
	ServerName        string        `json:"server_name"`
	CloudProviderID   *uuid.UUID    `json:"cloud_provider_id"`
	CloudProviderName string        `json:"cloud_provider_name"`
	Fingerprint       string        `json:"fingerprint"`
	Status            AlertStatus   `json:"status"`
	Category          AlertCategory `json:"category"`
	Severity          AlertSeverity `json:"severity"`
	TargetName        string        `json:"target_name"`
	Title             string        `json:"title"`
	Message           string        `json:"message"`
	CurrentValue      *string       `json:"current_value"`
	ThresholdValue    *string       `json:"threshold_value"`
	Acknowledged      bool          `json:"acknowledged"`
	AcknowledgedBy    *string       `json:"acknowledged_by"`
	AcknowledgedAt    *time.Time    `json:"acknowledged_at"`
	FiredAt           time.Time     `json:"fired_at"`
	ResolvedAt        *time.Time    `json:"resolved_at"`
}

type AlertsListResponse struct {
	ActiveFiringCount int     `json:"active_firing_count"`
	Items             []Alert `json:"items"`
}

type AlertFilter struct {
	ServerIDs        []uuid.UUID
	CloudProviderIDs []uuid.UUID
	AlertType        string
	ServerID         *uuid.UUID
	CloudProviderID  *uuid.UUID
	Status           string
	Category         string
	Severity         string
	Limit            int
}
