package panel

import (
	"log/slog"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
)

func SetTestLogger(p *Panel, l *slog.Logger) { p.log = l }
func SetTestIdleTimeout(p *Panel, d time.Duration) {
	p.cfg.IdleTimeout = d
	p.authHandlers = p.newAuthHandlers()
}
func SetTestConfirmTTL(p *Panel, d time.Duration) {
	p.cfg.ConfirmTTL = d
	p.authHandlers = p.newAuthHandlers()
}
func ForTestService(p *Panel) *service.CoreService { return p.svc }
func ForTestMeta(p *Panel) *meta.Store             { return p.meta }
func ForTestConfig(p *Panel) Config                { return p.cfg }
func SetTestMeta(p *Panel, m *meta.Store)          { p.meta = m }

func BreakTestData(t *testing.T, p *Panel) {
	st := openCore(t)
	if c, ok := st.(interface{ Close() error }); ok {
		_ = c.Close()
	}
	var broken ports.Store = st
	p.svc = service.NewCoreService(broken, broken, broken, broken, broken)
}
