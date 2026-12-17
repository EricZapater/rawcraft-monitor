package cloudprovider

import (
	"context"
	"time"
)

// Collector defineix el contracte que ha d'implementar cada proveïdor cloud (Cloudflare, i en un futur AWS/GCP).
type Collector interface {
	Type() ProviderType
	Collect(ctx context.Context, rawCreds []byte, cfg ProviderConfig, now time.Time) (*UsageMetricsPayload, error)
}
