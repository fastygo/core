package panel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/fastygo/core/schema"
)

// historyChange marks a PII field that changed. History never stores PII values.
type historyChange struct {
	Field   string `json:"field"`
	Changed bool   `json:"changed"`
}

func piiFields(res schema.Resource) map[string]bool {
	out := map[string]bool{}
	for _, f := range res.Fields {
		if f.PII {
			out[f.Name] = true
		}
	}
	return out
}

// redactHistoryPII replaces PII values with {field, changed} markers.
// A PII field is kept only when its value differs between before and after (or appears on create).
func redactHistoryPII(res schema.Resource, before, after map[string]any) (map[string]any, map[string]any) {
	pii := piiFields(res)
	if len(pii) == 0 {
		return before, after
	}
	clean := func(m map[string]any) map[string]any {
		if m == nil {
			return nil
		}
		out := make(map[string]any, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	b, a := clean(before), clean(after)
	for name := range pii {
		bv, bok := before[name]
		av, aok := after[name]
		changed := false
		switch {
		case before == nil && aok:
			changed = true
		case after == nil && bok:
			changed = true
		case bok || aok:
			bj, _ := json.Marshal(bv)
			aj, _ := json.Marshal(av)
			changed = bok != aok || string(bj) != string(aj)
		}
		if b != nil {
			delete(b, name)
		}
		if a != nil {
			delete(a, name)
		}
		if !changed {
			continue
		}
		marker := historyChange{Field: name, Changed: true}
		if a != nil {
			a[name] = marker
		} else if b != nil {
			b[name] = marker
		}
	}
	return b, a
}

func (p *Panel) addHistory(ctx context.Context, res schema.Resource, actorName, id, action string, before, after map[string]any) {
	before, after = redactHistoryPII(res, before, after)
	_ = p.meta.AddHistory(ctx, activeTenantID(ctx), actorName, res.Dataset, res.Collection, id, action, before, after)
}

func piiScrubKey(rs []schema.Resource) string {
	var fields []string
	for _, res := range rs {
		for _, f := range res.Fields {
			if f.PII {
				fields = append(fields, res.Dataset+"/"+res.Collection+":"+f.Name)
			}
		}
	}
	sort.Strings(fields)
	sum := sha256.Sum256([]byte(strings.Join(fields, "\n")))
	return "record_history_pii_scrub_" + hex.EncodeToString(sum[:8])
}

// ScrubHistoryPII removes PII values stored in history before this rule existed,
// and re-runs automatically whenever the set of PII-marked fields changes.
func (p *Panel) ScrubHistoryPII(ctx context.Context) error {
	rs, err := p.resources(ctx)
	if err != nil {
		return err
	}
	return p.scrubHistoryPIIFor(ctx, rs)
}

func (p *Panel) scrubHistoryPIIFor(ctx context.Context, rs []schema.Resource) error {
	key := piiScrubKey(rs)
	done, err := p.meta.HistoryPIIScrubbedKey(ctx, key)
	if err != nil || done {
		return err
	}
	if err := p.scrubHistoryPIIWithResources(ctx, rs); err != nil {
		return err
	}
	return p.meta.MarkHistoryPIIScrubbedKey(ctx, key)
}

func (p *Panel) scrubHistoryPIINow(ctx context.Context) error {
	rs, err := p.resources(ctx)
	if err != nil {
		return err
	}
	return p.scrubHistoryPIIWithResources(ctx, rs)
}

func (p *Panel) scrubHistoryPIIWithResources(ctx context.Context, rs []schema.Resource) error {
	byKey := map[string]schema.Resource{}
	for _, res := range rs {
		byKey[res.Dataset+"/"+res.Collection] = res
	}
	rows, err := p.meta.AllHistoryRows(ctx)
	if err != nil {
		return err
	}
	decode := func(s string) map[string]any {
		if s == "" {
			return nil
		}
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) != nil {
			return nil
		}
		return m
	}
	encode := func(m map[string]any, orig string) string {
		if orig == "" {
			return ""
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	for _, row := range rows {
		res, ok := byKey[row.Dataset+"/"+row.Collection]
		if !ok {
			continue
		}
		b, a := redactHistoryPII(res, decode(row.Before), decode(row.After))
		nb, na := encode(b, row.Before), encode(a, row.After)
		if nb != row.Before || na != row.After {
			if err := p.meta.UpdateHistoryData(ctx, row.ID, nb, na); err != nil {
				return err
			}
		}
	}
	return p.meta.MarkHistoryPIIScrubbed(ctx)
}
