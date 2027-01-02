package panel

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/storage"
)

// BackupStorage is the remote storage adapter interface for backups (satisfied by storage.Store).
type BackupStorage = storage.Blobs

func parseDailyHHMM(hhmm string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid daily schedule %q (expected HH:MM)", hhmm)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid daily schedule %q (expected 00:00..23:59)", hhmm)
	}
	return h, m, nil
}

func nextDailyRun(now time.Time, hour, min int) time.Time {
	u := now.UTC()
	next := time.Date(u.Year(), u.Month(), u.Day(), hour, min, 0, 0, time.UTC)
	if !next.After(u) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// CreateTenantBackups creates one isolated backup per configured tenant in that tenant's context.
// When tenancy is disabled, it creates a single backup for the default tenant.
func (p *Panel) CreateTenantBackups(ctx context.Context, kind string) ([]meta.Backup, error) {
	tenants := p.AllTenants(ctx)
	if len(tenants) == 0 {
		bk, err := p.CreateBackup(ctx, kind)
		if err != nil {
			return nil, err
		}
		return []meta.Backup{bk}, nil
	}
	backups := make([]meta.Backup, 0, len(tenants))
	var errs []error
	for _, t := range tenants {
		tctx := p.WithTenant(ctx, t)
		bk, err := p.CreateBackup(tctx, kind)
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", t.ID, err))
			continue
		}
		backups = append(backups, bk)
	}
	return backups, errors.Join(errs...)
}

// StartBackupScheduler starts a daily UTC backup loop at "HH:MM" until ctx is canceled.
// When tenancy is enabled, each configured tenant is backed up independently in its own context.
func (p *Panel) StartBackupScheduler(ctx context.Context, hhmm string) error {
	h, m, err := parseDailyHHMM(hhmm)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.backupSchedule = fmt.Sprintf("%02d:%02d", h, m)
	p.mu.Unlock()

	go func() {
		for {
			next := nextDailyRun(time.Now(), h, m)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				tenants := p.AllTenants(ctx)
				if len(tenants) == 0 {
					start := time.Now()
					bk, err := p.CreateBackup(ctx, "scheduled")
					if err != nil {
						p.RecordScheduledRun("backup", "fail", err.Error(), time.Since(start))
					} else {
						p.RecordScheduledRun("backup", "ok", bk.Name, time.Since(start))
					}
					continue
				}
				for _, t := range tenants {
					start := time.Now()
					bk, err := p.CreateBackup(p.WithTenant(ctx, t), "scheduled")
					if err != nil {
						p.RecordScheduledRun("backup:"+t.ID, "fail", err.Error(), time.Since(start))
					} else {
						p.RecordScheduledRun("backup:"+t.ID, "ok", bk.Name, time.Since(start))
					}
				}
			}
		}
	}()
	return nil
}
