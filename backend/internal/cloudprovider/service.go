package cloudprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"rawcraft-monitor/backend/internal/shared"
	"rawcraft-monitor/backend/internal/user"
)

type Service struct {
	repo        *Repository
	userService *user.Service
	alerts      CloudAlertReporter
	collectors  map[ProviderType]Collector

	locksMu      sync.Mutex
	refreshLocks map[uuid.UUID]*sync.Mutex
}

func NewService(repo *Repository, userService *user.Service, alerts CloudAlertReporter) *Service {
	cfCollector := NewCloudflareCollector("")
	return &Service{
		repo:         repo,
		userService:  userService,
		alerts:       alerts,
		refreshLocks: make(map[uuid.UUID]*sync.Mutex),
		collectors: map[ProviderType]Collector{
			ProviderTypeCloudflare: cfCollector,
		},
	}
}

func (s *Service) lockForProvider(id uuid.UUID) *sync.Mutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	mu, ok := s.refreshLocks[id]
	if !ok {
		mu = &sync.Mutex{}
		s.refreshLocks[id] = mu
	}
	return mu
}

func (s *Service) hydrateProvider(ctx context.Context, p *CloudProvider) {
	if p == nil {
		return
	}
	if p.credentialsEncrypted != "" {
		if plain, err := shared.DecryptString(p.credentialsEncrypted); err == nil {
			var creds CloudflareCredentials
			if err := json.Unmarshal([]byte(plain), &creds); err == nil {
				p.AccountID = creds.AccountID
				p.HasAPIToken = creds.APIToken != ""
			}
		}
	}
	if snap, err := s.repo.GetLatestSnapshot(ctx, p.ID); err == nil {
		p.LatestSnapshot = snap
	}
}

func (s *Service) ListAuthorized(ctx context.Context, userID uuid.UUID, role string) ([]CloudProvider, error) {
	var list []CloudProvider
	var err error
	if user.UserRole(role) == user.RoleAdmin {
		list, err = s.repo.ListAllActive(ctx)
	} else {
		ids, authErr := s.userService.GetAuthorizedCloudProviderIDs(ctx, userID, role)
		if authErr != nil {
			return nil, authErr
		}
		list, err = s.repo.ListByIDs(ctx, ids)
	}
	if err != nil {
		return nil, err
	}

	for i := range list {
		s.hydrateProvider(ctx, &list[i])
	}
	return list, nil
}

func (s *Service) GetAuthorized(ctx context.Context, userID uuid.UUID, role string, providerID uuid.UUID) (*CloudProvider, bool, error) {
	p, err := s.repo.GetByID(ctx, providerID)
	if err != nil {
		return nil, false, err
	}
	allowed, err := s.userService.CanAccessCloudProvider(ctx, userID, role, providerID)
	if err != nil {
		return nil, false, err
	}
	if !allowed {
		return nil, false, nil
	}
	s.hydrateProvider(ctx, p)
	return p, true, nil
}

func (s *Service) ListSnapshotsAuthorized(ctx context.Context, userID uuid.UUID, role string, providerID uuid.UUID, limit int) ([]UsageSnapshot, bool, error) {
	if _, err := s.repo.GetByID(ctx, providerID); err != nil {
		return nil, false, err
	}
	allowed, err := s.userService.CanAccessCloudProvider(ctx, userID, role, providerID)
	if err != nil {
		return nil, false, err
	}
	if !allowed {
		return nil, false, nil
	}
	snaps, err := s.repo.ListSnapshots(ctx, providerID, limit)
	return snaps, true, err
}

