package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/entity"

	"github.com/fastygo/core/schema"
)

const genericDuplicateMessage = "The record could not be saved because it conflicts with another record."

type recordError struct {
	fields  map[string]string
	message string
}

func (p *Panel) tenantColumn(dataset, collection string) string {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Column == "" {
		return "tenant_id"
	}
	if dataset == p.mediaDataset() && collection == mediaCollection {
		return "tenant"
	}
	return p.cfg.Tenancy.Column
}

func (p *Panel) checkGlobalUniqueness(d domain.Dataset) error {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Column == "" || len(d.EntityModel) == 0 {
		return nil
	}
	var m struct {
		Collections []struct {
			Name   string `json:"name"`
			Fields []struct {
				Name   string `json:"name"`
				Unique bool   `json:"unique"`
			} `json:"fields"`
		} `json:"collections"`
	}
	if err := json.Unmarshal(d.EntityModel, &m); err != nil {
		return nil
	}
	for _, c := range m.Collections {
		media := d.ID == p.mediaDataset() && c.Name == mediaCollection
		if !media && !p.cfg.Tenancy.collectionTenantScoped(d.ID, c.Name) {
			continue
		}
		for _, f := range c.Fields {
			if f.Unique {
				return fmt.Errorf("panel: tenant-scoped collection %s/%s has a global unique constraint on field %q; remove unique: true and use uniqueWith: [%q]",
					d.ID, c.Name, f.Name, p.tenantColumn(d.ID, c.Name))
			}
		}
	}
	return nil
}

