package worker

import (
	"context"
	"log"
	"os"
	"sync"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/mcms"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/ota"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/pcmanager/pcmanager-server/internal/wechat"
	"gorm.io/gorm"
)

// Scheduler orchestrates periodic background maintenance:
//   - Offline tunnel watchdog
//   - Retention cleanup (audit shots, audit/openapi logs, WeChat activities, 7-day WxMediaCache)
//   - Scheduled GitHub Release Auto-OTA sync
//   - Scheduled MCMS V5 FixedAsset reconciliation
type Scheduler struct {
	db         *gorm.DB
	cfg        *config.Config
	hub        *tunnel.Hub
	otaSvc     *ota.Service
	mcmsSvc    *mcms.SyncService
	mediaCache *wechat.MediaCacheService

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

func NewScheduler(
	db *gorm.DB,
	cfg *config.Config,
	hub *tunnel.Hub,
	otaSvc *ota.Service,
	mcmsSvc *mcms.SyncService,
	mediaCache *wechat.MediaCacheService,
) *Scheduler {
	return &Scheduler{
		db:         db,
		cfg:        cfg,
		hub:        hub,
		otaSvc:     otaSvc,
		mcmsSvc:    mcmsSvc,
		mediaCache: mediaCache,
		stopCh:     make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	// 1. Cleanup & retention worker (every 30 minutes)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.RunCleanup()
			}
		}
	}()

	// 2. Scheduled GitHub Auto-OTA poller (initial delay 15s, checks every minute against configured interval)
	if s.otaSvc != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			var lastRun time.Time
			timer := time.NewTimer(15 * time.Second)
			defer timer.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				case <-timer.C:
					autoCfg := s.otaSvc.GetAutomationConfig()
					interval := time.Duration(autoCfg.SyncIntervalMinutes) * time.Minute
					if interval < 5*time.Minute {
						interval = 30 * time.Minute
					}
					if autoCfg.AutoSyncEnabled && (lastRun.IsZero() || time.Since(lastRun) >= interval) {
						ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
						res, err := s.otaSvc.SyncFromGitHubAuto(ctx, "auto-ota", s.cfg.Server.ExternalURL)
						cancel()
						lastRun = time.Now()
						if err != nil {
							log.Printf("[worker/ota] scheduled GitHub sync failed: %v", err)
						} else if res != nil && len(res.Imported) > 0 {
							log.Printf("[worker/ota] %s", res.Message)
						}
					}
					timer.Reset(time.Minute)
				}
			}
		}()
	}

	// 3. Scheduled MCMS V5 FixedAsset sync
	if s.mcmsSvc != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			var lastRun time.Time
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				case <-ticker.C:
					mcmsCfg := s.mcmsSvc.GetConfig()
					if !mcmsCfg.Enabled || mcmsCfg.BaseURL == "" {
						continue
					}
					interval := time.Duration(mcmsCfg.SyncIntervalMinutes) * time.Minute
					if interval < 5*time.Minute {
						interval = 30 * time.Minute
					}
					if lastRun.IsZero() || time.Since(lastRun) >= interval {
						ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
						entry, err := s.mcmsSvc.SyncNow(ctx, "scheduled")
						cancel()
						lastRun = time.Now()
						if err != nil {
							log.Printf("[worker/mcms] scheduled sync failed: %v", err)
						} else if entry != nil {
							log.Printf("[worker/mcms] %s", entry.Summary)
						}
					}
				}
			}
		}()
	}
}

func (s *Scheduler) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	s.wg.Wait()
}

// RunCleanup executes retention purges across media cache, audit shots, audit logs, openapi logs, and activities.
func (s *Scheduler) RunCleanup() {
	now := time.Now().UTC()

	if s.mediaCache != nil {
		if n, err := s.mediaCache.CleanupExpired(); err == nil && n > 0 {
			log.Printf("[worker/cleanup] removed %d expired WeChat media cache entries", n)
		}
	}

	// Purge expired audit shots (files + DB rows)
	shotDays := 30
	if s.cfg != nil && s.cfg.Retention.AuditShotDays > 0 {
		shotDays = s.cfg.Retention.AuditShotDays
	}
	var oldShots []model.AuditShot
	s.db.Where("created_at < ?", now.AddDate(0, 0, -shotDays)).Find(&oldShots)
	if len(oldShots) > 0 {
		ids := make([]uint, 0, len(oldShots))
		for _, sh := range oldShots {
			ids = append(ids, sh.ID)
			if sh.FilePath != "" {
				_ = os.Remove(sh.FilePath)
			}
		}
		_ = s.db.Where("id IN ?", ids).Delete(&model.AuditShot{}).Error
	}

	auditLogDays := 90
	if s.cfg != nil && s.cfg.Retention.AuditLogDays > 0 {
		auditLogDays = s.cfg.Retention.AuditLogDays
	}
	_ = s.db.Where("created_at < ?", now.AddDate(0, 0, -auditLogDays)).Delete(&model.AuditLog{}).Error

	openApiDays := 30
	if s.cfg != nil && s.cfg.Retention.OpenApiLogDays > 0 {
		openApiDays = s.cfg.Retention.OpenApiLogDays
	}
	_ = s.db.Where("created_at < ?", now.AddDate(0, 0, -openApiDays)).Delete(&model.OpenApiLog{}).Error

	actDays := 30
	if s.cfg != nil && s.cfg.Retention.ActivityDays > 0 {
		actDays = s.cfg.Retention.ActivityDays
	}
	_ = s.db.Where("created_at < ?", now.AddDate(0, 0, -actDays)).Delete(&model.WxActivity{}).Error
}
