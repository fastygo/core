//go:build !unix && !windows

package meta

import (
	"context"
	"fmt"
)

func lockFileOperators(ctx context.Context, path string) (func(), error) {
	return nil, fmt.Errorf("lock role changes: unsupported platform for %s", path)
}
