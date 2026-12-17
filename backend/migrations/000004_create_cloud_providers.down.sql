-- 000004_create_cloud_providers.down.sql

DROP INDEX IF EXISTS idx_alerts_cloud_fingerprint_firing;
DROP INDEX IF EXISTS idx_alerts_cloud_status;

DELETE FROM alerts WHERE alert_type = 'CLOUD_PROVIDER' OR server_id IS NULL;

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_target_consistency_check;
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_alert_type_check;
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_category_check;

ALTER TABLE alerts ADD CONSTRAINT alerts_category_check
    CHECK (category IN ('HOST', 'DOCKER', 'HTTP_ENDPOINT', 'POSTGRES', 'HEARTBEAT'));

ALTER TABLE alerts DROP COLUMN IF EXISTS cloud_provider_id;
ALTER TABLE alerts ALTER COLUMN server_id SET NOT NULL;
ALTER TABLE alerts DROP COLUMN IF EXISTS alert_type;

DROP TABLE IF EXISTS user_cloud_providers;
DROP TABLE IF EXISTS cloud_usage_snapshots;
DROP TABLE IF EXISTS cloud_providers;
