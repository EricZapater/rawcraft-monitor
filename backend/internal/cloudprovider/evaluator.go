package cloudprovider

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"rawcraft-monitor/backend/internal/alert"
)

// CloudAlertReporter desacobla l'avaluador d'alertes cloud per facilitar el testing unitari.
type CloudAlertReporter interface {
	ReportCloudAlertEvent(ctx context.Context, req alert.CloudAlertEventRequest) (*alert.Alert, error)
}

// EvaluateAndNotify avalua totes les mètriques del snapshot respecte als llindars Warning (80%) i Critical (95%)
// amb histèresi de resolució (-2%) i envia els esdeveniments corresponents al sistema d'alertes.
func EvaluateAndNotify(
	ctx context.Context,
	provider *CloudProvider,
	payload *UsageMetricsPayload,
	reporter CloudAlertReporter,
	now time.Time,
) ProviderStatus {
	if provider == nil || payload == nil {
		return StatusUnknown
	}

	cfg := NormalizeConfig(provider.Config)
	warnPct := cfg.AlertThresholds.WarningPercent
	critPct := cfg.AlertThresholds.CriticalPercent
	resolveThreshold := math.Max(0, warnPct-2.0)

	overallStatus := StatusOK

	for _, summary := range payload.Summaries {
		if summary.Limit <= 0 {
			continue
		}

		fingerprint := fmt.Sprintf("cloud:%s:%s", strings.ToLower(string(provider.ProviderType)), summary.Key)
		curVal := formatMetricValue(summary.Used, summary.Unit) + fmt.Sprintf(" (%.1f%%)", summary.Percent)
		limitStr := formatMetricValue(summary.Limit, summary.Unit)

		if summary.Percent >= critPct {
			overallStatus = StatusCritical
			threshStr := fmt.Sprintf("%.0f%% (%s)", critPct, limitStr)
			if reporter != nil {
				_, _ = reporter.ReportCloudAlertEvent(ctx, alert.CloudAlertEventRequest{
					CloudProviderID:   provider.ID,
					CloudProviderName: provider.Name,
					Fingerprint:       fingerprint,
					Status:            alert.StatusFiring,
					Category:          alert.CategoryCloudUsage,
					Severity:          alert.SeverityCritical,
					TargetName:        summary.Label,
					Title:             fmt.Sprintf("CLOUD_QUOTA_CRITICAL: %s al %.1f%% del límit", summary.Label, summary.Percent),
					Message:           fmt.Sprintf("El consum de %s a %s ha assolit %s sobre un límit de %s (llindar crític: %.0f%%).", summary.Label, provider.Name, formatMetricValue(summary.Used, summary.Unit), limitStr, critPct),
					CurrentValue:      &curVal,
					ThresholdValue:    &threshStr,
					SMTP:              cfg.SMTP,
					OccurredAt:        now,
				})
			}
		} else if summary.Percent >= warnPct {
			if overallStatus != StatusCritical {
				overallStatus = StatusWarning
			}
			threshStr := fmt.Sprintf("%.0f%% (%s)", warnPct, limitStr)
			if reporter != nil {
				_, _ = reporter.ReportCloudAlertEvent(ctx, alert.CloudAlertEventRequest{
					CloudProviderID:   provider.ID,
					CloudProviderName: provider.Name,
					Fingerprint:       fingerprint,
					Status:            alert.StatusFiring,
					Category:          alert.CategoryCloudUsage,
					Severity:          alert.SeverityWarning,
					TargetName:        summary.Label,
					Title:             fmt.Sprintf("CLOUD_QUOTA_WARNING: %s al %.1f%% del límit", summary.Label, summary.Percent),
					Message:           fmt.Sprintf("El consum de %s a %s ha superat el %.0f%% (%s de %s).", summary.Label, provider.Name, warnPct, formatMetricValue(summary.Used, summary.Unit), limitStr),
					CurrentValue:      &curVal,
					ThresholdValue:    &threshStr,
					SMTP:              cfg.SMTP,
					OccurredAt:        now,
				})
			}
		} else if summary.Percent < resolveThreshold {
			if reporter != nil {
				threshStr := fmt.Sprintf("< %.0f%%", warnPct)
				_, _ = reporter.ReportCloudAlertEvent(ctx, alert.CloudAlertEventRequest{
					CloudProviderID:   provider.ID,
					CloudProviderName: provider.Name,
					Fingerprint:       fingerprint,
					Status:            alert.StatusResolved,
					Category:          alert.CategoryCloudUsage,
					Severity:          alert.SeverityWarning,
					TargetName:        summary.Label,
					Title:             fmt.Sprintf("CLOUD_QUOTA_NORMALIZED: %s torna dins del llindar (%.1f%%)", summary.Label, summary.Percent),
					Message:           fmt.Sprintf("El consum de %s a %s s'ha normalitzat a %s sobre %s.", summary.Label, provider.Name, formatMetricValue(summary.Used, summary.Unit), limitStr),
					CurrentValue:      &curVal,
					ThresholdValue:    &threshStr,
					SMTP:              cfg.SMTP,
					OccurredAt:        now,
				})
			}
		}
	}

	return overallStatus
}

func formatMetricValue(val float64, unit string) string {
	switch unit {
	case "GB":
		return fmt.Sprintf("%.2f GB", val)
	case "ops":
		return fmt.Sprintf("%.0f ops", val)
	case "logs":
		return fmt.Sprintf("%.0f logs", val)
	default:
		return fmt.Sprintf("%.2f %s", val, unit)
	}
}
