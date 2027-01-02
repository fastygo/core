package appkit

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"go.laravel.com/console"
)

type makeUserCmd struct {
	cfg      Config
	email    string
	username string
	name     string
	password string
	role     string
	force    bool
}

func (m *makeUserCmd) Name() string { return m.cfg.appName() + ":make-user" }
func (*makeUserCmd) Description() string {
	return "Create or update a user account: --email, --username, --name, --password, --role (ops, admin, editor, viewer or a custom role)"
}

func (m *makeUserCmd) Flags(fs *flag.FlagSet) {
	fs.StringVar(&m.email, "email", "", "email address")
	fs.StringVar(&m.username, "username", "", "username")
	fs.StringVar(&m.name, "name", "", "display name")
	fs.StringVar(&m.password, "password", "", "password (minimum 8 characters)")
	fs.StringVar(&m.role, "role", "admin", "panel role")
	fs.BoolVar(&m.force, "force", false, "allow removing ops from the last platform operator")
}

func (m *makeUserCmd) Run(ctx context.Context, c *console.Console) error {
	email := strings.TrimSpace(m.email)
	username := strings.TrimSpace(m.username)
	name := strings.TrimSpace(m.name)
	password := m.password
	role := strings.TrimSpace(m.role)
	if role == "" {
		role = "admin"
	}
	if email == "" && username == "" {
		var err error
		if email, err = c.Ask(ctx, "Email"); err != nil {
			return err
		}
		email = strings.TrimSpace(email)
	}
	if username == "" {
		if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
			username = local
		} else {
			username = email
		}
	}
	if email == "" {
		if strings.Contains(username, "@") {
			email = username
		} else {
			email = username + "@localhost"
		}
	}
	if name == "" {
		name = username
	}
	if password == "" {
		var err error
		if password, err = c.Secret(ctx, "Password"); err != nil {
			return err
		}
	}
	if len(password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	rt, err := OpenStores(ctx, m.cfg)
	if err != nil {
		return err
	}
	defer rt.Close()
	unlock, err := rt.BeginUserUpsert(ctx, email, username, role, m.force)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := rt.Users.UpsertUser(ctx, email, username, role, password); err != nil {
		return err
	}
	if err := rt.Meta.PutUser(ctx, username, name, role); err != nil {
		return err
	}
	c.Successf("User %s (%s) is ready with the %s role.", username, email, role)
	return nil
}

type installCmd struct {
	cfg      Config
	demo     bool
	email    string
	username string
	name     string
	password string
}

func (i *installCmd) Name() string { return i.cfg.appName() + ":install" }
func (*installCmd) Description() string {
	return "Create the data directory, databases and initial module datasets (pass --demo or ADMINITY_DEMO=1 to seed sample records)"
}

func (i *installCmd) Flags(fs *flag.FlagSet) {
	fs.BoolVar(&i.demo, "demo", false, "seed sample demo records for registered modules")
	fs.StringVar(&i.email, "email", "", "optional first platform operator email address")
	fs.StringVar(&i.username, "username", "", "optional first platform operator username")
	fs.StringVar(&i.name, "name", "", "optional first platform operator display name")
	fs.StringVar(&i.password, "password", "", "optional first platform operator password (minimum 8 characters)")
}

func (i *installCmd) Run(ctx context.Context, c *console.Console) error {
	wantDemo := i.demo || env("ADMINITY_DEMO", "") == "1"
	if err := Install(ctx, i.cfg, wantDemo); err != nil {
		return err
	}
	appName := i.cfg.appName()
	c.Successf("%s is installed in %s.", i.cfg.brand(), i.cfg.dataDir())
	email := strings.TrimSpace(i.email)
	username := strings.TrimSpace(i.username)
	name := strings.TrimSpace(i.name)
	password := i.password
	if email != "" || username != "" || password != "" {
		if username == "" {
			if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
				username = local
			} else {
				username = email
			}
		}
		if email == "" {
			if strings.Contains(username, "@") {
				email = username
			} else {
				email = username + "@localhost"
			}
		}
		if name == "" {
			name = username
		}
		if len(password) < 8 {
			return fmt.Errorf("password must be at least 8 characters")
		}
		role := "ops"
		if tp, err := resolveTenancyProvider(i.cfg); err == nil && tp != nil {
			role = "ops,admin"
		}
		rt, err := OpenStores(ctx, i.cfg)
		if err != nil {
			return err
		}
		defer rt.Close()
		unlock, err := rt.BeginUserUpsert(ctx, email, username, role, false)
		if err != nil {
			return err
		}
		defer unlock()
		if _, err := rt.Users.UpsertUser(ctx, email, username, role, password); err != nil {
			return err
		}
		if err := rt.Meta.PutUser(ctx, username, name, role); err != nil {
			return err
		}
		c.Successf("Initial platform operator %s (%s) created with role %s.", username, email, role)
	} else if !i.cfg.devMode() {
		c.Info(fmt.Sprintf("Create a platform operator with %s:make-user --email <email> --password <password> --role ops to sign in.", appName))
	}
	c.Line(fmt.Sprintf("Start it with %s serve and open %s. For development sign-in, set ADMINITY_ENV=dev.", appName, i.cfg.panelPath()))
	return nil
}

type backupCmd struct {
	cfg Config
}

func (b *backupCmd) Name() string      { return b.cfg.appName() + ":backup" }
func (*backupCmd) Description() string { return "Write a backup of every dataset" }

func (b *backupCmd) Run(ctx context.Context, c *console.Console) error {
	rt, err := Open(ctx, b.cfg)
	if err != nil {
		return err
	}
	defer rt.Close()
	backups, err := rt.Panel.CreateTenantBackups(ctx, "cli")
	if err != nil {
		return err
	}
	for _, bk := range backups {
		c.Successf("Backup written: %s (tenant=%s, %d bytes).", bk.Name, bk.TenantID, bk.Size)
	}
	return nil
}
