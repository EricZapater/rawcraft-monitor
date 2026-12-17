package cloudprovider

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestCloudflareCollector_CollectR2AndAIGateway(t *testing.T) {
	collector := NewCloudflareCollector("https://mock.cloudflare.local/client/v4")
	collector.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer cf-test-token" {
				return jsonResponse(http.StatusUnauthorized, `{"success":false}`), nil
			}

			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acc-123/r2/buckets":
				return jsonResponse(http.StatusOK, `{
					"success": true,
					"result": {
						"buckets": [{"name": "media-bucket"}, {"name": "backups-bucket"}]
					}
				}`), nil

			case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acc-123/ai-gateway/gateways":
				return jsonResponse(http.StatusOK, `{
					"success": true,
					"result": [{"id": "main-ai-gw"}]
				}`), nil

			case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acc-123/ai-gateway/gateways/main-ai-gw/logs":
				return jsonResponse(http.StatusOK, `{
					"success": true,
					"result": [{}],
					"result_info": {"page": 1, "per_page": 1, "count": 1, "total_count": 82500, "total_pages": 82500}
				}`), nil

			case r.Method == http.MethodPost && r.URL.Path == "/client/v4/graphql":
				bodyBytes, _ := io.ReadAll(r.Body)
				var req struct {
					Query string `json:"query"`
				}
				_ = json.Unmarshal(bodyBytes, &req)

				switch {
				case strings.Contains(req.Query, "r2StorageAdaptiveGroups"):
					// Inclou múltiples files per bucket per verificar la deduplicació per l'últim timestamp
					return jsonResponse(http.StatusOK, `{
						"data": {
							"viewer": {
								"accounts": [{
									"r2StorageAdaptiveGroups": [
										{
											"dimensions": {"datetime": "2026-12-17T10:00:00Z", "bucketName": "media-bucket"},
											"max": {"objectCount": 120, "payloadSize": 8000000000, "metadataSize": 500000000}
										},
										{
											"dimensions": {"datetime": "2026-12-17T08:00:00Z", "bucketName": "media-bucket"},
											"max": {"objectCount": 110, "payloadSize": 7000000000, "metadataSize": 400000000}
										},
										{
											"dimensions": {"datetime": "2026-12-17T10:00:00Z", "bucketName": "backups-bucket"},
											"max": {"objectCount": 10, "payloadSize": 500000000, "metadataSize": 0}
										}
									]
								}]
							}
						}
					}`), nil

				case strings.Contains(req.Query, "r2OperationsAdaptiveGroups"):
					return jsonResponse(http.StatusOK, `{
						"data": {
							"viewer": {
								"accounts": [{
									"r2OperationsAdaptiveGroups": [
										{"dimensions": {"bucketName": "media-bucket", "actionType": "PutObject"}, "sum": {"requests": 600000}},
										{"dimensions": {"bucketName": "media-bucket", "actionType": "ListObjectsV2"}, "sum": {"requests": 250000}},
										{"dimensions": {"bucketName": "media-bucket", "actionType": "GetObject"}, "sum": {"requests": 4200000}},
										{"dimensions": {"bucketName": "media-bucket", "actionType": "DeleteObject"}, "sum": {"requests": 50000}}
									]
								}]
							}
						}
					}`), nil

				case strings.Contains(req.Query, "aiGatewayRequestsAdaptiveGroups"):
					return jsonResponse(http.StatusOK, `{
						"data": {
							"viewer": {
								"accounts": [{
									"aiGatewayRequestsAdaptiveGroups": [
										{
											"count": 15000,
											"dimensions": {"gateway": "main-ai-gw", "provider": "openai", "model": "gpt-4o-mini"},
											"sum": {"cachedRequests": 3000, "erroredRequests": 12, "cost": 1.25, "uncachedTokensIn": 500000, "uncachedTokensOut": 250000}
										}
									]
								}]
							}
						}
					}`), nil
				}
			}

			return jsonResponse(http.StatusNotFound, `{"success":false}`), nil
		}),
	}

	credsJSON, _ := json.Marshal(CloudflareCredentials{
		AccountID: "acc-123",
		APIToken:  "cf-test-token",
	})

	cfg := DefaultCloudflareConfig()
	now := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)

	payload, err := collector.Collect(t.Context(), credsJSON, cfg, now)
	if err != nil {
		t.Fatalf("Collect ha fallat: %v", err)
	}
	if payload.R2 == nil || payload.AIGateway == nil {
		t.Fatalf("s'esperaven R2 i AIGateway poblats")
	}

	// Storage: (8.5GB media-bucket deduplicat + 0.5GB backups-bucket) = 9.0 GB (90% de 10 GB)
	if payload.R2.TotalStorageGB != 9.0 {
		t.Errorf("TotalStorageGB = %v; s'esperava 9.0", payload.R2.TotalStorageGB)
	}
	// Class A: 600k + 250k = 850k (DeleteObject ignorat per ser gratuït)
	if payload.R2.ClassAOps != 850000 {
		t.Errorf("ClassAOps = %d; s'esperava 850000", payload.R2.ClassAOps)
	}
	// Class B: 4.2M
	if payload.R2.ClassBOps != 4200000 {
		t.Errorf("ClassBOps = %d; s'esperava 4200000", payload.R2.ClassBOps)
	}
	// AI Gateway Logs: 82500 (82.5% de 100k)
	if payload.AIGateway.TotalStoredLogs != 82500 {
		t.Errorf("TotalStoredLogs = %d; s'esperava 82500", payload.AIGateway.TotalStoredLogs)
	}
	if payload.AIGateway.TotalMonthlyRequests != 15000 {
		t.Errorf("TotalMonthlyRequests = %d; s'esperava 15000", payload.AIGateway.TotalMonthlyRequests)
	}

	if len(payload.Summaries) != 4 {
		t.Fatalf("s'esperaven 4 resums, rebut: %d", len(payload.Summaries))
	}

	summaryStatus := make(map[string]ProviderStatus)
	for _, s := range payload.Summaries {
		summaryStatus[s.Key] = s.Status
	}
	if summaryStatus["r2_storage"] != StatusWarning {
		t.Errorf("r2_storage status = %s; s'esperava WARNING (90%%)", summaryStatus["r2_storage"])
	}
	if summaryStatus["r2_class_a"] != StatusWarning {
		t.Errorf("r2_class_a status = %s; s'esperava WARNING (85%%)", summaryStatus["r2_class_a"])
	}
	if summaryStatus["r2_class_b"] != StatusOK {
		t.Errorf("r2_class_b status = %s; s'esperava OK (42%%)", summaryStatus["r2_class_b"])
	}
	if summaryStatus["ai_gateway_logs"] != StatusWarning {
		t.Errorf("ai_gateway_logs status = %s; s'esperava WARNING (82.5%%)", summaryStatus["ai_gateway_logs"])
	}
}
