package alert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrAlertNotFound = errors.New("alerta no trobada")
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const selectAlertColumns = `
	SELECT a.id, a.alert_type, a.server_id, COALESCE(s.name, '') AS server_name,
	       a.cloud_provider_id, COALESCE(cp.name, '') AS cloud_provider_name,
	       a.fingerprint, a.status, a.category, a.severity, a.target_name, a.title, a.message,
	       a.current_value, a.threshold_value, a.acknowledged, a.acknowledged_by,
	       a.acknowledged_at, a.fired_at, a.resolved_at
	FROM alerts a
	LEFT JOIN servers s ON s.id = a.server_id
	LEFT JOIN cloud_providers cp ON cp.id = a.cloud_provider_id
`

func scanAlert(row pgx.Row) (*Alert, error) {
	var a Alert
	err := row.Scan(
		&a.ID, &a.AlertType, &a.ServerID, &a.ServerName,
		&a.CloudProviderID, &a.CloudProviderName,
		&a.Fingerprint, &a.Status, &a.Category, &a.Severity, &a.TargetName, &a.Title, &a.Message,
		&a.CurrentValue, &a.ThresholdValue, &a.Acknowledged, &a.AcknowledgedBy,
		&a.AcknowledgedAt, &a.FiredAt, &a.ResolvedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAlertNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (r *Repository) GetByID(ctx context.Context, id uuid.UUID) (*Alert, error) {
	row := r.pool.QueryRow(ctx, selectAlertColumns+` WHERE a.id = $1`, id)
	return scanAlert(row)
}

func (r *Repository) GetFiringByFingerprint(ctx context.Context, serverID uuid.UUID, fingerprint string) (*Alert, error) {
	row := r.pool.QueryRow(ctx, selectAlertColumns+`
		WHERE a.alert_type = 'SERVER' AND a.server_id = $1 AND a.fingerprint = $2 AND a.status = 'FIRING'
		ORDER BY a.fired_at DESC
		LIMIT 1
	`, serverID, fingerprint)
	return scanAlert(row)
}

func (r *Repository) GetFiringCloudByFingerprint(ctx context.Context, cloudProviderID uuid.UUID, fingerprint string) (*Alert, error) {
	row := r.pool.QueryRow(ctx, selectAlertColumns+`
		WHERE a.alert_type = 'CLOUD_PROVIDER' AND a.cloud_provider_id = $1 AND a.fingerprint = $2 AND a.status = 'FIRING'
		ORDER BY a.fired_at DESC
		LIMIT 1
	`, cloudProviderID, fingerprint)
	return scanAlert(row)
}

func (r *Repository) UpsertFiringAlert(ctx context.Context, req AgentAlertEventRequest, serverName string) (*Alert, bool, error) {
	existing, err := r.GetFiringByFingerprint(ctx, req.ServerID, req.Fingerprint)
	if err != nil && !errors.Is(err, ErrAlertNotFound) {
		return nil, false, err
	}

	occurred := req.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}

	if existing != nil {
		significantChange := existing.Severity != req.Severity ||
			(!strings.Contains(existing.Title, "CrashLoop") && strings.Contains(req.Title, "CrashLoop"))

		_, err := r.pool.Exec(ctx, `
			UPDATE alerts
			SET severity = $1,
			    title = $2,
			    message = $3,
			    current_value = $4,
			    threshold_value = $5,
			    updated_at = NOW()
			WHERE id = $6
		`, req.Severity, req.Title, req.Message, req.CurrentValue, req.ThresholdValue, existing.ID)
		if err != nil {
			return nil, false, err
		}
		updated, err := r.GetByID(ctx, existing.ID)
		return updated, significantChange, err
	}

	newID := uuid.New()
	_, err = r.pool.Exec(ctx, `
		INSERT INTO alerts (
			id, alert_type, server_id, cloud_provider_id, fingerprint, status, category, severity,
			target_name, title, message, current_value, threshold_value,
			acknowledged, fired_at, created_at, updated_at
		)
		VALUES ($1, 'SERVER', $2, NULL, $3, 'FIRING', $4, $5, $6, $7, $8, $9, $10, FALSE, $11, NOW(), NOW())
	`, newID, req.ServerID, req.Fingerprint, req.Category, req.Severity,
		req.TargetName, req.Title, req.Message, req.CurrentValue, req.ThresholdValue, occurred)
	if err != nil {
		return nil, false, err
	}

	created, err := r.GetByID(ctx, newID)
	if err != nil {
		return nil, false, err
	}
	if created.ServerName == "" {
		created.ServerName = serverName
	}
	return created, true, nil
}

func (r *Repository) ResolveAlert(ctx context.Context, req AgentAlertEventRequest, serverName string) (*Alert, bool, error) {
	existing, err := r.GetFiringByFingerprint(ctx, req.ServerID, req.Fingerprint)
	if err != nil && !errors.Is(err, ErrAlertNotFound) {
		return nil, false, err
	}

	occurred := req.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}

	if existing != nil {
		_, err := r.pool.Exec(ctx, `
			UPDATE alerts
			SET status = 'RESOLVED',
			    title = $1,
			    message = $2,
			    current_value = COALESCE($3, current_value),
			    resolved_at = $4,
			    updated_at = NOW()
			WHERE id = $5
		`, req.Title, req.Message, req.CurrentValue, occurred, existing.ID)
		if err != nil {
			return nil, false, err
		}
		resolved, err := r.GetByID(ctx, existing.ID)
		return resolved, true, err
	}

	newID := uuid.New()
	_, err = r.pool.Exec(ctx, `
		INSERT INTO alerts (
			id, alert_type, server_id, cloud_provider_id, fingerprint, status, category, severity,
			target_name, title, message, current_value, threshold_value,
			acknowledged, fired_at, resolved_at, created_at, updated_at
		)
		VALUES ($1, 'SERVER', $2, NULL, $3, 'RESOLVED', $4, $5, $6, $7, $8, $9, $10, FALSE, $11, $11, NOW(), NOW())
	`, newID, req.ServerID, req.Fingerprint, req.Category, req.Severity,
		req.TargetName, req.Title, req.Message, req.CurrentValue, req.ThresholdValue, occurred)
	if err != nil {
		return nil, false, err
	}

	created, err := r.GetByID(ctx, newID)
	if err != nil {
		return nil, false, err
	}
	if created.ServerName == "" {
		created.ServerName = serverName
	}
	return created, false, nil
}

