package panel

import (
	"context"

	"github.com/fastygo/core/schema"
)

// ErasureHook runs before a trashed record is permanently erased, with the record's stored data.
// An error stops the erasure, so it can be retried.
type ErasureHook func(ctx context.Context, dataset, collection, id string, data map[string]any) error

// AddErasureHook registers a host hook for permanent erasure.
func (p *Panel) AddErasureHook(h ErasureHook) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.erasureHooks = append(p.erasureHooks, h)
}

// AddRestoreHook registers a host hook that runs after a backup is restored.
func (p *Panel) AddRestoreHook(h func(context.Context) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.restoreHooks = append(p.restoreHooks, h)
}

func (p *Panel) runErasureHooks(ctx context.Context, res schema.Resource, id string) error {
	p.mu.Lock()
	hooks := append([]ErasureHook(nil), p.erasureHooks...)
	p.mu.Unlock()
	if len(hooks) == 0 {
		return nil
	}
	item, err := p.meta.TrashItem(ctx, activeTenantID(ctx), res.Dataset, res.Collection, id)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if err := h(ctx, res.Dataset, res.Collection, id, item.Data); err != nil {
			return err
		}
	}
	return nil
}

func (p *Panel) runRestoreHooks(ctx context.Context) error {
	p.mu.Lock()
	hooks := append([]func(context.Context) error{}, p.restoreHooks...)
	p.mu.Unlock()
	for _, h := range hooks {
		if err := h(ctx); err != nil {
			return err
		}
	}
	return nil
}
