import { apiClient } from '../../api/client';

export type ProviderType = 'CLOUDFLARE';
export type ProviderStatus = 'OK' | 'WARNING' | 'CRITICAL' | 'ERROR' | 'UNKNOWN';
export type TriggerSource = 'STARTUP' | 'SCHEDULED' | 'MANUAL';

export interface CloudflareR2Config {
  enabled: boolean;
  storage_limit_gb: number;
  class_a_limit: number;
  class_b_limit: number;
}

export interface CloudflareAIGatewayConfig {
  enabled: boolean;
  logs_limit: number;
  gateway_ids: string[];
}

export interface AlertThresholdsConfig {
  warning_percent: number;
  critical_percent: number;
}

export interface CloudSMTPConfig {
  enabled: boolean;
  use_global_smtp: boolean;
  host?: string;
  port?: number;
  username?: string;
  password?: string;
  from_email?: string;
  to_emails: string[];
}

export interface ProviderConfig {
  r2: CloudflareR2Config;
  ai_gateway: CloudflareAIGatewayConfig;
  alert_thresholds: AlertThresholdsConfig;
  smtp: CloudSMTPConfig;
}

export interface UsageMetricSummary {
  key: string;
  label: string;
  service: string;
  used: number;
  limit: number;
  unit: string;
  percent: number;
  status: ProviderStatus;
}

export interface R2BucketUsage {
  name: string;
  storage_bytes: number;
  storage_gb: number;
  object_count: number;
  class_a_ops: number;
  class_b_ops: number;
}

export interface R2UsageSnapshot {
  enabled: boolean;
  error?: string;
  total_storage_bytes: number;
  total_storage_gb: number;
  total_objects: number;
  class_a_ops: number;
  class_b_ops: number;
  buckets: R2BucketUsage[];
}

export interface AIGatewayModelUsage {
  gateway: string;
  provider: string;
  model: string;
  requests: number;
  cached_requests: number;
  errored_requests: number;
  tokens_in: number;
  tokens_out: number;
  estimated_cost: number;
}

export interface AIGatewayItemUsage {
  id: string;
  stored_logs: number;
  monthly_requests: number;
  cached_requests: number;
  errored_requests: number;
  tokens_in: number;
  tokens_out: number;
  estimated_cost: number;
}

export interface AIGatewayUsageSnapshot {
  enabled: boolean;
  error?: string;
  total_stored_logs: number;
  total_monthly_requests: number;
  total_cached_requests: number;
  total_errored_requests: number;
  total_tokens_in: number;
  total_tokens_out: number;
  total_estimated_cost: number;
  gateways: AIGatewayItemUsage[];
  models: AIGatewayModelUsage[];
}

export interface UsageMetricsPayload {
  summaries: UsageMetricSummary[];
  r2?: R2UsageSnapshot | null;
  ai_gateway?: AIGatewayUsageSnapshot | null;
}

export interface UsageSnapshot {
  id: string;
  cloud_provider_id: string;
  recorded_at: string;
  billing_period: string;
  trigger_source: TriggerSource;
  metrics: UsageMetricsPayload;
}

export interface CloudProvider {
  id: string;
  name: string;
  provider_type: ProviderType;
  description: string;
  enabled: boolean;
  poll_interval_minutes: number;
  account_id: string;
  has_api_token: boolean;
  credentials_preview: string;
  config: ProviderConfig;
  status: ProviderStatus;
  last_checked_at?: string | null;
  last_error?: string | null;
  latest_snapshot?: UsageSnapshot | null;
  created_at: string;
  updated_at: string;
}

export interface CreateProviderRequest {
  name: string;
  provider_type: ProviderType;
  description?: string;
  enabled?: boolean;
  poll_interval_minutes: number;
  account_id: string;
  api_token: string;
  config: ProviderConfig;
}

export interface UpdateProviderRequest {
  name: string;
  description?: string;
  enabled: boolean;
  poll_interval_minutes: number;
  account_id: string;
  api_token?: string;
  config: ProviderConfig;
}

export const defaultCloudflareConfig = (): ProviderConfig => ({
  r2: {
    enabled: true,
    storage_limit_gb: 10,
    class_a_limit: 1_000_000,
    class_b_limit: 10_000_000,
  },
  ai_gateway: {
    enabled: true,
    logs_limit: 100_000,
    gateway_ids: [],
  },
  alert_thresholds: {
    warning_percent: 80,
    critical_percent: 95,
  },
  smtp: {
    enabled: true,
    use_global_smtp: true,
    to_emails: [],
  },
});

export const cloudApi = {
  async listProviders(): Promise<CloudProvider[]> {
    const { data } = await apiClient.get<CloudProvider[]>('/cloud-providers');
    return data;
  },

  async getProvider(id: string): Promise<CloudProvider> {
    const { data } = await apiClient.get<CloudProvider>(`/cloud-providers/${id}`);
    return data;
  },

  async getSnapshots(id: string, limit = 30): Promise<UsageSnapshot[]> {
    const { data } = await apiClient.get<UsageSnapshot[]>(`/cloud-providers/${id}/snapshots`, {
      params: { limit },
    });
    return data;
  },

  async createProvider(payload: CreateProviderRequest): Promise<CloudProvider> {
    const { data } = await apiClient.post<CloudProvider>('/cloud-providers', payload);
    return data;
  },

  async updateProvider(id: string, payload: UpdateProviderRequest): Promise<CloudProvider> {
    const { data } = await apiClient.put<CloudProvider>(`/cloud-providers/${id}`, payload);
    return data;
  },

  async deleteProvider(id: string, confirm: boolean): Promise<void> {
    await apiClient.delete(`/cloud-providers/${id}`, {
      params: { confirm },
    });
  },

  async refreshProvider(id: string): Promise<CloudProvider> {
    const { data } = await apiClient.post<CloudProvider>(`/cloud-providers/${id}/refresh`);
    return data;
  },
};
