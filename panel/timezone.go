package panel

import (
	"context"
	"time"

	"github.com/fastygo/core/meta"
)

// profileTimezone returns the signed-in user's saved timezone, or UTC.
func (p *Panel) profileTimezone(ctx context.Context, s meta.Session) string {
	prof, err := p.meta.GetProfile(ctx, s.Username)
	if err != nil || prof.Timezone == "" {
		return "UTC"
	}
	if _, err := time.LoadLocation(prof.Timezone); err != nil {
		return "UTC"
	}
	return prof.Timezone
}
