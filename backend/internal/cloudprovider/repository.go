package cloudprovider

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrProviderNotFound  = errors.New("proveïdor cloud no trobat")
	ErrInvalidProviderOp = errors.New("operació de proveïdor cloud invàlida")
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func scanProvider(row pgx.Row) (*CloudProvider, error) {
	var p CloudProvider
	var cfgBytes []byte
	err := row.Scan(
		&p.ID, &p.Name, &p.ProviderType, &p.Description, &p.Enabled, &p.PollIntervalMinutes,
		&p.credentialsEncrypted, &p.CredentialsPreview, &cfgBytes,
		&p.Status, &p.LastCheckedAt, &p.LastError, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrProviderNotFound
		}
		return nil, err
	}

	if len(cfgBytes) > 0 {
		_ = json.Unmarshal(cfgBytes, &p.Config)
	}
	p.Config = NormalizeConfig(p.Config)
	p.HasAPIToken = p.credentialsEncrypted != ""
	return &p, nil
}

const selectProviderColumns = `
	SELECT id, name, provider_type, description, enabled, poll_interval_minutes,
	       credentials_encrypted, credentials_preview, config_json,
	       status, last_checked_at, last_error, created_at, updated_at
	FROM cloud_providers
`

func (r *Repository) GetByID(ctx context.Context, id uuid.UUID) (*CloudProvider, error) {
	row := r.pool.QueryRow(ctx, selectProviderColumns+`WHERE id = $1 AND deleted_at IS NULL`, id)
	return scanProvider(row)
}

func (r *Repository) ListByIDs(ctx context.Context, ids []uuid.UUID) ([]CloudProvider, error) {
	if len(ids) == 0 {
		return []CloudProvider{}, nil
	}
	rows, err := r.pool.Query(ctx, selectProviderColumns+`
		WHERE id = ANY($1) AND deleted_at IS NULL
		ORDER BY created_at ASC
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return collectProviderRows(rows)
}

func (r *Repository) ListAllActive(ctx context.Context) ([]CloudProvider, error) {
	rows, err := r.pool.Query(ctx, selectProviderColumns+`
		WHERE deleted_at IS NULL
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return collectProviderRows(rows)
}

func (r *Repository) ListAllEnabled(ctx context.Context) ([]CloudProvider, error) {
	rows, err := r.pool.Query(ctx, selectProviderColumns+`
		WHERE deleted_at IS NULL AND enabled = TRUE
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return collectProviderRows(rows)
}

func collectProviderRows(rows pgx.Rows) ([]CloudProvider, error) {
	out := make([]CloudProvider, 0)
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *Repository) Create(ctx context.Context, p *CloudProvider) error {
	cfgBytes, err := json.Marshal(p.Config)
	if err != nil {
		return err
	}

	err = r.pool.QueryRow(ctx, `
		INSERT INTO cloud_providers (
			id, name, provider_type, description, enabled, poll_interval_minutes,
			credentials_encrypted, credentials_preview, config_json,
			status, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), NOW())
		RETURNING created_at, updated_at
	`, p.ID, p.Name, p.ProviderType, p.Description, p.Enabled, p.PollIntervalMinutes,
		p.credentialsEncrypted, p.CredentialsPreview, cfgBytes, p.Status,
	).Scan(&p.CreatedAt, &p.UpdatedAt)
	return err
}

func (r *Repository) Update(ctx context.Context, p *CloudProvider) error {
	cfgBytes, err := json.Marshal(p.Config)
	if err != nil {
		return err
	}

	err = r.pool.QueryRow(ctx, `
		UPDATE cloud_providers
		SET name = $1,
		    description = $2,
		    enabled = $3,
		    poll_interval_minutes = $4,
		    credentials_encrypted = $5,
		    credentials_preview = $6,
		    config_json = $7,
		    updated_at = NOW()
		WHERE id = $8 AND deleted_at IS NULL
		RETURNING provider_type, status, last_checked_at, last_error, created_at, updated_at
	`, p.Name, p.Description, p.Enabled, p.PollIntervalMinutes,
		p.credentialsEncrypted, p.CredentialsPreview, cfgBytes, p.ID,
	).Scan(&p.ProviderType, &p.Status, &p.LastCheckedAt, &p.LastError, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProviderNotFound
		}
		return err
	}
	return nil
}

func (r *Repository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE cloud_providers SET deleted_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrProviderNotFound
	}
	return nil
}

func (r *Repository) UpdateCheckState(ctx context.Context, id uuid.UUID, status ProviderStatus, checkedAt time.Time, lastErr *string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE cloud_providers
		SET status = $1,
		    last_checked_at = $2,
		    last_error = $3,
		    updated_at = NOW()
		WHERE id = $4 AND deleted_at IS NULL
	`, status, checkedAt, lastErr, id)
	return err
}

func (r *Repository) InsertSnapshot(ctx context.Context, snap *UsageSnapshot) error {
	metricsBytes, err := json.Marshal(snap.Metrics)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO cloud_usage_snapshots (
			id, cloud_provider_id, recorded_at, billing_period, trigger_source, metrics_json, created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`, snap.ID, snap.CloudProviderID, snap.RecordedAt, snap.BillingPeriod, snap.TriggerSource, metricsBytes)
	return err
}

func (r *Repository) GetLatestSnapshot(ctx context.Context, providerID uuid.UUID) (*UsageSnapshot, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, cloud_provider_id, recorded_at, billing_period, trigger_source, metrics_json
		FROM cloud_usage_snapshots
		WHERE cloud_provider_id = $1
		ORDER BY recorded_at DESC
		LIMIT 1
	`, providerID)

	var snap UsageSnapshot
	var metricsBytes []byte
	err := row.Scan(&snap.ID, &snap.CloudProviderID, &snap.RecordedAt, &snap.BillingPeriod, &snap.TriggerSource, &metricsBytes)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if len(metricsBytes) > 0 {
		_ = json.Unmarshal(metricsBytes, &snap.Metrics)
	}
	return &snap, nil
}

func (r *Repository) ListSnapshots(ctx context.Context, providerID uuid.UUID, limit int) ([]UsageSnapshot, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, cloud_provider_id, recorded_at, billing_period, trigger_source, metrics_json
		FROM cloud_usage_snapshots
		WHERE cloud_provider_id = $1
		ORDER BY recorded_at DESC
		LIMIT $2
	`, providerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UsageSnapshot, 0)
	for rows.Next() {
		var snap UsageSnapshot
		var metricsBytes []byte
		if err := rows.Scan(&snap.ID, &snap.CloudProviderID, &snap.RecordedAt, &snap.BillingPeriod, &snap.TriggerSource, &metricsBytes); err != nil {
			return nil, err
		}
		if len(metricsBytes) > 0 {
			_ = json.Unmarshal(metricsBytes, &snap.Metrics)
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}
