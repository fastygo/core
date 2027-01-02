package appkit

import (
	"context"

	"go.laravel.com/console"
)

type resetSessionsCmd struct {
	cfg Config
}

func (c *resetSessionsCmd) Name() string { return c.cfg.appName() + ":auth:reset-sessions" }
func (*resetSessionsCmd) Description() string {
	return "Delete login sessions and clear remember-me tokens so restored logins cannot be reused"
}

func (c *resetSessionsCmd) Run(ctx context.Context, out *console.Console) error {
	if err := scrubAuthSessionsDSN(ctx, c.cfg.authDSN()); err != nil {
		return err
	}
	out.Success("Sessions and remember-me tokens were cleared.")
	return nil
}