func (s *Service) Create(ctx context.Context, req CreateProviderRequest) (*CloudProvider, error) {
	name := strings.TrimSpace(req.Name)
	accountID := strings.TrimSpace(req.AccountID)
	apiToken := strings.TrimSpace(req.APIToken)
	if name == "" || accountID == "" || apiToken == "" {
		return nil, fmt.Errorf("%w: nom, account_id i api_token són obligatoris", ErrInvalidProviderOp)
	}

	provType := req.ProviderType
	if provType == "" {
		provType = ProviderTypeCloudflare
	}
	if _, ok := s.collectors[provType]; !ok {
		return nil, fmt.Errorf("%w: tipus de proveïdor no suportat: %s", ErrInvalidProviderOp, provType)
	}

	interval := req.PollIntervalMinutes
	if interval < 5 {
		interval = 240
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	credsJSON, err := json.Marshal(CloudflareCredentials{
		AccountID: accountID,
		APIToken:  apiToken,
	})
	if err != nil {
		return nil, err
	}
	encrypted, err := shared.EncryptString(string(credsJSON))
	if err != nil {
		return nil, err
	}

	p := &CloudProvider{
		ID:                   uuid.New(),
		Name:                 name,
		ProviderType:         provType,
		Description:          strings.TrimSpace(req.Description),
		Enabled:              enabled,
		PollIntervalMinutes:  interval,
		AccountID:            accountID,
		HasAPIToken:          true,
		CredentialsPreview:   MaskCloudflarePreview(accountID, apiToken),
		Config:               NormalizeConfig(req.Config),
		Status:               StatusUnknown,
		credentialsEncrypted: encrypted,
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}

	// Si està actiu, disparem una primera lectura en segon pla perquè apareguin dades de seguida
	if p.Enabled {
		go func(id uuid.UUID) {
			bgCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if _, err := s.PollProvider(bgCtx, id, TriggerManual); err != nil {
				log.Printf("[cloudprovider] Error en lectura inicial de %s: %v", id, err)
			}
		}(p.ID)
	}

	return p, nil
}

func (s *Service) Update(ctx context.Context, providerID uuid.UUID, req UpdateProviderRequest) (*CloudProvider, error) {
	existing, err := s.repo.GetByID(ctx, providerID)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: el nom és obligatori", ErrInvalidProviderOp)
	}

	var existingCreds CloudflareCredentials
	if existing.credentialsEncrypted != "" {
		if plain, decErr := shared.DecryptString(existing.credentialsEncrypted); decErr == nil {
			_ = json.Unmarshal([]byte(plain), &existingCreds)
		}
	}

	accountID := strings.TrimSpace(req.AccountID)
	if accountID == "" {
		accountID = existingCreds.AccountID
	}
	apiToken := strings.TrimSpace(req.APIToken)
	if apiToken == "" {
		apiToken = existingCreds.APIToken
	}
	if accountID == "" || apiToken == "" {
		return nil, fmt.Errorf("%w: falten account_id o api_token", ErrInvalidProviderOp)
	}

	credsJSON, err := json.Marshal(CloudflareCredentials{
		AccountID: accountID,
		APIToken:  apiToken,
	})
	if err != nil {
		return nil, err
	}
	encrypted, err := shared.EncryptString(string(credsJSON))
	if err != nil {
		return nil, err
	}

	interval := req.PollIntervalMinutes
	if interval < 5 {
		interval = 240
	}

	existing.Name = name
	existing.Description = strings.TrimSpace(req.Description)
	existing.Enabled = req.Enabled
	existing.PollIntervalMinutes = interval
	existing.AccountID = accountID
	existing.HasAPIToken = true
	existing.CredentialsPreview = MaskCloudflarePreview(accountID, apiToken)
	existing.Config = NormalizeConfig(req.Config)
	existing.credentialsEncrypted = encrypted

	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	s.hydrateProvider(ctx, existing)
	return existing, nil
}

func (s *Service) Delete(ctx context.Context, providerID uuid.UUID, confirmed bool) error {
	if !confirmed {
		return fmt.Errorf("%w: cal confirm=true per eliminar", ErrInvalidProviderOp)
	}
	return s.repo.SoftDelete(ctx, providerID)
}

