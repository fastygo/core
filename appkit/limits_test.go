package appkit

import "testing"

func TestParseByteSize(t *testing.T) {
	for in, want := range map[string]int64{"1048576": 1 << 20, "512KB": 512 << 10, "2MB": 2 << 20, "1gb": 1 << 30, " 3M ": 3 << 20} {
		got, err := parseByteSize(in)
		if err != nil || got != want {
			t.Errorf("parseByteSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-5", "abc", "1TB?", "99999999999GB"} {
		if _, err := parseByteSize(in); err == nil {
			t.Errorf("parseByteSize(%q) should fail", in)
		}
	}
}

func TestBodyLimitsFromEnv(t *testing.T) {
	t.Setenv(EnvMaxRequestBytes, "2MB")
	t.Setenv(EnvMaxSnapshotBytes, "")
	limits, err := Config{}.bodyLimits()
	req, snap := limits.MaxRequestBytes, limits.MaxSnapshotBytes
	if err != nil || req != 2<<20 || snap != 0 {
		t.Fatalf("bodyLimits = %d, %d, %v", req, snap, err)
	}
	limits, err = Config{MaxRequestBytes: 4096}.bodyLimits()
	req = limits.MaxRequestBytes
	if err != nil || req != 4096 {
		t.Fatalf("configured limit should win: %d, %v", req, err)
	}
	t.Setenv(EnvMaxSnapshotBytes, "-1")
	if _, err := (Config{}).bodyLimits(); err == nil {
		t.Fatal("negative env limit should fail")
	}
}

func TestSnapshotImportsFromEnv(t *testing.T) {
	t.Setenv(EnvMaxSnapshotImports, "3")
	limits, err := ResolveBodyLimits(0, 0, 0)
	if err != nil || limits.MaxSnapshotImports != 3 {
		t.Fatalf("imports = %d, %v", limits.MaxSnapshotImports, err)
	}
	limits, err = ResolveBodyLimits(0, 0, 2)
	if err != nil || limits.MaxSnapshotImports != 2 {
		t.Fatalf("configured imports should win: %d, %v", limits.MaxSnapshotImports, err)
	}
	t.Setenv(EnvMaxSnapshotImports, "0")
	if _, err := ResolveBodyLimits(0, 0, 0); err == nil {
		t.Fatal("zero env imports should fail")
	}
	if _, err := ResolveBodyLimits(0, 0, -1); err == nil {
		t.Fatal("negative imports should fail")
	}
}
