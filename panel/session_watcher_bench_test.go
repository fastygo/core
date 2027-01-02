package panel_test

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fastygo/core/panel"
)

// benchDelay is injected into one route so the watcher gets time to tick while
// the request is in flight, as a slow request would.
var benchDelay atomic.Int64

// mountWatcherBenchPanel mounts the panel behind the production session
// middleware stack, including panel.WithConcurrentSessions.
func mountWatcherBenchPanel(b *testing.B, p *panel.Panel, env *testAuthEnv) http.Handler {
	b.Helper()
	opts := laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Users:   []laravel.UserProvider{laravel.Users[fgauth.User](env.users)},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.App.Key = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			cfg.App.URL = "http://example.com"
			cfg.Database.Default = ""
			cfg.Database.URL = env.dbURL
			cfg.Session.Driver = "database"
			cfg.Session.Table = "sessions"
			cfg.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Web = panel.WithConcurrentSessions(m.Web, cfg.Session.Encrypt)
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{})
		},
		Routes: laravel.Routes{
			Web: func(r *routing.Router, _ *config.Config) {
				panel.Mount(r, p)
				r.Get("/bench/slow", func(req *web.Request) *web.Response {
					time.Sleep(time.Duration(benchDelay.Load()))
					return web.Text("ok")
				})
			},
		},
	}
	app, err := laravel.New(opts)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Close() })
	return app
}

func setupWatcherBench(b *testing.B) *client {
	b.Helper()
	ctx := context.Background()
	st := openCore(b)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(b)}); err != nil {
		b.Fatal(err)
	}
	m := openMeta(b, ":memory:")
	env := openTestAuthEnv(b, true)
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, Users: env.users, Tokens: env.tokens})
	if err := p.SeedRoles(ctx); err != nil {
		b.Fatal(err)
	}
	c := &client{t: b, h: mountWatcherBenchPanel(b, p, env)}
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		b.Fatalf("login: %d", code)
	}
	return c
}

func percentile(ds []time.Duration, q float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	i := int(float64(len(ds)-1) * q)
	return ds[i]
}

// benchRequests runs requests against path and reports p50/p95 latency and the
// peak number of goroutines seen while the benchmark runs.
func benchRequests(b *testing.B, c *client, path string, parallel bool) {
	b.Helper()
	var peak atomic.Int64
	stop := make(chan struct{})
	var sampler sync.WaitGroup
	sampler.Add(1)
	go func() {
		defer sampler.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if n := int64(runtime.NumGoroutine()); n > peak.Load() {
				peak.Store(n)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	var mu sync.Mutex
	var lat []time.Duration
	record := func(d time.Duration) {
		mu.Lock()
		lat = append(lat, d)
		mu.Unlock()
	}
	do := func(cl *client) {
		start := time.Now()
		rec, _ := cl.send("GET", path, nil)
		record(time.Since(start))
		if rec.Code != http.StatusOK {
			b.Errorf("%s: %d", path, rec.Code)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	if parallel {
		b.RunParallel(func(pb *testing.PB) {
			cl := cloneOverlapClient(c)
			for pb.Next() {
				do(cl)
			}
		})
	} else {
		for i := 0; i < b.N; i++ {
			do(c)
		}
	}
	b.StopTimer()
	close(stop)
	sampler.Wait()
	b.ReportMetric(float64(percentile(lat, 0.50).Microseconds())/1000, "p50-ms")
	b.ReportMetric(float64(percentile(lat, 0.95).Microseconds())/1000, "p95-ms")
	b.ReportMetric(float64(peak.Load()), "peak-goroutines")
}

func BenchmarkSessionWatcher(b *testing.B) {
	paths := []struct {
		name  string
		path  string
		delay time.Duration
	}{
		{"dashboard", "/admin/api/dashboard", 0},
		{"slow20ms", "/bench/slow", 20 * time.Millisecond},
	}
	for _, watcher := range []bool{true, false} {
		for _, p := range paths {
			for _, parallel := range []bool{false, true} {
				mode := "serial"
				if parallel {
					mode = "parallel"
				}
				state := "on"
				if !watcher {
					state = "off"
				}
				b.Run(fmt.Sprintf("watcher=%s/%s/%s", state, p.name, mode), func(b *testing.B) {
					panel.SetSessionWatcherDisabled(!watcher)
					defer panel.SetSessionWatcherDisabled(false)
					benchDelay.Store(int64(p.delay))
					c := setupWatcherBench(b)
					benchRequests(b, c, p.path, parallel)
				})
			}
		}
	}
}
