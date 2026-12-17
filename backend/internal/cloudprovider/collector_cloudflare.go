package cloudprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const defaultCloudflareBaseURL = "https://api.cloudflare.com/client/v4"

// CloudflareCollector consulta les mètriques d'ús mensual de Cloudflare R2 i AI Gateway
// combinant la GraphQL Analytics API i les APIs REST v4 de Cloudflare.
type CloudflareCollector struct {
	baseURL    string
	httpClient *http.Client
}

func NewCloudflareCollector(baseURL string) *CloudflareCollector {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultCloudflareBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	return &CloudflareCollector{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *CloudflareCollector) Type() ProviderType {
	return ProviderTypeCloudflare
}

func (c *CloudflareCollector) Collect(ctx context.Context, rawCreds []byte, cfg ProviderConfig, now time.Time) (*UsageMetricsPayload, error) {
	var creds CloudflareCredentials
	if err := json.Unmarshal(rawCreds, &creds); err != nil {
		return nil, fmt.Errorf("credencials de Cloudflare invàlides: %w", err)
	}
	creds.AccountID = strings.TrimSpace(creds.AccountID)
	creds.APIToken = strings.TrimSpace(creds.APIToken)
	if creds.AccountID == "" || creds.APIToken == "" {
		return nil, fmt.Errorf("falten account_id o api_token de Cloudflare")
	}

	cfg = NormalizeConfig(cfg)
	utcNow := now.UTC()
	monthStart := time.Date(utcNow.Year(), utcNow.Month(), 1, 0, 0, 0, 0, time.UTC)

	payload := &UsageMetricsPayload{
		Summaries: make([]UsageMetricSummary, 0, 4),
	}

	var enabledCount int
	var errCount int
	var errMsgs []string

	if cfg.R2.Enabled {
		enabledCount++
		r2Snap, err := c.collectR2(ctx, creds, monthStart, utcNow)
		if err != nil {
			errCount++
			errMsgs = append(errMsgs, fmt.Sprintf("R2: %v", err))
			payload.R2 = &R2UsageSnapshot{
				Enabled: true,
				Error:   err.Error(),
				Buckets: []R2BucketUsage{},
			}
		} else {
			payload.R2 = r2Snap
			payload.Summaries = append(payload.Summaries,
				buildMetricSummary("r2_storage", "R2 Emmagatzematge", "R2", r2Snap.TotalStorageGB, cfg.R2.StorageLimitGB, "GB", cfg.AlertThresholds),
				buildMetricSummary("r2_class_a", "R2 Operacions Class A", "R2", float64(r2Snap.ClassAOps), float64(cfg.R2.ClassALimit), "ops", cfg.AlertThresholds),
				buildMetricSummary("r2_class_b", "R2 Operacions Class B", "R2", float64(r2Snap.ClassBOps), float64(cfg.R2.ClassBLimit), "ops", cfg.AlertThresholds),
			)
		}
	}

	if cfg.AIGateway.Enabled {
		enabledCount++
		aiSnap, err := c.collectAIGateway(ctx, creds, cfg.AIGateway.GatewayIDs, monthStart, utcNow)
		if err != nil {
			errCount++
			errMsgs = append(errMsgs, fmt.Sprintf("AI Gateway: %v", err))
			payload.AIGateway = &AIGatewayUsageSnapshot{
				Enabled:  true,
				Error:    err.Error(),
				Gateways: []AIGatewayItemUsage{},
				Models:   []AIGatewayModelUsage{},
			}
		} else {
			payload.AIGateway = aiSnap
			payload.Summaries = append(payload.Summaries,
				buildMetricSummary("ai_gateway_logs", "AI Gateway Logs", "AI_GATEWAY", float64(aiSnap.TotalStoredLogs), float64(cfg.AIGateway.LogsLimit), "logs", cfg.AlertThresholds),
			)
		}
	}

	if enabledCount > 0 && errCount == enabledCount {
		return payload, fmt.Errorf("error consultant Cloudflare: %s", strings.Join(errMsgs, " | "))
	}

	return payload, nil
}

func buildMetricSummary(key, label, service string, used, limit float64, unit string, thresholds AlertThresholdsConfig) UsageMetricSummary {
	pct := 0.0
	if limit > 0 {
		pct = (used / limit) * 100.0
	}
	pct = math.Round(pct*100) / 100

	status := StatusOK
	if pct >= thresholds.CriticalPercent {
		status = StatusCritical
	} else if pct >= thresholds.WarningPercent {
		status = StatusWarning
	}

	return UsageMetricSummary{
		Key:     key,
		Label:   label,
		Service: service,
		Used:    used,
		Limit:   limit,
		Unit:    unit,
		Percent: pct,
		Status:  status,
	}
}

// =========================================================================
// R2 COLLECTION
// =========================================================================

func (c *CloudflareCollector) collectR2(ctx context.Context, creds CloudflareCredentials, monthStart, now time.Time) (*R2UsageSnapshot, error) {
	bucketMap := make(map[string]*R2BucketUsage)
	ensureBucket := func(name string) *R2BucketUsage {
		if name == "" {
			name = "(desconegut)"
		}
		if b, ok := bucketMap[name]; ok {
			return b
		}
		b := &R2BucketUsage{Name: name}
		bucketMap[name] = b
		return b
	}

	// 1. Llistar buckets via REST (opcional però útil per mostrar buckets fins i tot amb 0 bytes)
	buckets, restErr := c.listR2Buckets(ctx, creds)
	if restErr == nil {
		for _, bName := range buckets {
			ensureBucket(bName)
		}
	}

	// 2. Emmagatzematge recent per bucket via GraphQL (últimes 48h, ordenat DESC per agafar només l'últim snapshot per bucket)
	storageStart := now.Add(-48 * time.Hour)
	if storageStart.Before(monthStart) && now.Sub(monthStart) < 48*time.Hour {
		// Dins dels primers 2 dies del mes està bé consultar fins a 48h enrere per obtenir l'última foto de storage
	}
	storageRows, storageErr := c.queryR2StorageGraphQL(ctx, creds, storageStart, now)
	if storageErr != nil && restErr != nil {
		return nil, storageErr
	}

	seenBucketStorage := make(map[string]bool)
	for _, row := range storageRows {
		bName := row.Dimensions.BucketName
		if bName == "" {
			continue
		}
		// IMPORTANT: agafem només la fila més recent per bucket (orderBy: [datetime_DESC])
		if seenBucketStorage[bName] {
			continue
		}
		seenBucketStorage[bName] = true

		b := ensureBucket(bName)
		totalBytes := row.Max.PayloadSize + row.Max.MetadataSize
		b.StorageBytes = totalBytes
		b.StorageGB = math.Round((float64(totalBytes)/1e9)*10000) / 10000
		b.ObjectCount = row.Max.ObjectCount
	}

	// 3. Operacions Class A / Class B del mes natural en curs via GraphQL
	opRows, opErr := c.queryR2OperationsGraphQL(ctx, creds, monthStart, now)
	if opErr != nil && storageErr != nil {
		return nil, opErr
	}

	for _, row := range opRows {
		b := ensureBucket(row.Dimensions.BucketName)
		class := classifyR2Action(row.Dimensions.ActionType)
		switch class {
		case "A":
			b.ClassAOps += row.Sum.Requests
		case "B":
			b.ClassBOps += row.Sum.Requests
		}
	}

	// Si alguna consulta GraphQL ha fallat però tenim error parcial, propaguem si no hem pogut obtenir operacions ni storage
	if storageErr != nil && opErr != nil {
		return nil, fmt.Errorf("storage: %v; operations: %v", storageErr, opErr)
	}

	snap := &R2UsageSnapshot{
		Enabled: true,
		Buckets: make([]R2BucketUsage, 0, len(bucketMap)),
	}
	for _, b := range bucketMap {
		snap.TotalStorageBytes += b.StorageBytes
		snap.TotalObjects += b.ObjectCount
		snap.ClassAOps += b.ClassAOps
		snap.ClassBOps += b.ClassBOps
		snap.Buckets = append(snap.Buckets, *b)
	}
	snap.TotalStorageGB = math.Round((float64(snap.TotalStorageBytes)/1e9)*10000) / 10000

	sort.Slice(snap.Buckets, func(i, j int) bool {
		return snap.Buckets[i].Name < snap.Buckets[j].Name
	})

	if storageErr != nil {
		snap.Error = fmt.Sprintf("Avís parcial R2 storage: %v", storageErr)
	} else if opErr != nil {
		snap.Error = fmt.Sprintf("Avís parcial R2 operacions: %v", opErr)
	}

	return snap, nil
}

// classifyR2Action classifica una acció R2 en "A" (escriptures/llistats), "B" (lectures) o "FREE" (eliminacions).
func classifyR2Action(action string) string {
	switch action {
	case "DeleteObject", "DeleteObjects", "DeleteBucket", "AbortMultipartUpload":
		return "FREE"
	case "GetObject", "HeadObject", "HeadBucket", "GetBucketCors", "GetBucketLocation",
		"GetBucketEncryption", "GetBucketLifecycle", "GetObjectTagging", "GetBucketVersioning",
		"UsageSummary", "GetBucketNotification", "GetBucketPublicUrl":
		return "B"
	case "PutObject", "CopyObject", "ListBuckets", "ListObjects", "ListObjectsV2",
		"ListMultipartUploads", "ListParts", "CreateMultipartUpload", "UploadPart",
		"UploadPartCopy", "CompleteMultipartUpload", "PutBucketCors", "PutBucketEncryption",
		"PutBucketLifecycle", "LifecycleStorageTierTransition", "PutObjectTagging",
		"CreateBucket", "PutBucketNotification":
		return "A"
	default:
		lower := strings.ToLower(action)
		if strings.HasPrefix(lower, "delete") || strings.HasPrefix(lower, "abort") {
			return "FREE"
		}
		if strings.HasPrefix(lower, "get") || strings.HasPrefix(lower, "head") {
			return "B"
		}
		return "A"
	}
}

type cfRestResponse[T any] struct {
	Success    bool        `json:"success"`
	Result     T           `json:"result"`
	ResultInfo *cfPageInfo `json:"result_info,omitempty"`
	Errors     []cfAPIError `json:"errors,omitempty"`
}

type cfPageInfo struct {
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	Count      int   `json:"count"`
	TotalCount int64 `json:"total_count"`
	TotalPages int   `json:"total_pages"`
}

type cfAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *CloudflareCollector) listR2Buckets(ctx context.Context, creds CloudflareCredentials) ([]string, error) {
	endpoint := fmt.Sprintf("%s/accounts/%s/r2/buckets", c.baseURL, url.PathEscape(creds.AccountID))
	var resp struct {
		Success bool `json:"success"`
		Result  struct {
			Buckets []struct {
				Name string `json:"name"`
			} `json:"buckets"`
		} `json:"result"`
		Errors []cfAPIError `json:"errors"`
	}
	if err := c.doRESTGet(ctx, creds.APIToken, endpoint, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, formatCFAPIErrors(resp.Errors)
	}
	out := make([]string, 0, len(resp.Result.Buckets))
	for _, b := range resp.Result.Buckets {
		if b.Name != "" {
			out = append(out, b.Name)
		}
	}
	return out, nil
}

