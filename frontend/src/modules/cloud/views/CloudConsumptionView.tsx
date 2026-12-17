import React, { useEffect, useState } from 'react';
import {
  Box,
  Typography,
  Paper,
  Button,
  Chip,
  Alert,
  CircularProgress,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogActions,
  Switch,
  FormControlLabel,
  Tabs,
  Tab,
} from '@mui/material';
import { useCloudStore } from '../store';
import {
  cloudApi,
  defaultCloudflareConfig,
  type CloudProvider,
  type ProviderConfig,
  type ProviderStatus,
  type TriggerSource,
  type UsageSnapshot,
} from '../api';
import { useUsersStore } from '../../users/store';

function statusBadgeStyle(status: ProviderStatus) {
  switch (status) {
    case 'OK':
      return { bgcolor: '#dcfce7', color: '#166534', label: 'OK' };
    case 'WARNING':
      return { bgcolor: '#fef3c7', color: '#92400e', label: 'WARNING (≥80%)' };
    case 'CRITICAL':
      return { bgcolor: '#fee2e2', color: '#991b1b', label: 'CRITICAL (≥95%)' };
    case 'ERROR':
      return { bgcolor: '#fee2e2', color: '#991b1b', label: 'ERROR API' };
    default:
      return { bgcolor: '#f1f5f9', color: '#475569', label: 'PENDENT' };
  }
}

function progressColor(percent: number, warn: number, crit: number): string {
  if (percent >= crit) return '#dc2626';
  if (percent >= warn) return '#d97706';
  return '#16a34a';
}

function triggerLabel(trigger?: TriggerSource): string {
  switch (trigger) {
    case 'STARTUP':
      return 'Inici contenidor';
    case 'SCHEDULED':
      return 'Automàtica (4h)';
    case 'MANUAL':
      return 'A demanda';
    default:
      return '—';
  }
}

function formatNumber(n: number): string {
  return new Intl.NumberFormat('ca-ES').format(Math.round(n));
}