// RefreshAuthorized executa una consulta a demanda si l'usuari té permís sobre el proveïdor.
func (s *Service) RefreshAuthorized(ctx context.Context, userID uuid.UUID, role string, providerID uuid.UUID) (*CloudProvider, bool, error) {
	if _, err := s.repo.GetByID(ctx, providerID); err != nil {
		return nil, false, err
	}
	allowed, err := s.userService.CanAccessCloudProvider(ctx, userID, role, providerID)
	if err != nil {
		return nil, false, err
	}
	if !allowed {
		return nil, false, nil
	}

	updated, err := s.PollProvider(ctx, providerID, TriggerManual)
	if err != nil && updated == nil {
		return nil, true, err
	}
	return updated, true, err
}

// PollProvider desxifra les credencials, consulta l'API del proveïdor, desa l'snapshot i avalua alertes.
func (s *Service) PollProvider(ctx context.Context, providerID uuid.UUID, trigger TriggerSource) (*CloudProvider, error) {
	mu := s.lockForProvider(providerID)
	mu.Lock()
	defer mu.Unlock()

	p, err := s.repo.GetByID(ctx, providerID)
	if err != nil {
		return nil, err
	}

	collector, ok := s.collectors[p.ProviderType]
	if !ok {
		return nil, fmt.Errorf("collector no disponible per a %s", p.ProviderType)
	}

	now := time.Now().UTC()

	rawCredsStr, err := shared.DecryptString(p.credentialsEncrypted)
	if err != nil {
		errMsg := fmt.Sprintf("error desxifrant credencials: %v", err)
		_ = s.repo.UpdateCheckState(ctx, p.ID, StatusError, now, &errMsg)
		p.Status = StatusError
		p.LastCheckedAt = &now
		p.LastError = &errMsg
		s.hydrateProvider(ctx, p)
		return p, errors.New(errMsg)
	}

	payload, collectErr := collector.Collect(ctx, []byte(rawCredsStr), p.Config, now)
	if collectErr != nil && (payload == nil || len(payload.Summaries) == 0) {
		errMsg := collectErr.Error()
		_ = s.repo.UpdateCheckState(ctx, p.ID, StatusError, now, &errMsg)
		p.Status = StatusError
		p.LastCheckedAt = &now
		p.LastError = &errMsg
		s.hydrateProvider(ctx, p)
		return p, collectErr
	}

	snap := &UsageSnapshot{
		ID:              uuid.New(),
		CloudProviderID: p.ID,
		RecordedAt:      now,
		BillingPeriod:   now.Format("2006-01"),
		TriggerSource:   trigger,
		Metrics:         *payload,
	}
	if err := s.repo.InsertSnapshot(ctx, snap); err != nil {
		log.Printf("[cloudprovider] Error desant snapshot de %s: %v", p.Name, err)
	}

	status := EvaluateAndNotify(ctx, p, payload, s.alerts, now)

	var lastErrPtr *string
	if collectErr != nil {
		msg := collectErr.Error()
		lastErrPtr = &msg
	} else {
		// Si un dels sub-serveis té un avís parcial, el mostrem sense bloquejar les mètriques vàlides
		var partial []string
		if payload.R2 != nil && payload.R2.Error != "" {
			partial = append(partial, payload.R2.Error)
		}
		if payload.AIGateway != nil && payload.AIGateway.Error != "" {
			partial = append(partial, payload.AIGateway.Error)
		}
		if len(partial) > 0 {
			msg := strings.Join(partial, " | ")
			lastErrPtr = &msg
		}
	}

	if err := s.repo.UpdateCheckState(ctx, p.ID, status, now, lastErrPtr); err != nil {
		log.Printf("[cloudprovider] Error actualitzant estat de %s: %v", p.Name, err)
	}

	updated, err := s.repo.GetByID(ctx, p.ID)
	if err != nil {
		p.Status = status
		p.LastCheckedAt = &now
		p.LastError = lastErrPtr
		p.LatestSnapshot = snap
		return p, nil
	}
	s.hydrateProvider(ctx, updated)
	return updated, nil
}