type r2StorageGroupRow struct {
	Dimensions struct {
		Datetime   string `json:"datetime"`
		BucketName string `json:"bucketName"`
	} `json:"dimensions"`
	Max struct {
		ObjectCount  int64 `json:"objectCount"`
		PayloadSize  int64 `json:"payloadSize"`
		MetadataSize int64 `json:"metadataSize"`
	} `json:"max"`
}

func (c *CloudflareCollector) queryR2StorageGraphQL(ctx context.Context, creds CloudflareCredentials, start, end time.Time) ([]r2StorageGroupRow, error) {
	query := `
query R2StorageUsage($accountTag: String!, $start: Time!, $end: Time!) {
  viewer {
    accounts(filter: { accountTag: $accountTag }) {
      r2StorageAdaptiveGroups(
        limit: 1000
        filter: { datetime_geq: $start, datetime_leq: $end }
        orderBy: [datetime_DESC]
      ) {
        dimensions {
          datetime
          bucketName
        }
        max {
          objectCount
          payloadSize
          metadataSize
        }
      }
    }
  }
}`
	vars := map[string]interface{}{
		"accountTag": creds.AccountID,
		"start":      start.UTC().Format(time.RFC3339),
		"end":        end.UTC().Format(time.RFC3339),
	}

	var gqlResp struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					R2StorageAdaptiveGroups []r2StorageGroupRow `json:"r2StorageAdaptiveGroups"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.doGraphQL(ctx, creds.APIToken, query, vars, &gqlResp); err != nil {
		return nil, err
	}
	if len(gqlResp.Errors) > 0 && len(gqlResp.Data.Viewer.Accounts) == 0 {
		return nil, fmt.Errorf("graphql r2Storage: %s", gqlResp.Errors[0].Message)
	}
	if len(gqlResp.Data.Viewer.Accounts) == 0 {
		return nil, nil
	}
	return gqlResp.Data.Viewer.Accounts[0].R2StorageAdaptiveGroups, nil
}

type r2OperationsGroupRow struct {
	Dimensions struct {
		BucketName string `json:"bucketName"`
		ActionType string `json:"actionType"`
	} `json:"dimensions"`
	Sum struct {
		Requests int64 `json:"requests"`
	} `json:"sum"`
}

func (c *CloudflareCollector) queryR2OperationsGraphQL(ctx context.Context, creds CloudflareCredentials, start, end time.Time) ([]r2OperationsGroupRow, error) {
	query := `
query R2OperationsUsage($accountTag: String!, $start: Time!, $end: Time!) {
  viewer {
    accounts(filter: { accountTag: $accountTag }) {
      r2OperationsAdaptiveGroups(
        limit: 5000
        filter: { datetime_geq: $start, datetime_leq: $end }
      ) {
        dimensions {
          bucketName
          actionType
        }
        sum {
          requests
        }
      }
    }
  }
}`
	vars := map[string]interface{}{
		"accountTag": creds.AccountID,
		"start":      start.UTC().Format(time.RFC3339),
		"end":        end.UTC().Format(time.RFC3339),
	}

	var gqlResp struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					R2OperationsAdaptiveGroups []r2OperationsGroupRow `json:"r2OperationsAdaptiveGroups"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.doGraphQL(ctx, creds.APIToken, query, vars, &gqlResp); err != nil {
		return nil, err
	}
	if len(gqlResp.Errors) > 0 && len(gqlResp.Data.Viewer.Accounts) == 0 {
		return nil, fmt.Errorf("graphql r2Operations: %s", gqlResp.Errors[0].Message)
	}
	if len(gqlResp.Data.Viewer.Accounts) == 0 {
		return nil, nil
	}
	return gqlResp.Data.Viewer.Accounts[0].R2OperationsAdaptiveGroups, nil
}

