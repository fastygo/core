package meta

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// rebindPostgres translates '?' placeholders to $N, leaving quoted literals unchanged.
func rebindPostgres(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 16)
	inSingle := false
	idx := 1
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if ch == '\'' {
			inSingle = !inSingle
			b.WriteByte(ch)
			continue
		}
		if ch == '?' && !inSingle {
			b.WriteString(fmt.Sprintf("$%d", idx))
			idx++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func applyDefaultPool(db *sql.DB) {
	if db == nil {
		return
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
}
