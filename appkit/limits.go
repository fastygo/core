package appkit

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables for the request body limits (fastygo/server ADR-0033).
// Values are bytes, or a number with a KB, MB or GB suffix (powers of 1024).
const (
	EnvMaxRequestBytes    = "ADMINITY_MAX_REQUEST_BYTES"
	EnvMaxSnapshotBytes   = "ADMINITY_MAX_SNAPSHOT_BYTES"
	EnvMaxSnapshotImports = "ADMINITY_MAX_SNAPSHOT_IMPORTS"
	EnvSnapshotExportWait = "ADMINITY_SNAPSHOT_EXPORT_WAIT"

	EnvRequestBodyIdleTimeout    = "ADMINITY_REQUEST_BODY_IDLE_TIMEOUT"
	EnvRequestBodyWindow         = "ADMINITY_REQUEST_BODY_WINDOW"
	EnvRequestBodyMinBytes       = "ADMINITY_REQUEST_BODY_MIN_BYTES"
	EnvSnapshotImportIdleTimeout = "ADMINITY_SNAPSHOT_IMPORT_IDLE_TIMEOUT"
	EnvSnapshotImportWindow      = "ADMINITY_SNAPSHOT_IMPORT_WINDOW"
	EnvSnapshotImportMinBytes    = "ADMINITY_SNAPSHOT_IMPORT_MIN_BYTES"
)

// parseByteSize parses a byte size such as "1048576", "512KB", "2MB" or "1GB".
func parseByteSize(v string) (int64, error) {
	s := strings.ToUpper(strings.TrimSpace(v))
	mult := int64(1)
	for _, suffix := range []struct {
		s string
		m int64
	}{{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}, {"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30}, {"B", 1}} {
		if strings.HasSuffix(s, suffix.s) {
			mult = suffix.m
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix.s))
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid byte size %q", v)
	}
	if n <= 0 {
		return 0, fmt.Errorf("byte size %q must be positive", v)
	}
	if n > math.MaxInt64/mult {
		return 0, fmt.Errorf("byte size %q is too large", v)
	}
	return n * mult, nil
}

// limitFromEnv returns the configured field, else the environment variable,
// else zero (which selects the default).
func limitFromEnv(name string, configured int64) (int64, error) {
	if configured < 0 {
		return 0, fmt.Errorf("%s: limit must not be negative", name)
	}
	if configured > 0 {
		return configured, nil
	}
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return 0, nil
	}
	n, err := parseByteSize(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return n, nil
}

// BodyLimits are the request limits resolved from configuration and the environment.
type BodyLimits struct {
	MaxRequestBytes    int64
	MaxSnapshotBytes   int64
	MaxSnapshotImports int
}

// ResolveBodyLimits resolves the request body limits from explicit values and
// the environment. A positive explicit value wins. Zero reads the environment
// variable, and an unset variable leaves zero, which selects the default.
// Negative values and invalid environment values return an error.
func ResolveBodyLimits(maxRequest, maxSnapshot int64, maxImports int) (BodyLimits, error) {
	var out BodyLimits
	var err error
	if out.MaxRequestBytes, err = limitFromEnv(EnvMaxRequestBytes, maxRequest); err != nil {
		return BodyLimits{}, err
	}
	if out.MaxSnapshotBytes, err = limitFromEnv(EnvMaxSnapshotBytes, maxSnapshot); err != nil {
		return BodyLimits{}, err
	}
	if maxImports < 0 {
		return BodyLimits{}, fmt.Errorf("%s: limit must not be negative", EnvMaxSnapshotImports)
	}
	if maxImports > 0 {
		out.MaxSnapshotImports = maxImports
		return out, nil
	}
	v := strings.TrimSpace(os.Getenv(EnvMaxSnapshotImports))
	if v == "" {
		return out, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return BodyLimits{}, fmt.Errorf("%s: must be a positive integer, got %q", EnvMaxSnapshotImports, v)
	}
	out.MaxSnapshotImports = n
	return out, nil
}

// bodyLimits resolves the request limits from cfg and the environment.
func (c Config) bodyLimits() (BodyLimits, error) {
	return ResolveBodyLimits(c.MaxRequestBytes, c.MaxSnapshotBytes, c.MaxSnapshotImports)
}

// DefaultSnapshotExportWait matches fastygo/server ADR-0033.
const DefaultSnapshotExportWait = 5 * time.Second

// ResolveSnapshotExportWait resolves how long a snapshot export may wait for a slot.
// A positive configured value wins. Zero reads ADMINITY_SNAPSHOT_EXPORT_WAIT,
// a Go duration such as "5s". An unset variable leaves zero, which selects
// DefaultSnapshotExportWait. Negative values are rejected.
func ResolveSnapshotExportWait(configured time.Duration) (time.Duration, error) {
	if configured < 0 {
		return 0, fmt.Errorf("%s: must not be negative", EnvSnapshotExportWait)
	}
	if configured > 0 {
		return configured, nil
	}
	v := strings.TrimSpace(os.Getenv(EnvSnapshotExportWait))
	if v == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: must be a positive duration, got %q", EnvSnapshotExportWait, v)
	}
	return d, nil
}

// BodyDeadlines are the progress-based request body deadlines from fastygo/server.
// Zero means the server default. They are validated at startup. Applying them to
// core uploads and panel JSON waits until fastygo/server exports its helper.
type BodyDeadlines struct {
	RequestBodyIdleTimeout    time.Duration
	RequestBodyWindow         time.Duration
	RequestBodyMinBytes       int64
	SnapshotImportIdleTimeout time.Duration
	SnapshotImportWindow      time.Duration
	SnapshotImportMinBytes    int64
}

func durationFromEnv(name string, configured time.Duration) (time.Duration, error) {
	if configured < 0 {
		return 0, fmt.Errorf("%s: must not be negative", name)
	}
	if configured > 0 {
		return configured, nil
	}
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: must be a positive duration, got %q", name, v)
	}
	return d, nil
}

// ResolveBodyDeadlines resolves progress-deadline settings from explicit values and the environment.
func ResolveBodyDeadlines(cfg BodyDeadlines) (BodyDeadlines, error) {
	var out BodyDeadlines
	var err error
	if out.RequestBodyIdleTimeout, err = durationFromEnv(EnvRequestBodyIdleTimeout, cfg.RequestBodyIdleTimeout); err != nil {
		return BodyDeadlines{}, err
	}
	if out.RequestBodyWindow, err = durationFromEnv(EnvRequestBodyWindow, cfg.RequestBodyWindow); err != nil {
		return BodyDeadlines{}, err
	}
	if out.RequestBodyMinBytes, err = limitFromEnv(EnvRequestBodyMinBytes, cfg.RequestBodyMinBytes); err != nil {
		return BodyDeadlines{}, err
	}
	if out.SnapshotImportIdleTimeout, err = durationFromEnv(EnvSnapshotImportIdleTimeout, cfg.SnapshotImportIdleTimeout); err != nil {
		return BodyDeadlines{}, err
	}
	if out.SnapshotImportWindow, err = durationFromEnv(EnvSnapshotImportWindow, cfg.SnapshotImportWindow); err != nil {
		return BodyDeadlines{}, err
	}
	if out.SnapshotImportMinBytes, err = limitFromEnv(EnvSnapshotImportMinBytes, cfg.SnapshotImportMinBytes); err != nil {
		return BodyDeadlines{}, err
	}
	return out, nil
}