// =========================================================================
// AI GATEWAY COLLECTION
// =========================================================================

func (c *CloudflareCollector) collectAIGateway(ctx context.Context, creds CloudflareCredentials, filterGatewayIDs []string, monthStart, now time.Time) (*AIGatewayUsageSnapshot, error) {
	filterSet := make(map[string]bool)
	for _, g := range filterGatewayIDs {
		trimmed := strings.TrimSpace(g)
		if trimmed != "" {
			filterSet[trimmed] = true
		}
	}

	gatewayMap := make(map[string]*AIGatewayItemUsage)
	ensureGateway := func(id string) *AIGatewayItemUsage {
		if id == "" {
			id = "(desconegut)"
		}
		if g, ok := gatewayMap[id]; ok {
			return g
		}
		g := &AIGatewayItemUsage{ID: id}
		gatewayMap[id] = g
		return g
	}

	// 1. Llistar gateways existents via REST
	gateways, listErr := c.listAIGateways(ctx, creds)
	if listErr == nil {
		for _, gwID := range gateways {
			if len(filterSet) > 0 && !filterSet[gwID] {
				continue
			}
			ensureGateway(gwID)
		}
	} else if len(filterSet) > 0 {
		// Si l'usuari ha especificat gateways manualment però el llistat falla, els utilitzem igualment
		for gwID := range filterSet {
			ensureGateway(gwID)
		}
	}

	// 2. Per cada gateway, consultar el recompte de logs emmagatzemats via REST (result_info.total_count)
	var logsErr error
	for gwID, gw := range gatewayMap {
		totalLogs, err := c.fetchAIGatewayLogsCount(ctx, creds, gwID)
		if err != nil {
			if logsErr == nil {
				logsErr = err
			}
			continue
		}
		gw.StoredLogs = totalLogs
	}

	// 3. Consultar analítiques del mes via GraphQL (peticions, caché, errors, tokens, cost)
	gqlRows, gqlErr := c.queryAIGatewayGraphQL(ctx, creds, monthStart, now)
	if listErr != nil && logsErr != nil && gqlErr != nil {
		return nil, fmt.Errorf("rest: %v; graphql: %v", listErr, gqlErr)
	}
	if listErr != nil && len(gatewayMap) == 0 && gqlErr != nil {
		return nil, fmt.Errorf("rest: %v; graphql: %v", listErr, gqlErr)
	}

	snap := &AIGatewayUsageSnapshot{
		Enabled:  true,
		Gateways: make([]AIGatewayItemUsage, 0, len(gatewayMap)),
		Models:   make([]AIGatewayModelUsage, 0, len(gqlRows)),
	}

	// Enllaçar mètriques GraphQL per gateway i model
	for _, row := range gqlRows {
		gwID := row.Dimensions.Gateway
		if len(filterSet) > 0 && !filterSet[gwID] {
			continue
		}
		gw := ensureGateway(gwID)
		gw.MonthlyRequests += row.Count
		gw.CachedRequests += row.Sum.CachedRequests
		gw.ErroredRequests += row.Sum.ErroredRequests
		gw.TokensIn += row.Sum.UncachedTokensIn
		gw.TokensOut += row.Sum.UncachedTokensOut
		gw.EstimatedCost += row.Sum.Cost

		snap.Models = append(snap.Models, AIGatewayModelUsage{
			Gateway:         gwID,
			Provider:        row.Dimensions.Provider,
			Model:           row.Dimensions.Model,
			Requests:        row.Count,
			CachedRequests:  row.Sum.CachedRequests,
			ErroredRequests: row.Sum.ErroredRequests,
			TokensIn:        row.Sum.UncachedTokensIn,
			TokensOut:       row.Sum.UncachedTokensOut,
			EstimatedCost:   math.Round(row.Sum.Cost*10000) / 10000,
		})
	}

	// Si REST logs count no ha pogut obtenir total_count però hi ha gateways descoberts per GraphQL, provem ara
	if listErr != nil {
		for gwID, gw := range gatewayMap {
			if gw.StoredLogs == 0 {
				if cnt, err := c.fetchAIGatewayLogsCount(ctx, creds, gwID); err == nil {
					gw.StoredLogs = cnt
				}
			}
		}
	}

	for _, gw := range gatewayMap {
		gw.EstimatedCost = math.Round(gw.EstimatedCost*10000) / 10000
		snap.TotalStoredLogs += gw.StoredLogs
		snap.TotalMonthlyRequests += gw.MonthlyRequests
		snap.TotalCachedRequests += gw.CachedRequests
		snap.TotalErroredRequests += gw.ErroredRequests
		snap.TotalTokensIn += gw.TokensIn
		snap.TotalTokensOut += gw.TokensOut
		snap.TotalEstimatedCost += gw.EstimatedCost
		snap.Gateways = append(snap.Gateways, *gw)
	}
	snap.TotalEstimatedCost = math.Round(snap.TotalEstimatedCost*10000) / 10000

	sort.Slice(snap.Gateways, func(i, j int) bool {
		return snap.Gateways[i].ID < snap.Gateways[j].ID
	})
	sort.Slice(snap.Models, func(i, j int) bool {
		return snap.Models[i].Requests > snap.Models[j].Requests
	})

	if gqlErr != nil && logsErr != nil {
		snap.Error = fmt.Sprintf("Avís parcial AI Gateway: %v / %v", logsErr, gqlErr)
	} else if gqlErr != nil {
		snap.Error = fmt.Sprintf("Avís parcial GraphQL AI Gateway: %v", gqlErr)
	} else if logsErr != nil {
		snap.Error = fmt.Sprintf("Avís parcial recompte logs AI Gateway: %v", logsErr)
	}

	return snap, nil
}

