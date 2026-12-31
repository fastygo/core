package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/fastygo/core/panel"
	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"
)

func TestStrictCollectionFormsAndValidation(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	model := json.RawMessage(`{"version":3,"name":"strict","collections":[
 {"name":"tags","idStrategy":"ulid","fields":[{"name":"title","type":"string","required":true}]},
 {"name":"items","idStrategy":"ulid","fields":[
  {"name":"title","type":"string","required":true},
  {"name":"status","type":"string","default":"draft"},
  {"name":"note","type":"string","default":""},
  {"name":"comment","type":"string","nullable":true},
  {"name":"price","type":"decimal","default":"0.00"},
  {"name":"meeting","type":"datetime","nullable":true},
  {"name":"publishedAt","type":"timestamp","nullable":true},
  {"name":"reference","type":"ulid","nullable":true},
  {"name":"tags","type":"manyToMany","target":"tags"}
 ]}]}`)
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "strict", Name: "strict", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	tag := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	id := "01ARZ3NDEKTSV4RRFFQ69G5FB0"
	if _, err := svc.CreateRecord(ctx, admin, "strict", "tags", tag, map[string]any{"title": "Tag"}); err != nil {
		t.Fatal(err)
	}
	c, _, _ := newTestPanel(t, svc, openMeta(t, ":memory:"), panel.Config{Dev: true, Media: st})
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	base := "/admin/api/resources/strict/items/records"
	rec, _ := c.do("POST", base, map[string]any{"id": id, "data": map[string]any{
		"title": "Item", "status": "", "note": "", "comment": "", "price": "12.50", "meeting": "2026-12-01T22:30", "publishedAt": "", "reference": "", "tags": []any{},
	}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create form: %d %s", rec.Code, rec.Body)
	}
	stored, err := svc.GetRecord(ctx, admin, "strict", "items", id)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"status": "draft", "note": "", "price": "12.50", "meeting": "2026-12-01T22:30", "comment": nil} {
		if got, ok := stored.Data[k]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v (present %v), want %#v", k, got, ok, want)
		}
	}
	patch := func(data map[string]any) (int, string) {
		cur, err := svc.GetRecord(ctx, admin, "strict", "items", id)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := c.do("PATCH", base+"/"+id, map[string]any{"version": cur.Version, "data": data})
		return w.Code, w.Body.String()
	}
	if code, body := patch(map[string]any{"tags": []any{tag}, "price": "13.25"}); code != 200 {
		t.Fatalf("patch relation: %d %s", code, body)
	}
	if code, body := patch(map[string]any{"title": "Edited", "status": "draft", "note": "", "comment": "", "price": "13.25", "meeting": "", "publishedAt": "", "reference": "", "tags": []any{}}); code != 200 {
		t.Fatalf("patch form: %d %s", code, body)
	}
	stored, err = svc.GetRecord(ctx, admin, "strict", "items", id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Data["note"] != "" || stored.Data["meeting"] != nil {
		t.Errorf("cleared values: %#v", stored.Data)
	}
	if list, ok := stored.Data["tags"].([]any); !ok || len(list) != 0 {
		t.Errorf("tags not cleared: %#v", stored.Data["tags"])
	}
	for name, data := range map[string]map[string]any{
		"null required":       {"title": nil},
		"null nonnullable":    {"note": nil},
		"invalid ulid":        {"reference": "not-a-ulid"},
		"invalid datetime":    {"meeting": "2026-12-01T22:30:00Z"},
		"invalid timestamp":   {"publishedAt": "2026-12-01"},
		"duplicate relations": {"tags": []any{tag, tag}},
	} {
		if code, body := patch(data); code < 400 || code >= 500 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	for _, data := range []map[string]any{
		{"status": "draft"},
		{"title": nil},
		{"title": "x", "tags": []any{tag, tag}},
	} {
		w, _ := c.do("POST", base, map[string]any{"id": "01ARZ3NDEKTSV4RRFFQ69G5FB1", "data": data})
		if w.Code < 400 || w.Code >= 500 {
			t.Errorf("invalid create %v: %d %s", data, w.Code, w.Body)
		}
	}
}
