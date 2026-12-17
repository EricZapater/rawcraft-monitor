package cloudprovider

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"rawcraft-monitor/backend/internal/alert"
)

type fakeAlertReporter struct {
	events []alert.CloudAlertEventRequest
}

func (f *fakeAlertReporter) ReportCloudAlertEvent(_ context.Context, req alert.CloudAlertEventRequest) (*alert.Alert, error) {
	f.events = append(f.events, req)
	return &alert.Alert{
		ID:          uuid.New(),
		AlertType:   alert.AlertTypeCloudProvider,
		Fingerprint: req.Fingerprint,
		Status:      req.Status,
		Severity:    req.Severity,
	}, nil
}

func TestEvaluateAndNotify_ThresholdsAndHysteresis(t *testing.T) {
	provider := &CloudProvider{
		ID:           uuid.New(),
		Name:         "Cloudflare Principal",
		ProviderType: ProviderTypeCloudflare,
		Config:       DefaultCloudflareConfig(),
	}
	now := time.Now().UTC()

	// 1. Sota llindar (50% i 79% dins banda d'histèresi <80 però >=78):
	//    50% envia RESOLVED (el repositori només notifica si hi havia FIRING); 79% NO envia ni FIRING ni RESOLVED.
	reporter := &fakeAlertReporter{}
	status := EvaluateAndNotify(t.Context(), provider, &UsageMetricsPayload{
		Summaries: []UsageMetricSummary{
			{Key: "r2_storage", Label: "R2 Emmagatzematge", Used: 5, Limit: 10, Unit: "GB", Percent: 50, Status: StatusOK},
			{Key: "ai_gateway_logs", Label: "AI Gateway Logs", Used: 79000, Limit: 100000, Unit: "logs", Percent: 79, Status: StatusOK},
		},
	}, reporter, now)
	if status != StatusOK {
		t.Fatalf("status = %s; s'esperava OK", status)
	}
	if len(reporter.events) != 1 || reporter.events[0].Status != alert.StatusResolved {
		t.Fatalf("s'esperava 1 event RESOLVED per al 50%% i cap per al 79%%, rebut: %+v", reporter.events)
	}

	// 2. Superar 80% -> FIRING WARNING
	reporter = &fakeAlertReporter{}
	status = EvaluateAndNotify(t.Context(), provider, &UsageMetricsPayload{
		Summaries: []UsageMetricSummary{
			{Key: "r2_storage", Label: "R2 Emmagatzematge", Used: 8.2, Limit: 10, Unit: "GB", Percent: 82, Status: StatusWarning},
		},
	}, reporter, now)
	if status != StatusWarning {
		t.Fatalf("status = %s; s'esperava WARNING", status)
	}
	if len(reporter.events) != 1 || reporter.events[0].Status != alert.StatusFiring || reporter.events[0].Severity != alert.SeverityWarning {
		t.Fatalf("event inesperat per al 82%%: %+v", reporter.events)
	}

	// 3. Superar 95% -> FIRING CRITICAL
	reporter = &fakeAlertReporter{}
	status = EvaluateAndNotify(t.Context(), provider, &UsageMetricsPayload{
		Summaries: []UsageMetricSummary{
			{Key: "ai_gateway_logs", Label: "AI Gateway Logs", Used: 96000, Limit: 100000, Unit: "logs", Percent: 96, Status: StatusCritical},
			{Key: "r2_storage", Label: "R2 Emmagatzematge", Used: 8.2, Limit: 10, Unit: "GB", Percent: 82, Status: StatusWarning},
		},
	}, reporter, now)
	if status != StatusCritical {
		t.Fatalf("status = %s; s'esperava CRITICAL", status)
	}
	if len(reporter.events) != 2 || reporter.events[0].Severity != alert.SeverityCritical {
		t.Fatalf("s'esperava escalada a CRITICAL, rebut: %+v", reporter.events)
	}
}