func (c *CloudflareCollector) listAIGateways(ctx context.Context, creds CloudflareCredentials) ([]string, error) {
	endpoint := fmt.Sprintf("%s/accounts/%s/ai-gateway/gateways?per_page=100", c.baseURL, url.PathEscape(creds.AccountID))
	var resp cfRestResponse[[]struct {
		ID string `json:"id"`
	}]
	if err := c.doRESTGet(ctx, creds.APIToken, endpoint, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, formatCFAPIErrors(resp.Errors)
	}
	out := make([]string, 0, len(resp.Result))
	for _, g := range resp.Result {
		if g.ID != "" {
			out = append(out, g.ID)
		}
	}
	return out, nil
}

func (c *CloudflareCollector) fetchAIGatewayLogsCount(ctx context.Context, creds CloudflareCredentials, gatewayID string) (int64, error) {
	endpoint := fmt.Sprintf(
		"%s/accounts/%s/ai-gateway/gateways/%s/logs?per_page=1&page=1",
		c.baseURL, url.PathEscape(creds.AccountID), url.PathEscape(gatewayID),
	)
	var resp cfRestResponse[[]json.RawMessage]
	if err := c.doRESTGet(ctx, creds.APIToken, endpoint, &resp); err != nil {
		return 0, err
	}
	if !resp.Success {
		return 0, formatCFAPIErrors(resp.Errors)
	}
	if resp.ResultInfo != nil {
		return resp.ResultInfo.TotalCount, nil
	}
	return int64(len(resp.Result)), nil
}

