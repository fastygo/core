package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fastygo/core/panel"
)

func TestPanelContractAndEndpoint(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	p.AddAction(panel.CustomAction{
		Name:       "archive_contact",
		Label:      "Archive Contact",
		Scope:      "row",
		Dataset:    "sales",
		Collection: "contacts",
		Tone:       "danger",
		Run: func(ctx context.Context, req panel.ActionRequest) (panel.ActionResult, error) {
			return panel.ActionResult{Message: "archived"}, nil
		},
	})
	p.HandleAPI("sales", "POST /api/modules/sales/ping", func(w http.ResponseWriter, r *http.Request, _ panel.Session) {
		w.WriteHeader(http.StatusOK)
	})

	contract, err := p.Contract(context.Background())
	if err != nil {
		t.Fatalf("Contract(): %v", err)
	}
	if contract.Version != 1 {
		t.Fatalf("expected version 1, got %d", contract.Version)
	}
	if len(contract.Resources) == 0 {
		t.Fatalf("expected resources in contract")
	}
	foundAction := false
	for _, a := range contract.Actions {
		if a.Name == "archive_contact" && a.Dataset == "sales" && a.Collection == "contacts" && a.Scope == "row" {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("expected archive_contact action in contract, got %+v", contract.Actions)
	}
	foundModuleRoute := false
	for _, rt := range contract.Routes {
		if rt.OperationID == "post_api_modules_sales_ping" && rt.Module == "sales" {
			foundModuleRoute = true
		}
	}
	if !foundModuleRoute {
		t.Fatalf("expected module route in contract routes")
	}

	raw, err := p.ContractJSON(context.Background())
	if err != nil {
		t.Fatalf("ContractJSON(): %v", err)
	}
	var decoded panel.Contract
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal ContractJSON: %v", err)
	}
	if len(decoded.Resources) != len(contract.Resources) {
		t.Fatalf("resource count mismatch: %d vs %d", len(decoded.Resources), len(contract.Resources))
	}

	rec, body := c.do("GET", "/admin/api/contract", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/api/contract: status %d body=%v", rec.Code, body)
	}
	if body["version"] != float64(1) {
		t.Fatalf("expected version 1 in HTTP response, got %v", body["version"])
	}
}
