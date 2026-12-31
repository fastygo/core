package panel_test

import (
	"bytes"
	"context"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func TestContractFiltersByRoleAndCapabilities(t *testing.T) {
	c, p, m := setupMeta(t)
	c.login("admin", "admin@123")
	ctx := context.Background()
	run := func(context.Context, panel.ActionRequest) (panel.ActionResult, error) {
		return panel.ActionResult{}, nil
	}
	for _, a := range []panel.CustomAction{
		{Name: "view_contact", Scope: "row", Dataset: "sales", Collection: "contacts", Grant: "read", Run: run},
		{Name: "edit_contact", Scope: "row", Dataset: "sales", Collection: "contacts", Grant: "update", Run: run},
		{Name: "secret_deal", Scope: "header", Dataset: "sales", Collection: "deals", Grant: "read", Run: run},
		{Name: "global_delete", Scope: "header", Grant: "delete", Run: run},
		{Name: "global_read", Scope: "header", Grant: "read", Run: run},
	} {
		p.AddAction(a)
	}

	resourceNames := func(out map[string]any) []string {
		var names []string
		for _, raw := range out["resources"].([]any) {
			r := raw.(map[string]any)
			names = append(names, r["dataset"].(string)+"/"+r["collection"].(string))
		}
		sort.Strings(names)
		return names
	}
	actionNames := func(out map[string]any) []string {
		var names []string
		for _, raw := range out["actions"].([]any) {
			names = append(names, raw.(map[string]any)["name"].(string))
		}
		sort.Strings(names)
		return names
	}

	rec, admin := c.do("GET", "/admin/api/contract", nil)
	if rec.Code != 200 || len(actionNames(admin)) != 5 {
		t.Fatalf("admin contract: %d %s", rec.Code, rec.Body)
	}

	for _, tc := range []struct {
		role      string
		grants    map[string][]string
		resources []string
		actions   []string
	}{
		{"contacts_reader", map[string][]string{"sales/contacts": {"read"}}, []string{"sales/contacts"}, []string{"global_read", "view_contact"}},
		{"contacts_editor", map[string][]string{"sales/contacts": {"read", "update"}}, []string{"sales/contacts"}, []string{"edit_contact", "global_read", "view_contact"}},
		{"no_access", map[string][]string{}, nil, nil},
	} {
		t.Run(tc.role, func(t *testing.T) {
			if err := m.PutRole(ctx, meta.Role{Name: tc.role, Label: tc.role, Grants: tc.grants}); err != nil {
				t.Fatal(err)
			}
			if err := m.PutUser(ctx, "admin", "Admin", tc.role); err != nil {
				t.Fatal(err)
			}
			mr, metadata := c.do("GET", "/admin/api/meta", nil)
			cr, contract := c.do("GET", "/admin/api/contract", nil)
			if mr.Code != 200 || cr.Code != 200 {
				t.Fatalf("meta %d, contract %d: %s", mr.Code, cr.Code, cr.Body)
			}
			if !reflect.DeepEqual(resourceNames(contract), resourceNames(metadata)) {
				t.Fatalf("contract resources %v differ from meta %v", resourceNames(contract), resourceNames(metadata))
			}
			if !reflect.DeepEqual(resourceNames(contract), tc.resources) {
				t.Fatalf("resources = %v, want %v", resourceNames(contract), tc.resources)
			}
			if !reflect.DeepEqual(actionNames(contract), tc.actions) {
				t.Fatalf("actions = %v, want %v", actionNames(contract), tc.actions)
			}
			for _, raw := range contract["resources"].([]any) {
				res := raw.(map[string]any)
				if nested, ok := res["actions"].([]any); ok {
					for _, a := range nested {
						name := a.(map[string]any)["name"].(string)
						found := false
						for _, want := range tc.actions {
							found = found || want == name
						}
						if !found {
							t.Errorf("nested action %s is not permitted", name)
						}
					}
				}
			}
			for _, raw := range contract["routes"].([]any) {
				path := raw.(map[string]any)["path"].(string)
				if strings.HasPrefix(path, "/admin/api/roles") || strings.Contains(path, "/api/plugins/backups") {
					t.Errorf("unauthorized route exposed: %s", path)
				}
			}
		})
	}
}

func TestContractReturnsGenericError(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	var logs bytes.Buffer
	panel.SetTestLogger(p, slog.New(slog.NewTextHandler(&logs, nil)))
	panel.BreakTestData(t, p)

	_, err := p.Contract(context.Background())
	if err == nil {
		t.Fatal("expected the broken data store to fail")
	}
	rec, out := c.do("GET", "/admin/api/contract", nil)
	if rec.Code != 500 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	e, _ := out["error"].(map[string]any)
	if e["code"] != "internal" || e["message"] != "Something went wrong." {
		t.Fatalf("expected generic error, got %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), err.Error()) {
		t.Fatalf("response leaks internal error: %s", rec.Body)
	}
	if !strings.Contains(logs.String(), "build panel contract") {
		t.Fatalf("internal error was not logged: %s", logs.String())
	}
}