// UpsertFiringCloudAlert obre o actualitza una alerta activa per a un proveïdor cloud.
// Retorna stateTransition=true només en obertura nova o quan la severitat canvia (p. ex. WARNING -> CRITICAL).
func (r *Repository) UpsertFiringCloudAlert(ctx context.Context, req CloudAlertEventRequest) (*Alert, bool, error) {
	existing, err := r.GetFiringCloudByFingerprint(ctx, req.CloudProviderID, req.Fingerprint)
	if err != nil && !errors.Is(err, ErrAlertNotFound) {
		return nil, false, err
	}

	occurred := req.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}

	if existing != nil {
		significantChange := existing.Severity != req.Severity

		_, err := r.pool.Exec(ctx, `
			UPDATE alerts
			SET severity = $1,
			    title = $2,
			    message = $3,
			    current_value = $4,
			    threshold_value = $5,
			    updated_at = NOW()
			WHERE id = $6
		`, req.Severity, req.Title, req.Message, req.CurrentValue, req.ThresholdValue, existing.ID)
		if err != nil {
			return nil, false, err
		}
		updated, err := r.GetByID(ctx, existing.ID)
		return updated, significantChange, err
	}

	newID := uuid.New()
	_, err = r.pool.Exec(ctx, `
		INSERT INTO alerts (
			id, alert_type, server_id, cloud_provider_id, fingerprint, status, category, severity,
			target_name, title, message, current_value, threshold_value,
			acknowledged, fired_at, created_at, updated_at
		)
		VALUES ($1, 'CLOUD_PROVIDER', NULL, $2, $3, 'FIRING', $4, $5, $6, $7, $8, $9, $10, FALSE, $11, NOW(), NOW())
	`, newID, req.CloudProviderID, req.Fingerprint, req.Category, req.Severity,
		req.TargetName, req.Title, req.Message, req.CurrentValue, req.ThresholdValue, occurred)
	if err != nil {
		return nil, false, err
	}

	created, err := r.GetByID(ctx, newID)
	if err != nil {
		return nil, false, err
	}
	if created.CloudProviderName == "" {
		created.CloudProviderName = req.CloudProviderName
	}
	return created, true, nil
}

