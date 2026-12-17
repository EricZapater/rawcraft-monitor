-- 000004_create_cloud_providers.up.sql
-- Monitoratge de consums Cloud (Cloudflare R2 & AI Gateway, extensible a altres proveïdors),
-- permisos per usuari i suport d'alertes multi-origen (`SERVER` o `CLOUD_PROVIDER`).

CREATE TABLE IF NOT EXISTS cloud_providers (
    id UUID PRIMARY KEY,
    name VARCHAR(150) NOT NULL,
    provider_type VARCHAR(50) NOT NULL CHECK (provider_type IN ('CLOUDFLARE')),
    description TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    poll_interval_minutes INT NOT NULL DEFAULT 240 CHECK (poll_interval_minutes >= 5),
    credentials_encrypted TEXT NOT NULL DEFAULT '',
    credentials_preview VARCHAR(120) NOT NULL DEFAULT '',
    config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(20) NOT NULL DEFAULT 'UNKNOWN' CHECK (status IN ('OK', 'WARNING', 'CRITICAL', 'ERROR', 'UNKNOWN')),
    last_checked_at TIMESTAMPTZ NULL,
    last_error TEXT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL
);

CREATE INDEX IF NOT EXISTS idx_cloud_providers_active
    ON cloud_providers (created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS cloud_usage_snapshots (
    id UUID PRIMARY KEY,
    cloud_provider_id UUID NOT NULL REFERENCES cloud_providers(id) ON DELETE CASCADE,
    recorded_at TIMESTAMPTZ NOT NULL,
    billing_period VARCHAR(7) NOT NULL,
    trigger_source VARCHAR(20) NOT NULL CHECK (trigger_source IN ('STARTUP', 'SCHEDULED', 'MANUAL')),
    metrics_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cloud_usage_snapshots_provider_recorded
    ON cloud_usage_snapshots (cloud_provider_id, recorded_at DESC);

CREATE TABLE IF NOT EXISTS user_cloud_providers (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    cloud_provider_id UUID NOT NULL REFERENCES cloud_providers(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, cloud_provider_id)
);

CREATE INDEX IF NOT EXISTS idx_user_cloud_providers_provider_id
    ON user_cloud_providers (cloud_provider_id);

-- Generalització de la taula `alerts` per suportar tant servidors com proveïdors cloud
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS alert_type VARCHAR(30) NOT NULL DEFAULT 'SERVER';
ALTER TABLE alerts ALTER COLUMN server_id DROP NOT NULL;
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS cloud_provider_id UUID NULL REFERENCES cloud_providers(id) ON DELETE CASCADE;

DO $$
DECLARE
    constraint_rec RECORD;
BEGIN
    -- Eliminar qualsevol restricció CHECK existent sobre la columna `category` de `alerts`
    FOR constraint_rec IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'alerts'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) ILIKE '%category%'
    LOOP
        EXECUTE format('ALTER TABLE alerts DROP CONSTRAINT IF EXISTS %I', constraint_rec.conname);
    END LOOP;
END $$;

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_category_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_category_check
    CHECK (category IN ('HOST', 'DOCKER', 'HTTP_ENDPOINT', 'POSTGRES', 'HEARTBEAT', 'CLOUD_USAGE'));

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_alert_type_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_alert_type_check
    CHECK (alert_type IN ('SERVER', 'CLOUD_PROVIDER'));

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_target_consistency_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_target_consistency_check
    CHECK (
        (alert_type = 'SERVER' AND server_id IS NOT NULL AND cloud_provider_id IS NULL)
        OR (alert_type = 'CLOUD_PROVIDER' AND cloud_provider_id IS NOT NULL AND server_id IS NULL)
    );

CREATE INDEX IF NOT EXISTS idx_alerts_cloud_status
    ON alerts (cloud_provider_id, status, fired_at DESC)
    WHERE cloud_provider_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_alerts_cloud_fingerprint_firing
    ON alerts (cloud_provider_id, fingerprint)
    WHERE status = 'FIRING' AND cloud_provider_id IS NOT NULL;
