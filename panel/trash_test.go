package panel

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/store/factory"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"modernc.org/sqlite"
)

var (
	deleteHookOnce sync.Once
	deleteHookMu   sync.Mutex
	deleteHook     func() error
)

func TestSoftDeleteFailureBetweenSteps(t *testing.T) {
	if os.Getenv("CORE_TEST_DB") == "postgres" {
		t.Skip("failure injection uses SQLite triggers on the panel.db file")
	}
	cases := []struct {
		name        string
		coreTrigger string
		metaTrigger string
		previous    string
		cancel      bool
		wantError   bool
		wantCore    bool
		wantTrash   bool
	}{
		{name: "success", wantTrash: true},
		{
			name:        "trash write fails",
			metaTrigger: "CREATE TRIGGER fail_trash BEFORE INSERT ON trash BEGIN SELECT RAISE(ABORT, 'trash unavailable'); END",
			wantError:   true, wantCore: true,
		},
		{
			name:        "core delete fails after trash write",
			coreTrigger: "CREATE TRIGGER fail_delete BEFORE DELETE ON fastygo_records BEGIN SELECT RAISE(ABORT, 'delete failed'); END",
			wantError:   true, wantCore: true,
		},
		{
			name:        "previous trash entry survives failed delete",
			coreTrigger: "CREATE TRIGGER fail_delete BEFORE DELETE ON fastygo_records BEGIN SELECT RAISE(ABORT, 'delete failed'); END",
			previous:    "default",
			wantError:   true, wantCore: true, wantTrash: true,
		},
		{
			name:        "other tenant trash entry survives failed delete",
			coreTrigger: "CREATE TRIGGER fail_delete BEFORE DELETE ON fastygo_records BEGIN SELECT RAISE(ABORT, 'delete failed'); END",
			previous:    "other",
			wantError:   true, wantCore: true, wantTrash: true,
		},
		{
			name:   "request canceled between steps",
			cancel: true, wantError: true, wantCore: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deleteHookOnce.Do(func() {
				sqlite.MustRegisterScalarFunction("adminity_test_before_delete", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
					deleteHookMu.Lock()
					defer deleteHookMu.Unlock()
					if deleteHook != nil {
						return int64(1), deleteHook()
					}
					return int64(1), nil
				})
			})
			ctx := context.Background()
			dir := t.TempDir()
			corePath, metaPath := filepath.Join(dir, "core.db"), filepath.Join(dir, "panel.db")
			st, err := factory.Open(ctx, "sqlite://"+corePath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			svc := service.NewCoreService(st, st, st, st, st)
			admin := domain.OfflinePrincipal{}
			if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CreateRecord(ctx, admin, "sales", "contacts", "c1", map[string]any{"name": "Anna"}); err != nil {
				t.Fatal(err)
			}
			m := openMeta(t, metaPath)
			p, h := newInternalTestPanel(t, svc, m, Config{Dev: true, Media: st})
			_ = h
			s := meta.Session{Username: "admin", Role: "admin"}
			res, err := p.Resource(ctx, "sales", "contacts")
			if err != nil {
				t.Fatal(err)
			}
			open := func(path string) *sql.DB {
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				return db
			}
			coreDB, metaDB := open(corePath), open(metaPath)
			if tc.previous != "" {
				err := m.PutTrash(ctx, meta.TrashItem{TenantID: tc.previous, Dataset: "sales", Collection: "contacts", ID: "c1",
					Data: map[string]any{"name": "Previous"}, Version: 1, DeletedAt: time.Now(), DeletedBy: "previous"})
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, x := range []struct {
				db    *sql.DB
				query string
			}{{coreDB, tc.coreTrigger}, {metaDB, tc.metaTrigger}} {
				if x.query != "" {
					if _, err := x.db.Exec(x.query); err != nil {
						t.Fatal(err)
					}
				}
			}

			runCtx := ctx
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			runCtx = c
			deleteHookMu.Lock()
			deleteHook = func() error {
				var count int
				if err := metaDB.QueryRow("SELECT COUNT(*) FROM trash").Scan(&count); err != nil {
					return err
				}
				if count != 1 {
					t.Errorf("trash entries when deleting from core = %d, want 1", count)
				}
				if tc.cancel {
					cancel()
					return context.Canceled
				}
				return nil
			}
			deleteHookMu.Unlock()
			defer func() {
				deleteHookMu.Lock()
				deleteHook = nil
				deleteHookMu.Unlock()
			}()
			if _, err := coreDB.Exec("CREATE TRIGGER observe_delete BEFORE DELETE ON fastygo_records BEGIN SELECT adminity_test_before_delete(); END"); err != nil {
				t.Fatal(err)
			}

			err = p.softDelete(runCtx, s, res, "c1")
			if tc.wantError && err == nil {
				t.Fatal("expected deletion to fail")
			}
			if !tc.wantError && err != nil {
				t.Fatal(err)
			}
			rec, getErr := svc.GetRecord(ctx, admin, "sales", "contacts", "c1")
			if tc.wantCore {
				if getErr != nil || rec.Data["name"] != "Anna" {
					t.Errorf("core record should remain unchanged: %v %v", rec.Data, getErr)
				}
			} else if !errors.Is(getErr, domain.ErrNotFound) {
				t.Errorf("core record should be deleted, got %v", getErr)
			}
			var count int
			if err := metaDB.QueryRow("SELECT COUNT(*) FROM trash").Scan(&count); err != nil {
				t.Fatal(err)
			}
			want := 0
			if tc.wantTrash {
				want = 1
			}
			if count != want {
				t.Fatalf("trash entries = %d, want %d", count, want)
			}
			if tc.wantTrash {
				tenant := meta.DefaultTenant
				if tc.previous != "" {
					tenant = tc.previous
				}
				item, err := m.TrashItem(ctx, tenant, "sales", "contacts", "c1")
				if err != nil {
					t.Fatal(err)
				}
				if tc.previous != "" {
					if item.Data["name"] != "Previous" || item.DeletedBy != "previous" {
						t.Errorf("previous trash entry not restored: %+v", item)
					}
				} else if item.Data["name"] != "Anna" {
					t.Errorf("trash data: %+v", item)
				}
			}
			if !tc.wantError {
				if err := p.restore(ctx, s, res, "c1"); err != nil {
					t.Errorf("restore: %v", err)
				}
			}
			if tc.wantError {
				var activities int
				if err := metaDB.QueryRow("SELECT COUNT(*) FROM activity WHERE action = 'deleted'").Scan(&activities); err != nil {
					t.Fatal(err)
				}
				if activities != 0 {
					t.Errorf("failed deletion logged %d deletion activities", activities)
				}
			}
		})
	}
}
