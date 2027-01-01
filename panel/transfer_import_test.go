package panel_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func TestCSVImportDuplicateIDDryRunMatchesAtomicWrite(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	_, before := c.do("GET", "/admin/api/resources/sales/contacts/records", nil)
	initialTotal := int(before["total"].(float64))

	csvDup := "id,name\nprobe,John\nprobe,Jane\n"
	rw := uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvDup, map[string]string{"dryRun": "1", "atomic": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("dryRun: %d %s", rw.Code, rw.Body.String())
	}
	var dryOut map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &dryOut)
	if dryOut["dryRun"] != true || dryOut["valid"] != float64(1) || dryOut["failed"] != float64(1) || dryOut["imported"] != float64(0) {
		t.Fatalf("dryRun did not catch duplicate ID: %+v", dryOut)
	}

	rw = uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvDup, map[string]string{"dryRun": "0", "atomic": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("atomic write: %d %s", rw.Code, rw.Body.String())
	}
	var writeOut map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &writeOut)
	if writeOut["atomic"] != true || writeOut["imported"] != float64(0) || writeOut["failed"] != float64(1) {
		t.Fatalf("atomic write mismatch: %+v", writeOut)
	}

	_, after := c.do("GET", "/admin/api/resources/sales/contacts/records", nil)
	if int(after["total"].(float64)) != initialTotal {
		t.Fatalf("expected %d records after failed atomic duplicate-ID import, got %v", initialTotal, after["total"])
	}

	// Existing ID in database is also caught by dryRun and atomic write.
	csvExisting := "id,name\nc1,Duplicate Existing\nnew1,Fresh Contact\n"
	rw = uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvExisting, map[string]string{"dryRun": "1", "atomic": "1"})
	dryOut = map[string]any{}
	_ = json.Unmarshal(rw.Body.Bytes(), &dryOut)
	if dryOut["valid"] != float64(1) || dryOut["failed"] != float64(1) {
		t.Fatalf("dryRun did not catch existing DB ID: %+v", dryOut)
	}
	rw = uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvExisting, map[string]string{"atomic": "1"})
	writeOut = map[string]any{}
	_ = json.Unmarshal(rw.Body.Bytes(), &writeOut)
	if writeOut["imported"] != float64(0) || writeOut["failed"] != float64(1) {
		t.Fatalf("atomic write did not reject existing DB ID: %+v", writeOut)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/new1", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("atomic write leaked record new1: %d", rec.Code)
	}
}

type failOnNthCreateStore struct {
	ports.Store
	failAt int
	calls  int
}

func (f *failOnNthCreateStore) Unwrap() ports.Store { return f.Store }

func (f *failOnNthCreateStore) CreateRecord(ctx context.Context, rec domain.Record) (domain.Record, error) {
	if rec.Collection == "contacts" {
		f.calls++
		if f.calls == f.failAt {
			return domain.Record{}, errors.New("simulated write failure")
		}
	}
	return f.Store.CreateRecord(ctx, rec)
}

func TestCSVImportAtomicRollsBackTransactionOnMidWriteError(t *testing.T) {
	ctx := context.Background()
	base := openCore(t)
	flaky := &failOnNthCreateStore{Store: base, failAt: 2}
	svc := service.NewCoreService(flaky, flaky, flaky, flaky, flaky)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	c, _, _ := newTestPanel(t, svc, m, panel.Config{Dev: true, Media: base})
	c.login("admin", "admin@123")

	csvBody := "id,name\ntx1,First Row\ntx2,Second Row\n"
	rw := uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvBody, map[string]string{"atomic": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("atomic mid-write fail: %d %s", rw.Code, rw.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &out)
	if out["atomic"] != true || out["imported"] != float64(0) || out["failed"] != float64(1) {
		t.Fatalf("unexpected atomic rollback response: %+v", out)
	}

	// First row must have been rolled back by the transaction.
	recs, err := svc.ListRecords(ctx, admin, "sales", "contacts")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 0 {
		t.Fatalf("transaction did not roll back first row: got %d records", len(recs))
	}
	// No activity or notifications should be written for a rolled-back import.
	_, act := c.do("GET", "/admin/api/activity", nil)
	if items, _ := act["activity"].([]any); len(items) != 0 {
		t.Fatalf("activity written for rolled-back import: %v", items)
	}
	_, notes := c.do("GET", "/admin/api/notifications", nil)
	if items, _ := notes["notifications"].([]any); len(items) != 0 {
		t.Fatalf("notifications written for rolled-back import: %v", items)
	}
}