// CheckTenantUniqueness reports tenant-scoped collections that declare global unique fields.
// Under column tenancy their uniqueness must be limited to the tenant with uniqueWith.
func (p *Panel) CheckTenantUniqueness(ctx context.Context) error {
	if p.svc == nil || p.cfg.Tenancy == nil || p.cfg.Tenancy.Column == "" {
		return nil
	}
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range ds {
		if err := p.checkGlobalUniqueness(d); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func logicalField(c entity.Collection, name string) string {
	if _, ok := c.FieldByName(name); ok {
		return name
	}
	for _, f := range c.Fields {
		if f.ForeignKey != "" && f.ForeignKey == name {
			return f.Name
		}
	}
	return name
}

func (p *Panel) datasetCollection(ctx context.Context, ds, collection string) (entity.Collection, bool) {
	list, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		return entity.Collection{}, false
	}
	for _, d := range list {
		if d.ID != ds || len(d.EntityModel) == 0 {
			continue
		}
		m, _, err := entity.NewGate().ParseAndValidate(d.EntityModel)
		if err != nil {
			return entity.Collection{}, false
		}
		return m.CollectionByName(collection)
	}
	return entity.Collection{}, false
}

// classifyRecordError maps storage uniqueness and typed-attribute errors to field errors.
// A duplicate names its field only when the unique key includes the tenant column.
func (p *Panel) classifyRecordError(ctx context.Context, ds, collection string, err error) *recordError {
	if err == nil || p.svc == nil {
		return nil
	}
	dup := errors.Is(err, domain.ErrDuplicate)
	if !dup && !errors.Is(err, domain.ErrValidation) {
		return nil
	}
	col, found := p.datasetCollection(ctx, ds, collection)
	if dup {
		generic := &recordError{message: genericDuplicateMessage}
		if !found {
			return generic
		}
		tenant := p.tenantColumn(ds, collection)
		specs := col.UniqueWithIndexes()
		i := 0
		for _, f := range col.Fields {
			if len(f.UniqueWith) == 0 {
				continue
			}
			if i >= len(specs) {
				break
			}
			spec := specs[i]
			i++
			want := fmt.Sprintf("%s: unique index %q on %q", domain.ErrDuplicate.Error(), spec.Name, collection)
			if !strings.Contains(err.Error(), want) {
				continue
			}
			key := append([]string{f.Name}, f.UniqueWith...)
			for j := range key {
				key[j] = logicalField(col, key[j])
			}
			if !slices.Contains(key, tenant) {
				return generic
			}
			field := f.Name
			if field == tenant {
				for _, k := range key {
					if k != tenant {
						field = k
						break
					}
				}
			}
			return &recordError{
				fields:  map[string]string{field: "This value already exists."},
				message: "Check the highlighted fields.",
			}
		}
		return generic
	}
	if !found {
		return nil
	}
	message := strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	if len(col.AttributeSets) == 0 {
		return nil
	}
	holder := col.AttributesField
	field := func(f, text string) *recordError {
		return &recordError{fields: map[string]string{f: text}, message: "Check the highlighted fields."}
	}
	switch {
	case strings.HasPrefix(message, "missing attribute: "):
		return field(holder+"."+strings.TrimPrefix(message, "missing attribute: "), "required")
	case strings.HasPrefix(message, "unknown attribute: "):
		return field(holder, "unknown attribute")
	case message == "expected attribute object":
		return field(holder, message)
	case strings.HasPrefix(message, "unknown attribute set: "), message == "attribute set is required", message == "attribute set selector must be a string":
		if col.AttributeSetField != "" {
			return field(col.AttributeSetField, message)
		}
		return field(holder, message)
	case strings.HasPrefix(message, "invalid enum value "):
		if i := strings.LastIndex(message, " for attribute "); i >= 0 {
			name := strings.Trim(message[i+len(" for attribute "):], `"`)
			for _, set := range col.AttributeSets {
				for _, a := range set.Attributes {
					if a.Name == name {
						return field(holder+"."+name, "option")
					}
				}
			}
		}
	case strings.HasPrefix(message, "attribute "):
		for _, set := range col.AttributeSets {
			for _, a := range set.Attributes {
				if strings.HasPrefix(message, fmt.Sprintf("attribute %q ", a.Name)) {
					return field(holder+"."+a.Name, message)
				}
			}
		}
	}
	return nil
}

func (p *Panel) recordErr(w http.ResponseWriter, r *http.Request, ds, collection string, err error) {
	e := p.classifyRecordError(r.Context(), ds, collection, err)
	if e == nil {
		coreErr(w, err)
		return
	}
	if len(e.fields) == 0 {
		writeErr(w, http.StatusConflict, "duplicate", e.message)
		return
	}
	writeFieldErrs(w, e.fields)
}

func (p *Panel) recordErrorText(ctx context.Context, ds, collection string, err error) string {
	if e := p.classifyRecordError(ctx, ds, collection, err); e != nil {
		if len(e.fields) == 0 {
			return e.message
		}
		for _, f := range slices.Sorted(maps.Keys(e.fields)) {
			return f + ": " + e.fields[f]
		}
	}
	return err.Error()
}

func (p *Panel) mcpRecordError(ctx context.Context, ds, collection string, err error) *recordError {
	if err == nil || ds == "" || p.svc == nil {
		return nil
	}
	if collection != "" {
		return p.classifyRecordError(ctx, ds, collection, err)
	}
	dup := errors.Is(err, domain.ErrDuplicate)
	if !dup && !errors.Is(err, domain.ErrValidation) {
		return nil
	}
	// Module actions name a dataset but not always a collection.
	list, listErr := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	var found *recordError
	if listErr == nil {
		for _, d := range list {
			if d.ID != ds || len(d.EntityModel) == 0 {
				continue
			}
			rs, _ := schema.Resources(d.ID, d.EntityModel)
			for _, res := range rs {
				e := p.classifyRecordError(ctx, ds, res.Collection, err)
				if e == nil || len(e.fields) == 0 {
					continue
				}
				if found != nil && !maps.Equal(found.fields, e.fields) {
					if dup {
						return &recordError{message: genericDuplicateMessage}
					}
					return nil
				}
				found = e
			}
		}
	}
	if found != nil {
		return found
	}
	if dup {
		return &recordError{message: genericDuplicateMessage}
	}
	return nil
}

func recordMCPError(id any, e *recordError) []byte {
	data := map[string]any{"status": http.StatusConflict, "reason": "conflict"}
	if len(e.fields) > 0 {
		data = map[string]any{"status": http.StatusUnprocessableEntity, "reason": "validation", "fields": e.fields}
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{
		"code": -32000, "message": e.message, "data": data,
	}})
	return append(b, byte(10))
}

// mapMCPRecordError rewrites validation and uniqueness errors returned by the server's MCP handler.
func (p *Panel) mapMCPRecordError(ctx context.Context, request, response []byte) []byte {
	var resp struct {
		ID    any `json:"id"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(response, &resp) != nil || resp.Error == nil {
		return response
	}
	var base error
	switch {
	case strings.HasPrefix(resp.Error.Message, domain.ErrDuplicate.Error()):
		base = domain.ErrDuplicate
	case strings.HasPrefix(resp.Error.Message, domain.ErrValidation.Error()):
		base = domain.ErrValidation
	default:
		return response
	}
	var call rpcCall
	if json.Unmarshal(request, &call) != nil {
		return response
	}
	ds, _ := call.Params.Arguments["datasetId"].(string)
	col, _ := call.Params.Arguments["collection"].(string)
	err := mcpTextError{base: base, text: resp.Error.Message}
	if e := p.mcpRecordError(ctx, ds, col, err); e != nil {
		return recordMCPError(resp.ID, e)
	}
	return response
}

type mcpTextError struct {
	base error
	text string
}

func (e mcpTextError) Error() string { return e.text }
func (e mcpTextError) Unwrap() error { return e.base }
