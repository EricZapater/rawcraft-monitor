package cloudprovider

import (
	"context"
	"log"
	"time"
)

// StartWorker arrenca dues rutines en segon pla:
// 1. Consulta inicial (`STARTUP`) al cap de 5 segons d'iniciar el contenidor.
// 2. Planificador cada minut que comprova quins proveïdors han superat el seu `poll_interval_minutes` (per defecte 240m = 4h).
func (s *Service) StartWorker(ctx context.Context) {
	// 1. Lectura inicial en arrencar el contenidor
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}

		providers, err := s.repo.ListAllEnabled(ctx)
		if err != nil {
			log.Printf("[cloud-worker] Error llistant proveïdors en arrencada: %v", err)
			return
		}
		for i := range providers {
			p := providers[i]
			pollCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			if _, err := s.PollProvider(pollCtx, p.ID, TriggerStartup); err != nil {
				log.Printf("[cloud-worker] Error en consulta STARTUP de %s: %v", p.Name, err)
			} else {
				log.Printf("[cloud-worker] Consulta STARTUP completada per a %s", p.Name)
			}
			cancel()
		}
	}()

	// 2. Bucle planificador cada minut
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runScheduledPollCycle(ctx)
			}
		}
	}()
}

func (s *Service) runScheduledPollCycle(ctx context.Context) {
	providers, err := s.repo.ListAllEnabled(ctx)
	if err != nil {
		log.Printf("[cloud-worker] Error llistant proveïdors programats: %v", err)
		return
	}

	now := time.Now().UTC()
	for i := range providers {
		p := providers[i]
		intervalMin := p.PollIntervalMinutes
		if intervalMin < 5 {
			intervalMin = 240
		}
		interval := time.Duration(intervalMin) * time.Minute

		due := p.LastCheckedAt == nil || now.Sub(*p.LastCheckedAt) >= interval
		if !due {
			continue
		}

		pollCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		if _, err := s.PollProvider(pollCtx, p.ID, TriggerScheduled); err != nil {
			log.Printf("[cloud-worker] Error en consulta SCHEDULED de %s: %v", p.Name, err)
		} else {
			log.Printf("[cloud-worker] Consulta SCHEDULED completada per a %s", p.Name)
		}
		cancel()
	}
}
