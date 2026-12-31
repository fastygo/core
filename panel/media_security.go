package panel

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

const (
	defaultMaxUploadsPerMin     = 60
	defaultMaxUploadBytesPerDay = int64(500) << 20 // 500 MiB
)

type uploadByteEntry struct {
	at    time.Time
	bytes int64
}

// SetFieldPrivate marks a media field as private so GET /api/uploads/{digest}
// is restricted to users who can read the owning record.
func (p *Panel) SetFieldPrivate(dataset, collection, field string) {
	p.mu.Lock()
	if p.privateFields == nil {
		p.privateFields = map[string]bool{}
	}
	p.privateFields[dataset+"/"+collection+"/"+field] = true
	p.mu.Unlock()
}

func (p *Panel) applyPrivateFields(res schema.Resource) schema.Resource {
	p.mu.Lock()
	pf := p.privateFields
	p.mu.Unlock()
	if len(pf) == 0 {
		return res
	}
	fields := append([]schema.Field(nil), res.Fields...)
	changed := false
	for i := range fields {
		if pf[res.Dataset+"/"+res.Collection+"/"+fields[i].Name] {
			fields[i].Private = true
			changed = true
		}
	}
	if changed {
		res.Fields = fields
	}
	return res
}

func (p *Panel) maxUploadsPerMin() int {
	if p.cfg.MaxUploadsPerMin > 0 {
		return p.cfg.MaxUploadsPerMin
	}
	return defaultMaxUploadsPerMin
}

func (p *Panel) maxUploadBytesPerDay() int64 {
	if p.cfg.MaxUploadBytesPerDay > 0 {
		return p.cfg.MaxUploadBytesPerDay
	}
	return defaultMaxUploadBytesPerDay
}

// checkUploadQuota enforces the per-user 60/min rate limit and 500 MB/day volume limit.
func (p *Panel) checkUploadQuota(user string, size int64) (int, string, string) {
	now := time.Now()
	minCutoff := now.Add(-time.Minute)
	dayCutoff := now.Add(-24 * time.Hour)

	p.uploadMu.Lock()
	defer p.uploadMu.Unlock()
	if p.uploadHits == nil {
		p.uploadHits = map[string][]time.Time{}
	}
	if p.uploadDaily == nil {
		p.uploadDaily = map[string][]uploadByteEntry{}
	}

	hits := p.uploadHits[user]
	keptHits := hits[:0]
	for _, t := range hits {
		if t.After(minCutoff) {
			keptHits = append(keptHits, t)
		}
	}
	p.uploadHits[user] = keptHits
	if len(keptHits) >= p.maxUploadsPerMin() {
		retry := int(math.Ceil(keptHits[0].Add(time.Minute).Sub(now).Seconds()))
		if retry < 1 {
			retry = 1
		}
		return retry, "rate_limited", fmt.Sprintf("Upload rate limit exceeded (%d per minute).", p.maxUploadsPerMin())
	}

	daily := p.uploadDaily[user]
	keptDaily := daily[:0]
	var used int64
	for _, e := range daily {
		if e.at.After(dayCutoff) {
			keptDaily = append(keptDaily, e)
			used += e.bytes
		}
	}
	p.uploadDaily[user] = keptDaily
	if used+size > p.maxUploadBytesPerDay() {
		retry := 3600
		if len(keptDaily) > 0 {
			if s := int(math.Ceil(keptDaily[0].at.Add(24 * time.Hour).Sub(now).Seconds())); s > 0 {
				retry = s
			}
		}
		return retry, "quota_exceeded", fmt.Sprintf("Daily upload volume limit exceeded (%d MB per 24h).", p.maxUploadBytesPerDay()>>20)
	}
	return 0, "", ""
}

func (p *Panel) recordUploadQuota(user string, size int64) {
	now := time.Now()
	p.uploadMu.Lock()
	if p.uploadHits == nil {
		p.uploadHits = map[string][]time.Time{}
	}
	if p.uploadDaily == nil {
		p.uploadDaily = map[string][]uploadByteEntry{}
	}
	p.uploadHits[user] = append(p.uploadHits[user], now)
	p.uploadDaily[user] = append(p.uploadDaily[user], uploadByteEntry{at: now, bytes: size})
	p.uploadMu.Unlock()
}

func fieldReferencesDigest(v any, digest string) bool {
	switch x := v.(type) {
	case string:
		return x == digest
	case []string:
		for _, e := range x {
			if e == digest {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && s == digest {
				return true
			}
		}
	}
	return false
}

// canAccessMedia enforces Private: true on resource media fields.
func (p *Panel) canAccessMedia(ctx context.Context, s meta.Session, digest string) bool {
	if hasRole(s.Role, "admin") {
		return true
	}
	rs, err := p.resources(ctx)
	if err != nil {
		return false
	}
	ownedByPrivate := false
	for _, res := range rs {
		var privFields []string
		for _, f := range res.Fields {
			if f.Private {
				privFields = append(privFields, f.Name)
			}
		}
		if len(privFields) == 0 {
			continue
		}
		recs, err := p.svc.ListRecords(ctx, domain.OfflinePrincipal{}, res.Dataset, res.Collection)
		if err != nil {
			continue
		}
		canRes := p.Can(ctx, s.Role, res.Key(), "read")
		for _, rec := range recs {
			if !recordInTenant(ctx, res, rec.Data) {
				continue
			}
			matched := false
			for _, fn := range privFields {
				if fieldReferencesDigest(rec.Data[fn], digest) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			ownedByPrivate = true
			if canRes && p.canRecord(ctx, s, res, "read", rowOf(rec)) {
				return true
			}
		}
	}
	return !ownedByPrivate
}