function formatBytes(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`;
  if (bytes < 1_000_000) return `${(bytes / 1000).toFixed(1)} KB`;
  if (bytes < 1_000_000_000) return `${(bytes / 1_000_000).toFixed(2)} MB`;
  return `${(bytes / 1_000_000_000).toFixed(3)} GB`;
}

function formatMetricAmount(used: number, limit: number, unit: string): string {
  if (unit === 'GB') {
    return `${used.toFixed(3)} GB / ${limit} GB`;
  }
  return `${formatNumber(used)} / ${formatNumber(limit)} ${unit}`;
}

export const CloudConsumptionView: React.FC = () => {
  const {
    providers,
    loading,
    refreshingIds,
    error,
    fetchProviders,
    createProvider,
    updateProvider,
    deleteProvider,
    refreshProvider,
    clearError,
  } = useCloudStore();
  const { currentUser } = useUsersStore();
  const isAdmin = currentUser?.role === 'ADMIN';

  // Estat de pestanya i històric per cada targeta de proveïdor
  const [expandedDetailIds, setExpandedDetailIds] = useState<Record<string, boolean>>({});
  const [detailTabs, setDetailTabs] = useState<Record<string, number>>({});
  const [snapshotsMap, setSnapshotsMap] = useState<Record<string, UsageSnapshot[]>>({});
  const [loadingSnapshots, setLoadingSnapshots] = useState<Record<string, boolean>>({});

  // Modal Crear / Editar proveïdor (ADMIN)
  const [modalOpen, setModalOpen] = useState(false);
  const [editingProvider, setEditingProvider] = useState<CloudProvider | null>(null);
  const [formName, setFormName] = useState('');
  const [formDesc, setFormDesc] = useState('');
  const [formEnabled, setFormEnabled] = useState(true);
  const [formIntervalMin, setFormIntervalMin] = useState(240);
  const [formAccountId, setFormAccountId] = useState('');
  const [formApiToken, setFormApiToken] = useState('');
  const [formConfig, setFormConfig] = useState<ProviderConfig>(defaultCloudflareConfig());
  const [formGatewaysText, setFormGatewaysText] = useState('');
  const [formEmailsText, setFormEmailsText] = useState('');
  const [formSubmitting, setFormSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  // Confirmació eliminació
  const [deleteTarget, setDeleteTarget] = useState<CloudProvider | null>(null);
  const [deleteSubmitting, setDeleteSubmitting] = useState(false);

  useEffect(() => {
    void fetchProviders();
    const timer = window.setInterval(() => {
      void fetchProviders();
    }, 60000);
    return () => window.clearInterval(timer);
  }, [fetchProviders]);

  const loadSnapshots = async (providerId: string) => {
    setLoadingSnapshots((prev) => ({ ...prev, [providerId]: true }));
    try {
      const list = await cloudApi.getSnapshots(providerId, 30);
      setSnapshotsMap((prev) => ({ ...prev, [providerId]: list }));
    } catch {
      // ignore silently
    } finally {
      setLoadingSnapshots((prev) => ({ ...prev, [providerId]: false }));
    }
  };

  const handleToggleDetails = (providerId: string) => {
    const nextOpen = !expandedDetailIds[providerId];
    setExpandedDetailIds((prev) => ({ ...prev, [providerId]: nextOpen }));
    if (nextOpen && !snapshotsMap[providerId]) {
      void loadSnapshots(providerId);
    }
  };

  const handleRefresh = async (providerId: string) => {
    try {
      await refreshProvider(providerId);
      if (expandedDetailIds[providerId]) {
        void loadSnapshots(providerId);
      }
    } catch {
      // error surfaced via store
    }
  };

  const handleOpenCreate = () => {
    setFormError(null);
    setEditingProvider(null);
    setFormName('Cloudflare Principal');
    setFormDesc('Compte Cloudflare amb R2 i AI Gateway (Free Tier)');
    setFormEnabled(true);
    setFormIntervalMin(240);
    setFormAccountId('');
    setFormApiToken('');
    const def = defaultCloudflareConfig();
    setFormConfig(def);
    setFormGatewaysText('');
    setFormEmailsText('');
    setModalOpen(true);
  };

  const handleOpenEdit = (p: CloudProvider) => {
    setFormError(null);
    setEditingProvider(p);
    setFormName(p.name);
    setFormDesc(p.description || '');
    setFormEnabled(p.enabled);
    setFormIntervalMin(p.poll_interval_minutes || 240);
    setFormAccountId(p.account_id || '');
    setFormApiToken('');
    setFormConfig(p.config);
    setFormGatewaysText((p.config.ai_gateway.gateway_ids || []).join(', '));
    setFormEmailsText((p.config.smtp.to_emails || []).join(', '));
    setModalOpen(true);
  };

  const handleSaveProvider = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setFormError(null);

    if (!formName.trim() || !formAccountId.trim()) {
      setFormError('El nom i l’Account ID de Cloudflare són obligatoris.');
      return;
    }
    if (!editingProvider && !formApiToken.trim()) {
      setFormError('Cal indicar un API Token per a un nou proveïdor.');
      return;
    }

    const gatewayIds = formGatewaysText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const toEmails = formEmailsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    const nextConfig: ProviderConfig = {
      ...formConfig,
      ai_gateway: {
        ...formConfig.ai_gateway,
        gateway_ids: gatewayIds,
      },
      smtp: {
        ...formConfig.smtp,
        to_emails: toEmails,
      },
    };

    setFormSubmitting(true);
    try {
      if (editingProvider) {
        await updateProvider(editingProvider.id, {
          name: formName.trim(),
          description: formDesc.trim(),
          enabled: formEnabled,
          poll_interval_minutes: Math.max(5, Number(formIntervalMin) || 240),
          account_id: formAccountId.trim(),
          ...(formApiToken.trim() ? { api_token: formApiToken.trim() } : {}),
          config: nextConfig,
        });
      } else {
        await createProvider({
          name: formName.trim(),
          provider_type: 'CLOUDFLARE',
          description: formDesc.trim(),
          enabled: formEnabled,
          poll_interval_minutes: Math.max(5, Number(formIntervalMin) || 240),
          account_id: formAccountId.trim(),
          api_token: formApiToken.trim(),
          config: nextConfig,
        });
        // Després de crear, refresquem llistat al cap de 2 segons per recollir la lectura inicial
        window.setTimeout(() => {
          void fetchProviders();
        }, 2500);
      }
      setModalOpen(false);
    } catch (err: unknown) {
      setFormError(err instanceof Error ? err.message : 'Error desant la configuració.');
    } finally {
      setFormSubmitting(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleteSubmitting(true);
    try {
      await deleteProvider(deleteTarget.id, true);
      setDeleteTarget(null);
    } catch {
      // error via store
    } finally {
      setDeleteSubmitting(false);
    }
  };

  if (loading && providers.length === 0) {
    return (
      <Box sx={{ py: 8, textAlign: 'center' }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Box>
      {/* Capçalera */}
      <Box
        sx={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          mb: 3,
          flexWrap: 'wrap',
          gap: 2,
        }}
      >
        <Box>
          <Typography component="h1" sx={{ fontSize: 22, fontWeight: 700, color: '#1e293b' }}>
            Consums Cloud
          </Typography>
          <Typography sx={{ fontSize: 13.5, color: '#64748b', mt: 0.5 }}>
            Seguiment automàtic cada 4 hores, en iniciar el contenidor i a demanda (Cloudflare R2 &amp; AI Gateway). Alerta a 80% (Warning) i 95% (Critical).
          </Typography>
        </Box>
        {isAdmin && (
          <Button
            variant="contained"
            onClick={handleOpenCreate}
            sx={{
              bgcolor: '#1976d2',
              textTransform: 'none',
              fontWeight: 600,
              borderRadius: '8px',
              px: 2.25,
              py: 1,
            }}
          >
            + Afegir Proveïdor Cloud
          </Button>
        )}
      </Box>

      {error && (
        <Alert severity="error" sx={{ mb: 2.5 }} onClose={clearError}>
          {error}
        </Alert>
      )}

      {/* Estat buit */}
      {providers.length === 0 ? (
        <Paper
          elevation={0}
          sx={{
            border: '1px solid #e2e8f0',
            borderRadius: '12px',
            p: '56px 24px',
            textAlign: 'center',
          }}
        >
          <Typography sx={{ fontSize: 18, fontWeight: 700, color: '#1e293b', mb: 1 }}>
            No hi ha cap proveïdor cloud configurat o assignat
          </Typography>
          <Typography sx={{ fontSize: 14, color: '#64748b', mb: 2.5 }}>
            {isAdmin
              ? 'Afegeix el teu compte de Cloudflare per vigilar el consum mensual de R2 Storage i AI Gateway respecte als límits del Free Tier.'
              : 'Contacta amb un administrador perquè et doni permís d’accés als proveïdors cloud.'}
          </Typography>
          {isAdmin && (
            <Button
              variant="contained"
              onClick={handleOpenCreate}
              sx={{ textTransform: 'none', bgcolor: '#1976d2' }}
            >
              + Configurar Cloudflare
            </Button>
          )}
        </Paper>
      ) : (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
          {providers.map((p) => {
            const badge = statusBadgeStyle(p.status);
            const snap = p.latest_snapshot;
            const summaries = snap?.metrics?.summaries ?? [];
            const r2 = snap?.metrics?.r2;
            const ai = snap?.metrics?.ai_gateway;
            const isRefreshing = Boolean(refreshingIds[p.id]);
            const isExpanded = Boolean(expandedDetailIds[p.id]);
            const activeTab = detailTabs[p.id] ?? 0;

            return (
              <Paper
                key={p.id}
                elevation={0}
                sx={{
                  border: '1px solid #e2e8f0',
                  borderRadius: '12px',
                  overflow: 'hidden',
                  bgcolor: '#ffffff',
                }}
              >
                {/* Capçalera de targeta de proveïdor */}
                <Box
                  sx={{
                    px: 3,
                    py: 2.25,
                    bgcolor: '#f8fafc',
                    borderBottom: '1px solid #e2e8f0',
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 2,
                  }}
                >
                  <Box>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25, flexWrap: 'wrap' }}>
                      <Chip
                        label={p.provider_type}
                        size="small"
                        sx={{
                          bgcolor: '#fff7ed',
                          color: '#c2410c',
                          border: '1px solid #fed7aa',
                          fontWeight: 700,
                          fontSize: 11,
                        }}
                      />
                      <Typography sx={{ fontSize: 18, fontWeight: 700, color: '#1e293b' }}>
                        {p.name}
                      </Typography>
                      <Chip
                        label={badge.label}
                        size="small"
                        sx={{
                          bgcolor: badge.bgcolor,
                          color: badge.color,
                          fontWeight: 700,
                          fontSize: 11,
                        }}
                      />
                      {!p.enabled && (
                        <Chip label="DESACTIVAT" size="small" sx={{ bgcolor: '#e2e8f0', color: '#475569', fontSize: 11 }} />
                      )}
                    </Box>
                    <Typography sx={{ fontSize: 12.5, color: '#64748b', mt: 0.75 }}>
                      {p.description ? `${p.description} • ` : ''}
                      <span style={{ fontFamily: '"Roboto Mono", monospace' }}>{p.credentials_preview}</span>
                      {' • '}Interval: cada {Math.round(p.poll_interval_minutes / 60 * 10) / 10}h
                      {p.last_checked_at && (
                        <>
                          {' • '}Última lectura:{' '}
                          <strong>{new Date(p.last_checked_at).toLocaleString('ca-ES')}</strong>
                          {snap?.trigger_source && ` (${triggerLabel(snap.trigger_source)})`}
                        </>
                      )}
                      {snap?.billing_period && ` • Període: ${snap.billing_period}`}
                    </Typography>
                  </Box>

                  <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                    <Button
                      variant="contained"
                      size="small"
                      disabled={isRefreshing}
                      onClick={() => void handleRefresh(p.id)}
                      sx={{
                        textTransform: 'none',
                        bgcolor: '#1976d2',
                        fontWeight: 600,
                      }}
                    >
                      {isRefreshing ? 'Consultant API...' : '↻ Actualitzar ara'}
                    </Button>
                    <Button
                      variant="outlined"
                      size="small"
                      onClick={() => handleToggleDetails(p.id)}
                      sx={{ textTransform: 'none', borderColor: '#cbd5e1', color: '#1e293b' }}
                    >
                      {isExpanded ? 'Amagar detall' : 'Veure detall i històric'}
                    </Button>
                    {isAdmin && (
                      <>
                        <Button
                          variant="outlined"
                          size="small"
                          onClick={() => handleOpenEdit(p)}
                          sx={{ textTransform: 'none', borderColor: '#cbd5e1', color: '#1e293b' }}
                        >
                          Configurar
                        </Button>
                        <Button
                          variant="outlined"
                          size="small"
                          color="error"
                          onClick={() => setDeleteTarget(p)}
                          sx={{ textTransform: 'none' }}
                        >
                          Eliminar
                        </Button>
                      </>
                    )}
                  </Box>
                </Box>

                {/* Cos de la targeta */}
                <Box sx={{ p: 3 }}>
                  {p.last_error && (
                    <Alert severity={p.status === 'ERROR' ? 'error' : 'warning'} sx={{ mb: 2.5 }}>
                      {p.last_error}
                    </Alert>
                  )}

                  {summaries.length === 0 ? (
                    <Box sx={{ py: 3, textAlign: 'center', color: '#64748b', fontSize: 13.5 }}>
                      Encara no s&apos;ha registrat cap lectura per aquest proveïdor. Prem <strong>«Actualitzar ara»</strong> per consultar Cloudflare immediatament.
                    </Box>
                  ) : (
                    <>
                      {/* 4 targetes de progrés vs límits */}
                      <Box
                        sx={{
                          display: 'grid',
                          gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr', lg: 'repeat(4, 1fr)' },
                          gap: 2,
                        }}
                      >
                        {summaries.map((m) => {
                          const barColor = progressColor(
                            m.percent,
                            p.config.alert_thresholds.warning_percent,
                            p.config.alert_thresholds.critical_percent
                          );
                          const clamped = Math.min(100, Math.max(0, m.percent));

                          return (
                            <Box
                              key={m.key}
                              sx={{
                                border: '1px solid #e2e8f0',
                                borderRadius: '10px',
                                p: 2,
                                bgcolor: '#ffffff',
                              }}
                            >
                              <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', mb: 1 }}>
                                <Typography sx={{ fontSize: 12, fontWeight: 700, color: '#475569', textTransform: 'uppercase' }}>
                                  {m.label}
                                </Typography>
                                <Typography
                                  sx={{
                                    fontSize: 13,
                                    fontWeight: 700,
                                    fontFamily: '"Roboto Mono", monospace',
                                    color: barColor,
                                  }}
                                >
                                  {m.percent.toFixed(1)}%
                                </Typography>
                              </Box>

                              <Typography sx={{ fontSize: 15, fontWeight: 700, color: '#1e293b', mb: 1 }}>
                                {formatMetricAmount(m.used, m.limit, m.unit)}
                              </Typography>

                              {/* Barra de progrés amb marcadors 80% i 95% */}
                              <Box
                                sx={{
                                  position: 'relative',
                                  height: 10,
                                  bgcolor: '#e2e8f0',
                                  borderRadius: '999px',
                                  overflow: 'hidden',
                                }}
                              >
                                <Box
                                  sx={{
                                    height: '100%',
                                    width: `${clamped}%`,
                                    bgcolor: barColor,
                                    transition: 'width 0.3s ease',
                                  }}
                                />
                              </Box>
                              <Box sx={{ display: 'flex', justifyContent: 'space-between', mt: 0.75, fontSize: 11, color: '#64748b' }}>
                                <span>Warn: {p.config.alert_thresholds.warning_percent}%</span>
                                <span>Crit: {p.config.alert_thresholds.critical_percent}%</span>
                              </Box>
                            </Box>
                          );
                        })}
                      </Box>

                      {/* Resum addicional d'AI Gateway (peticions, caché, tokens, cost) */}
                      {ai && ai.enabled && (
                        <Box
                          sx={{
                            mt: 2.25,
                            p: 1.75,
                            bgcolor: '#f8fafc',
                            border: '1px solid #e2e8f0',
                            borderRadius: '8px',
                            display: 'flex',
                            flexWrap: 'wrap',
                            gap: 3,
                            fontSize: 13,
                            color: '#334155',
                          }}
                        >
                          <span>
                            <strong>AI Gateway (mes actual):</strong> {formatNumber(ai.total_monthly_requests)} peticions
                          </span>
                          <span>
                            <strong>Caché hit:</strong> {formatNumber(ai.total_cached_requests)}
                            {ai.total_monthly_requests > 0
                              ? ` (${((ai.total_cached_requests / ai.total_monthly_requests) * 100).toFixed(1)}%)`
                              : ''}
                          </span>
                          <span>
                            <strong>Errors:</strong> {formatNumber(ai.total_errored_requests)}
                          </span>
                          <span>
                            <strong>Tokens (In / Out):</strong> {formatNumber(ai.total_tokens_in)} / {formatNumber(ai.total_tokens_out)}
                          </span>
                          <span>
                            <strong>Cost estimat:</strong> ${ai.total_estimated_cost.toFixed(4)}
                          </span>
                        </Box>
                      )}
                    </>
                  )}

                  {/* Secció desplegable: Buckets R2, AI Gateway Models & Històric */}
                  {isExpanded && (
                    <Box sx={{ mt: 3, borderTop: '1px solid #e2e8f0', pt: 2 }}>
                      <Tabs
                        value={activeTab}
                        onChange={(_e, val) => setDetailTabs((prev) => ({ ...prev, [p.id]: val }))}
                        sx={{ mb: 2, borderBottom: '1px solid #e2e8f0' }}
                      >
                        <Tab label={`Buckets R2 (${r2?.buckets?.length ?? 0})`} sx={{ textTransform: 'none', fontWeight: 600 }} />
                        <Tab label={`AI Gateway (${ai?.models?.length ?? 0} models)`} sx={{ textTransform: 'none', fontWeight: 600 }} />
                        <Tab label="Historial de consultes" sx={{ textTransform: 'none', fontWeight: 600 }} />
                      </Tabs>

                      {activeTab === 0 && (
                        <Box sx={{ overflowX: 'auto' }}>
                          {!r2 || r2.buckets.length === 0 ? (
                            <Typography sx={{ fontSize: 13, color: '#64748b', py: 2 }}>
                              No hi ha dades de buckets R2 disponibles.
                            </Typography>
                          ) : (
                            <table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left', fontSize: 13 }}>
                              <thead>
                                <tr style={{ background: '#f8fafc', borderBottom: '1px solid #e2e8f0' }}>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Bucket</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Emmagatzematge</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Objectes</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Ops Class A (Escriptura/Llista)</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Ops Class B (Lectura)</th>
                                </tr>
                              </thead>
                              <tbody>
                                {r2.buckets.map((b) => (
                                  <tr key={b.name} style={{ borderBottom: '1px solid #e2e8f0' }}>
                                    <td style={{ padding: '10px 14px', fontWeight: 600, fontFamily: '"Roboto Mono", monospace' }}>{b.name}</td>
                                    <td style={{ padding: '10px 14px' }}>{formatBytes(b.storage_bytes)}</td>
                                    <td style={{ padding: '10px 14px' }}>{formatNumber(b.object_count)}</td>
                                    <td style={{ padding: '10px 14px' }}>{formatNumber(b.class_a_ops)}</td>
                                    <td style={{ padding: '10px 14px' }}>{formatNumber(b.class_b_ops)}</td>
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          )}
                        </Box>
                      )}

                      {activeTab === 1 && (
                        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                          {ai && ai.gateways.length > 0 && (
                            <Box sx={{ overflowX: 'auto' }}>
                              <Typography sx={{ fontSize: 12.5, fontWeight: 700, color: '#475569', mb: 1 }}>
                                Gateways detectats
                              </Typography>
                              <table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left', fontSize: 13 }}>
                                <thead>
                                  <tr style={{ background: '#f8fafc', borderBottom: '1px solid #e2e8f0' }}>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Gateway</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Logs emmagatzemats</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Peticions mes</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Caché</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Errors</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Cost est.</th>
                                  </tr>
                                </thead>
                                <tbody>
                                  {ai.gateways.map((g) => (
                                    <tr key={g.id} style={{ borderBottom: '1px solid #e2e8f0' }}>
                                      <td style={{ padding: '10px 14px', fontWeight: 600, fontFamily: '"Roboto Mono", monospace' }}>{g.id}</td>
                                      <td style={{ padding: '10px 14px' }}>{formatNumber(g.stored_logs)}</td>
                                      <td style={{ padding: '10px 14px' }}>{formatNumber(g.monthly_requests)}</td>
                                      <td style={{ padding: '10px 14px' }}>{formatNumber(g.cached_requests)}</td>
                                      <td style={{ padding: '10px 14px' }}>{formatNumber(g.errored_requests)}</td>
                                      <td style={{ padding: '10px 14px' }}>${g.estimated_cost.toFixed(4)}</td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </Box>
                          )}

                          {ai && ai.models.length > 0 ? (
                            <Box sx={{ overflowX: 'auto' }}>
                              <Typography sx={{ fontSize: 12.5, fontWeight: 700, color: '#475569', mb: 1 }}>
                                Desglossament per Proveïdor &amp; Model
                              </Typography>
                              <table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left', fontSize: 13 }}>
                                <thead>
                                  <tr style={{ background: '#f8fafc', borderBottom: '1px solid #e2e8f0' }}>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Gateway</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Proveïdor / Model</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Peticions</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Tokens In / Out</th>
                                    <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Cost est.</th>
                                  </tr>
                                </thead>
                                <tbody>
                                  {ai.models.map((m, idx) => (
                                    <tr key={`${m.gateway}-${m.provider}-${m.model}-${idx}`} style={{ borderBottom: '1px solid #e2e8f0' }}>
                                      <td style={{ padding: '10px 14px', fontFamily: '"Roboto Mono", monospace' }}>{m.gateway}</td>
                                      <td style={{ padding: '10px 14px' }}>
                                        <strong>{m.provider}</strong> / {m.model}
                                      </td>
                                      <td style={{ padding: '10px 14px' }}>{formatNumber(m.requests)}</td>
                                      <td style={{ padding: '10px 14px' }}>
                                        {formatNumber(m.tokens_in)} / {formatNumber(m.tokens_out)}
                                      </td>
                                      <td style={{ padding: '10px 14px' }}>${m.estimated_cost.toFixed(4)}</td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </Box>
                          ) : (
                            <Typography sx={{ fontSize: 13, color: '#64748b', py: 1 }}>
                              No hi ha trànsit d&apos;AI Gateway registrat durant aquest mes natural.
                            </Typography>
                          )}
                        </Box>
                      )}

                      {activeTab === 2 && (
                        <Box sx={{ overflowX: 'auto' }}>
                          {loadingSnapshots[p.id] ? (
                            <Box sx={{ py: 3, textAlign: 'center' }}>
                              <CircularProgress size={20} />
                            </Box>
                          ) : (snapshotsMap[p.id] ?? []).length === 0 ? (
                            <Typography sx={{ fontSize: 13, color: '#64748b', py: 2 }}>
                              Encara no hi ha històric de consultes registrat.
                            </Typography>
                          ) : (
                            <table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left', fontSize: 13 }}>
                              <thead>
                                <tr style={{ background: '#f8fafc', borderBottom: '1px solid #e2e8f0' }}>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Data</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>Origen</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>R2 Storage</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>R2 Class A</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>R2 Class B</th>
                                  <th style={{ padding: '10px 14px', fontSize: 11, color: '#64748b', textTransform: 'uppercase' }}>AI Logs</th>
                                </tr>
                              </thead>
                              <tbody>
                                {(snapshotsMap[p.id] ?? []).map((s) => (
                                  <tr key={s.id} style={{ borderBottom: '1px solid #e2e8f0' }}>
                                    <td style={{ padding: '10px 14px', fontFamily: '"Roboto Mono", monospace', fontSize: 12 }}>
                                      {new Date(s.recorded_at).toLocaleString('ca-ES')}
                                    </td>
                                    <td style={{ padding: '10px 14px' }}>{triggerLabel(s.trigger_source)}</td>
                                    <td style={{ padding: '10px 14px' }}>
                                      {s.metrics.r2 ? `${s.metrics.r2.total_storage_gb.toFixed(3)} GB` : '—'}
                                    </td>
                                    <td style={{ padding: '10px 14px' }}>
                                      {s.metrics.r2 ? formatNumber(s.metrics.r2.class_a_ops) : '—'}
                                    </td>
                                    <td style={{ padding: '10px 14px' }}>
                                      {s.metrics.r2 ? formatNumber(s.metrics.r2.class_b_ops) : '—'}
                                    </td>
                                    <td style={{ padding: '10px 14px' }}>
                                      {s.metrics.ai_gateway ? formatNumber(s.metrics.ai_gateway.total_stored_logs) : '—'}
                                    </td>
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          )}
                        </Box>
                      )}
                    </Box>
                  )}
                </Box>
              </Paper>
            );
          })}
        </Box>
      )}

      {/* MODAL CREAR / CONFIGURAR PROVEÏDOR CLOUD */}
      <Dialog open={modalOpen} onClose={() => setModalOpen(false)} maxWidth="md" fullWidth>
        <form onSubmit={handleSaveProvider}>
          <DialogTitle sx={{ fontWeight: 700, fontSize: 18, borderBottom: '1px solid #e2e8f0' }}>
            {editingProvider ? `Configurar proveïdor: ${editingProvider.name}` : 'Nou Proveïdor Cloud (Cloudflare)'}
          </DialogTitle>
          <DialogContent sx={{ pt: '20px !important', display: 'flex', flexDirection: 'column', gap: 2 }}>
            {formError && <Alert severity="error">{formError}</Alert>}

            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 2 }}>
              <Box>
                <label style={{ display: 'block', fontSize: 12.5, fontWeight: 600, marginBottom: 4 }}>
                  Nom del proveïdor
                </label>
                <input
                  type="text"
                  required
                  value={formName}
                  onChange={(e) => setFormName(e.target.value)}
                  style={{ width: '100%', padding: '8px 10px', border: '1px solid #cbd5e1', borderRadius: 6, fontSize: 13 }}
                />
              </Box>
              <Box>
                <label style={{ display: 'block', fontSize: 12.5, fontWeight: 600, marginBottom: 4 }}>
                  Interval automàtic (minuts, 240 = 4h)
                </label>
                <input
                  type="number"
                  min={5}
                  value={formIntervalMin}
                  onChange={(e) => setFormIntervalMin(Number(e.target.value))}
                  style={{ width: '100%', padding: '8px 10px', border: '1px solid #cbd5e1', borderRadius: 6, fontSize: 13 }}
                />
              </Box>
            </Box>

            <Box>
              <label style={{ display: 'block', fontSize: 12.5, fontWeight: 600, marginBottom: 4 }}>
                Descripció (opcional)
              </label>
              <input
                type="text"
                value={formDesc}
                onChange={(e) => setFormDesc(e.target.value)}
                style={{ width: '100%', padding: '8px 10px', border: '1px solid #cbd5e1', borderRadius: 6, fontSize: 13 }}
              />
            </Box>

            {/* Credencials Cloudflare */}
            <Box sx={{ bgcolor: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: '8px', p: 2 }}>
              <Typography sx={{ fontSize: 13, fontWeight: 700, color: '#1e293b', mb: 0.5 }}>
                Credencials de Cloudflare (emmagatzemades xifrades a la BBDD)
              </Typography>
              <Typography sx={{ fontSize: 12, color: '#64748b', mb: 1.5 }}>
                Permisos necessaris del API Token: <code>Account Analytics: Read</code>, <code>Workers R2 Storage: Read</code> i <code>AI Gateway: Read</code>.
              </Typography>
              <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 1.5 }}>
                <Box>
                  <label style={{ display: 'block', fontSize: 12, fontWeight: 600, marginBottom: 4 }}>
                    Account ID
                  </label>
                  <input
                    type="text"
                    required
                    value={formAccountId}
                    onChange={(e) => setFormAccountId(e.target.value)}
                    placeholder="Ex: 8f3a12b..."
                    style={{ width: '100%', padding: '8px 10px', border: '1px solid #cbd5e1', borderRadius: 6, fontSize: 13, fontFamily: '"Roboto Mono", monospace' }}
                  />
                </Box>
                <Box>
                  <label style={{ display: 'block', fontSize: 12, fontWeight: 600, marginBottom: 4 }}>
                    API Token {editingProvider ? '(deixa en blanc per mantenir l’actual)' : ''}
                  </label>
                  <input
                    type="password"
                    required={!editingProvider}
                    value={formApiToken}
                    onChange={(e) => setFormApiToken(e.target.value)}
                    placeholder={editingProvider ? '•••••••• (token existent preservat)' : 'Enganxa el token de Cloudflare'}
                    style={{ width: '100%', padding: '8px 10px', border: '1px solid #cbd5e1', borderRadius: 6, fontSize: 13, fontFamily: '"Roboto Mono", monospace' }}
                  />
                </Box>
              </Box>
            </Box>

            {/* Configuració R2 i AI Gateway */}
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 2 }}>
              <Box sx={{ border: '1px solid #e2e8f0', borderRadius: '8px', p: 2 }}>
                <FormControlLabel
                  control={
                    <Switch
                      checked={formConfig.r2.enabled}
                      onChange={(e) =>
                        setFormConfig((prev) => ({ ...prev, r2: { ...prev.r2, enabled: e.target.checked } }))
                      }
                    />
                  }
                  label={<Typography sx={{ fontWeight: 700, fontSize: 13 }}>R2 Storage (Free Tier)</Typography>}
                />
                <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, mt: 1 }}>
                  <label style={{ fontSize: 11.5, color: '#64748b' }}>
                    Límit Emmagatzematge (GB)
                    <input
                      type="number"
                      step="0.1"
                      value={formConfig.r2.storage_limit_gb}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          r2: { ...prev.r2, storage_limit_gb: Number(e.target.value) },
                        }))
                      }
                      style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                    />
                  </label>
                  <label style={{ fontSize: 11.5, color: '#64748b' }}>
                    Límit Ops Class A / mes
                    <input
                      type="number"
                      value={formConfig.r2.class_a_limit}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          r2: { ...prev.r2, class_a_limit: Number(e.target.value) },
                        }))
                      }
                      style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                    />
                  </label>
                  <label style={{ fontSize: 11.5, color: '#64748b' }}>
                    Límit Ops Class B / mes
                    <input
                      type="number"
                      value={formConfig.r2.class_b_limit}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          r2: { ...prev.r2, class_b_limit: Number(e.target.value) },
                        }))
                      }
                      style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                    />
                  </label>
                </Box>
              </Box>

              <Box sx={{ border: '1px solid #e2e8f0', borderRadius: '8px', p: 2 }}>
                <FormControlLabel
                  control={
                    <Switch
                      checked={formConfig.ai_gateway.enabled}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          ai_gateway: { ...prev.ai_gateway, enabled: e.target.checked },
                        }))
                      }
                    />
                  }
                  label={<Typography sx={{ fontWeight: 700, fontSize: 13 }}>AI Gateway (Free Tier)</Typography>}
                />
                <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, mt: 1 }}>
                  <label style={{ fontSize: 11.5, color: '#64748b' }}>
                    Límit de Logs emmagatzemats
                    <input
                      type="number"
                      value={formConfig.ai_gateway.logs_limit}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          ai_gateway: { ...prev.ai_gateway, logs_limit: Number(e.target.value) },
                        }))
                      }
                      style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                    />
                  </label>
                  <label style={{ fontSize: 11.5, color: '#64748b' }}>
                    Gateways concrets (opcional, separats per coma)
                    <input
                      type="text"
                      value={formGatewaysText}
                      onChange={(e) => setFormGatewaysText(e.target.value)}
                      placeholder="Buit = tots els gateways del compte"
                      style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                    />
                  </label>
                </Box>
              </Box>
            </Box>

            {/* Llindars d'Alerta i SMTP */}
            <Box sx={{ border: '1px solid #e2e8f0', borderRadius: '8px', p: 2 }}>
              <Typography sx={{ fontSize: 13, fontWeight: 700, color: '#1e293b', mb: 1 }}>
                Llindars d&apos;Alerta i Notificacions SMTP
              </Typography>
              <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr 2fr' }, gap: 1.5, alignItems: 'end' }}>
                <label style={{ fontSize: 11.5, color: '#64748b' }}>
                  Llindar WARNING (%)
                  <input
                    type="number"
                    min={1}
                    max={99}
                    value={formConfig.alert_thresholds.warning_percent}
                    onChange={(e) =>
                      setFormConfig((prev) => ({
                        ...prev,
                        alert_thresholds: { ...prev.alert_thresholds, warning_percent: Number(e.target.value) },
                      }))
                    }
                    style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                  />
                </label>
                <label style={{ fontSize: 11.5, color: '#64748b' }}>
                  Llindar CRITICAL (%)
                  <input
                    type="number"
                    min={2}
                    max={100}
                    value={formConfig.alert_thresholds.critical_percent}
                    onChange={(e) =>
                      setFormConfig((prev) => ({
                        ...prev,
                        alert_thresholds: { ...prev.alert_thresholds, critical_percent: Number(e.target.value) },
                      }))
                    }
                    style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                  />
                </label>
                <label style={{ fontSize: 11.5, color: '#64748b' }}>
                  Destinataris correu d&apos;alerta (separats per coma)
                  <input
                    type="text"
                    value={formEmailsText}
                    onChange={(e) => setFormEmailsText(e.target.value)}
                    placeholder="eric@rawcraft.cat, devops@rawcraft.cat"
                    style={{ width: '100%', padding: '6px 8px', border: '1px solid #cbd5e1', borderRadius: 6, marginTop: 2 }}
                  />
                </label>
              </Box>
              <Box sx={{ mt: 1, display: 'flex', gap: 2 }}>
                <FormControlLabel
                  control={
                    <Switch
                      size="small"
                      checked={formEnabled}
                      onChange={(e) => setFormEnabled(e.target.checked)}
                    />
                  }
                  label={<Typography sx={{ fontSize: 12.5 }}>Monitoratge actiu</Typography>}
                />
                <FormControlLabel
                  control={
                    <Switch
                      size="small"
                      checked={formConfig.smtp.enabled}
                      onChange={(e) =>
                        setFormConfig((prev) => ({
                          ...prev,
                          smtp: { ...prev.smtp, enabled: e.target.checked },
                        }))
                      }
                    />
                  }
                  label={<Typography sx={{ fontSize: 12.5 }}>Enviar alertes per SMTP</Typography>}
                />
              </Box>
            </Box>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 1.75, bgcolor: '#f8fafc', borderTop: '1px solid #e2e8f0' }}>
            <Button onClick={() => setModalOpen(false)} sx={{ textTransform: 'none', color: '#1e293b' }}>
              Cancel·lar
            </Button>
            <Button type="submit" variant="contained" disabled={formSubmitting} sx={{ textTransform: 'none', bgcolor: '#1976d2' }}>
              {formSubmitting ? 'Desant...' : 'Desar Proveïdor'}
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* MODAL ELIMINAR PROVEÏDOR */}
      <Dialog open={Boolean(deleteTarget)} onClose={() => setDeleteTarget(null)} maxWidth="xs" fullWidth>
        <DialogTitle sx={{ fontWeight: 700, fontSize: 17, color: '#d32f2f', borderBottom: '1px solid #e2e8f0' }}>
          Eliminar proveïdor cloud
        </DialogTitle>
        <DialogContent sx={{ pt: '20px !important' }}>
          <Typography sx={{ fontSize: 14, color: '#1e293b' }}>
            Vols eliminar <strong>{deleteTarget?.name}</strong>? S&apos;arxivaran les seves lectures i deixaran de generar-se alertes.
          </Typography>
        </DialogContent>
        <DialogActions sx={{ px: 3, py: 1.75, bgcolor: '#f8fafc', borderTop: '1px solid #e2e8f0' }}>
          <Button onClick={() => setDeleteTarget(null)} sx={{ textTransform: 'none', color: '#1e293b' }}>
            Cancel·lar
          </Button>
          <Button
            variant="contained"
            color="error"
            disabled={deleteSubmitting}
            onClick={handleConfirmDelete}
            sx={{ textTransform: 'none' }}
          >
            {deleteSubmitting ? 'Eliminant...' : 'Confirmar eliminació'}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
};
