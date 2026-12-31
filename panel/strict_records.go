package panel

import "github.com/fastygo/core/schema"

func strictNullable(res schema.Resource, key string) bool {
	f, ok := res.Field(key)
	return ok && f.Nullable
}

// normalizeStrictEmpty preserves the distinction between explicit nulls and
// blank form controls. Omitted values let the server apply creation defaults.
// The server remains responsible for validating types, formats and relations.
func normalizeStrictEmpty(f schema.Field, v any, partial bool, out map[string]any, errs map[string]string) bool {
	switch value := v.(type) {
	case nil:
		// Explicit nulls are never replaced by defaults.
		if !f.Nullable {
			errs[f.Name] = "required"
		} else {
			out[f.Name] = nil
		}
		return true
	case []any:
		if len(value) == 0 {
			if f.Required {
				errs[f.Name] = "required"
			} else {
				out[f.Name] = value
			}
			return true
		}
	case string:
		if value == "" {
			if f.Required {
				if !partial && f.HasDefault {
					return true
				}
				errs[f.Name] = "required"
				return true
			}
			if !partial {
				if f.HasDefault || f.Nullable {
					return true
				}
				out[f.Name] = value
				return true
			}
			switch {
			case f.Type == "string" || f.Type == "text":
				out[f.Name] = ""
			case f.Nullable:
				out[f.Name] = nil
			default:
				out[f.Name] = value
			}
			return true
		}
	}
	return false
}
