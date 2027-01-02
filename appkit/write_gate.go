package appkit

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/fastygo/server/pkg/store/sqlstore"
)

var (
	writeGateOnce sync.Once
	writeGate     *sqlstore.PauseGate
)

// SharedWriteGate returns the process-wide pause gate shared by the core SQL
// store, the panel meta store, and the auth store. One installation runs one
// process, so a disaster backup taken in this process can pause every writer.
func SharedWriteGate() *sqlstore.PauseGate {
	writeGateOnce.Do(func() {
		writeGate = sqlstore.NewPauseGate(5 * time.Second)
	})
	return writeGate
}

func sqlStoreDSN(dsn string) bool {
	d := strings.TrimSpace(dsn)
	switch {
	case d == "", d == "memory://":
		return false
	default:
		return true
	}
}

// EnterWriteGate admits one host write that goes directly to *sql.DB.
// The returned release function must be called after the statement or
// transaction finishes. Nested calls are rejected by the pause gate.
func EnterWriteGate(ctx context.Context) (func(), error) {
	return trackingGate{inner: SharedWriteGate()}.Enter(ctx)
}