type aiGatewayGroupRow struct {
	Count      int64 `json:"count"`
	Dimensions struct {
		Gateway  string `json:"gateway"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	} `json:"dimensions"`
	Sum struct {
		CachedRequests    int64   `json:"cachedRequests"`
		ErroredRequests   int64   `json:"erroredRequests"`
		Cost              float64 `json:"cost"`
		UncachedTokensIn  int64   `json:"uncachedTokensIn"`
		UncachedTokensOut int64   `json:"uncachedTokensOut"`
	} `json:"sum"`
}

func (c *CloudflareCollector) queryAIGatewayGraphQL(ctx context.Context, creds CloudflareCredentials, start, end time.Time) ([]aiGatewayGroupRow, error) {
	fullQuery := `
query AIGatewayUsage($accountTag: String!, $start: Time!, $end: Time!) {
  viewer {
    accounts(filter: { accountTag: $accountTag }) {
      aiGatewayRequestsAdaptiveGroups(
        limit: 1000
        filter: { datetimeHour_geq: $start, datetimeHour_leq: $end }
      ) {
        count
        dimensions {
          gateway
          provider
          model
        }
        sum {
          cachedRequests
          erroredRequests
          cost
          uncachedTokensIn
          uncachedTokensOut
        }
      }
    }
  }
}`
	vars := map[string]interface{}{
		"accountTag": creds.AccountID,
		"start":      start.UTC().Format(time.RFC3339),
		"end":        end.UTC().Format(time.RFC3339),
	}

	type gqlPayload struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					AIGatewayRequestsAdaptiveGroups []aiGatewayGroupRow `json:"aiGatewayRequestsAdaptiveGroups"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	var gqlResp gqlPayload
	err := c.doGraphQL(ctx, creds.APIToken, fullQuery, vars, &gqlResp)
	if err == nil && len(gqlResp.Errors) == 0 && len(gqlResp.Data.Viewer.Accounts) > 0 {
		return gqlResp.Data.Viewer.Accounts[0].AIGatewayRequestsAdaptiveGroups, nil
	}

	// Fallback simplificat si algun camp de `sum` canvia al schema de Cloudflare
	minimalQuery := `
query AIGatewayUsageMinimal($accountTag: String!, $start: Time!, $end: Time!) {
  viewer {
    accounts(filter: { accountTag: $accountTag }) {
      aiGatewayRequestsAdaptiveGroups(
        limit: 1000
        filter: { datetimeHour_geq: $start, datetimeHour_leq: $end }
      ) {
        count
        dimensions {
          gateway
          provider
          model
        }
      }
    }
  }
}`
	var minResp gqlPayload
	if minErr := c.doGraphQL(ctx, creds.APIToken, minimalQuery, vars, &minResp); minErr != nil {
		if err != nil {
			return nil, err
		}
		return nil, minErr
	}
	if len(minResp.Errors) > 0 && len(minResp.Data.Viewer.Accounts) == 0 {
		return nil, fmt.Errorf("graphql aiGateway: %s", minResp.Errors[0].Message)
	}
	if len(minResp.Data.Viewer.Accounts) == 0 {
		return nil, nil
	}
	return minResp.Data.Viewer.Accounts[0].AIGatewayRequestsAdaptiveGroups, nil
}

// =========================================================================
// HTTP HELPERS
// =========================================================================

func (c *CloudflareCollector) doRESTGet(ctx context.Context, token, endpoint string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d de Cloudflare REST (%s)", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}
	return json.Unmarshal(bodyBytes, out)
}

func (c *CloudflareCollector) doGraphQL(ctx context.Context, token, query string, variables map[string]interface{}, out interface{}) error {
	payloadBytes, err := json.Marshal(map[string]interface{}{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/graphql", bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d de Cloudflare GraphQL (%s)", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}
	return json.Unmarshal(bodyBytes, out)
}

func formatCFAPIErrors(errs []cfAPIError) error {
	if len(errs) == 0 {
		return fmt.Errorf("resposta no satisfactòria de Cloudflare API")
	}
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, fmt.Sprintf("[%d] %s", e.Code, e.Message))
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}
