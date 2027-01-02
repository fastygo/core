package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/fastygo/core/auth"
)

// ThemeDef defines a custom theme contributed by a plugin.
type ThemeDef struct {
	Name   string            `json:"name"`
	Label  string            `json:"label"`
	Tokens map[string]string `json:"tokens,omitempty"`
}

// Banner defines a global UI banner contributed by a plugin.
type Banner struct {
	ID      string `json:"id"`
	Tone    string `json:"tone,omitempty"` // "info", "warn", "danger"
	Message string `json:"message"`
	Href    string `json:"href,omitempty"`
}

// Plugin is a unified extension unit registered via Panel.Use.
// It can contribute migrations, HTTP routes, actions, tabs, dashboards, pages, themes, banners, locales, and settings.
type PanelPlugin struct {
	Name       string
	Label      string
	Icon       string
	SuperOnly  bool
	Handler    http.Handler
	Migrations []func(ctx context.Context) error
	Actions    []CustomAction
	Tabs       map[string][]Tab // "dataset/collection" -> tabs
	Dashboards []Dashboard
	Pages      []CustomPage
	Themes     []ThemeDef
	Banners    []Banner
	Locales    []LocaleDef
	Settings   []SettingDef
}

// Use registers a unified Plugin, running its migrations and wiring all contributed capabilities.
func (p *Panel) Use(ctx context.Context, pl PanelPlugin) error {
	if strings.TrimSpace(pl.Name) == "" {
		return errors.New("plugin name is required")
	}
	for _, mig := range pl.Migrations {
		if mig == nil {
			continue
		}
		if err := mig(ctx); err != nil {
			return fmt.Errorf("plugin %s migration: %w", pl.Name, err)
		}
	}
	if pl.Handler != nil {
		p.RegisterPlugin(ExternalPlugin{
			Name:      pl.Name,
			Label:     pl.Label,
			Icon:      pl.Icon,
			SuperOnly: pl.SuperOnly,
			Handler:   pl.Handler,
		})
	}
	for _, act := range pl.Actions {
		p.AddAction(act)
	}
	for key, tabs := range pl.Tabs {
		parts := strings.SplitN(key, "/", 2)
		if len(parts) == 2 {
			p.AddTabs(parts[0], parts[1], tabs...)
		}
	}
	for _, d := range pl.Dashboards {
		p.AddDashboard(d)
	}
	for _, pg := range pl.Pages {
		p.AddPage(pg)
	}
	for _, loc := range pl.Locales {
		if err := p.AddLocale(loc); err != nil {
			return err
		}
	}
	for _, st := range pl.Settings {
		p.AddSetting(st)
	}
	p.mu.Lock()
	p.themes = append(p.themes, pl.Themes...)
	p.banners = append(p.banners, pl.Banners...)
	p.usedPlugins = append(p.usedPlugins, pl.Name)
	p.mu.Unlock()
	return nil
}

func (p *Panel) accountProvider() auth.AccountProvider {
	if p.cfg.Account != nil {
		return p.cfg.Account
	}
	if p.cfg.Users != nil {
		return auth.NewUsersAccountProvider(p.cfg.Users)
	}
	if p.cfg.Redirect != nil {
		if ap, ok := p.cfg.Redirect.(auth.AccountProvider); ok {
			return ap
		}
	}
	return nil
}