// ResolveCloudAlert resol una alerta activa d'un proveïdor cloud.
// Si no n'hi ha cap de FIRING amb aquest fingerprint, NO inserta cap fila falsa i retorna (nil, false, nil).
func (r *Repository) ResolveCloudAlert(ctx context.Context, req CloudAlertEventRequest) (*Alert, bool, error) {
	existing, err := r.GetFiringCloudByFingerprint(ctx, req.CloudProviderID, req.Fingerprint)
	if err != nil {
		if errors.Is(err, ErrAlertNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if existing == nil {
		return nil, false, nil
	}

	occurred := req.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE alerts
		SET status = 'RESOLVED',
		    title = $1,
		    message = $2,
		    current_value = COALESCE($3, current_value),
		    resolved_at = $4,
		    updated_at = NOW()
		WHERE id = $5
	`, req.Title, req.Message, req.CurrentValue, occurred, existing.ID)
	if err != nil {
		return nil, false, err
	}
	resolved, err := r.GetByID(ctx, existing.ID)
	return resolved, true, err
}

func (r *Repository) List(ctx context.Context, filter AlertFilter) ([]Alert, int, error) {
	if len(filter.ServerIDs) == 0 && len(filter.CloudProviderIDs) == 0 {
		return []Alert{}, 0, nil
	}

	serverIDs := filter.ServerIDs
	if serverIDs == nil {
		serverIDs = []uuid.UUID{}
	}
	cloudIDs := filter.CloudProviderIDs
	if cloudIDs == nil {
		cloudIDs = []uuid.UUID{}
	}

	var activeFiringCount int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM alerts
		WHERE status = 'FIRING'
		  AND (
			(alert_type = 'SERVER' AND server_id = ANY($1))
			OR (alert_type = 'CLOUD_PROVIDER' AND cloud_provider_id = ANY($2))
		  )
	`, serverIDs, cloudIDs).Scan(&activeFiringCount)
	if err != nil {
		return nil, 0, err
	}

	query := selectAlertColumns + `
		WHERE (
			(a.alert_type = 'SERVER' AND a.server_id = ANY($1))
			OR (a.alert_type = 'CLOUD_PROVIDER' AND a.cloud_provider_id = ANY($2))
		)
	`
	args := []interface{}{serverIDs, cloudIDs}
	argIdx := 3

	if filter.AlertType != "" {
		query += fmt.Sprintf(" AND a.alert_type = $%d", argIdx)
		args = append(args, filter.AlertType)
		argIdx++
	}
	if filter.ServerID != nil {
		query += fmt.Sprintf(" AND a.server_id = $%d", argIdx)
		args = append(args, *filter.ServerID)
		argIdx++
	}
	if filter.CloudProviderID != nil {
		query += fmt.Sprintf(" AND a.cloud_provider_id = $%d", argIdx)
		args = append(args, *filter.CloudProviderID)
		argIdx++
	}
	if filter.Status != "" {
		query += fmt.Sprintf(" AND a.status = $%d", argIdx)
		args = append(args, filter.Status)
		argIdx++
	}
	if filter.Category != "" {
		query += fmt.Sprintf(" AND a.category = $%d", argIdx)
		args = append(args, filter.Category)
		argIdx++
	}
	if filter.Severity != "" {
		query += fmt.Sprintf(" AND a.severity = $%d", argIdx)
		args = append(args, filter.Severity)
		argIdx++
	}

	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query += fmt.Sprintf(" ORDER BY CASE WHEN a.status = 'FIRING' THEN 0 ELSE 1 END, a.fired_at DESC LIMIT $%d", argIdx)
	args = append(args, limit)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]Alert, 0)
	for rows.Next() {
		var a Alert
		if err := rows.Scan(
			&a.ID, &a.AlertType, &a.ServerID, &a.ServerName,
			&a.CloudProviderID, &a.CloudProviderName,
			&a.Fingerprint, &a.Status, &a.Category, &a.Severity, &a.TargetName, &a.Title, &a.Message,
			&a.CurrentValue, &a.ThresholdValue, &a.Acknowledged, &a.AcknowledgedBy,
			&a.AcknowledgedAt, &a.FiredAt, &a.ResolvedAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, a)
	}

	return items, activeFiringCount, rows.Err()
}

func (r *Repository) Acknowledge(ctx context.Context, id uuid.UUID, byEmail string) (*Alert, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE alerts
		SET acknowledged = TRUE,
		    acknowledged_by = $1,
		    acknowledged_at = NOW(),
		    updated_at = NOW()
		WHERE id = $2
	`, byEmail, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrAlertNotFound
	}
	return r.GetByID(ctx, id)
}

func (r *Repository) ManualResolve(ctx context.Context, id uuid.UUID, byEmail string) (*Alert, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE alerts
		SET status = 'RESOLVED',
		    acknowledged = TRUE,
		    acknowledged_by = COALESCE(acknowledged_by, $1),
		    acknowledged_at = COALESCE(acknowledged_at, NOW()),
		    resolved_at = NOW(),
		    updated_at = NOW()
		WHERE id = $2
	`, byEmail, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrAlertNotFound
	}
	return r.GetByID(ctx, id)
}

func (r *Repository) CountFiringByServer(ctx context.Context, serverID uuid.UUID) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM alerts WHERE alert_type = 'SERVER' AND server_id = $1 AND status = 'FIRING'
	`, serverID).Scan(&count)
	return count, err
}

func (r *Repository) PurgeResolvedBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM alerts WHERE status = 'RESOLVED' AND resolved_at < $1
	`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
