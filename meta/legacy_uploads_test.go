package meta_test

import (
	"context"
	"testing"

	"github.com/fastygo/core/meta"
)

func TestLegacyUploadsForMigration(t *testing.T) {
	Each(t, func(t *testing.T, s *meta.Store) {
		ctx := context.Background()
		for _, d := range []string{"a", "b"} {
			if err := s.PutUploadMeta(ctx, meta.UploadMeta{Digest: d, Name: d, MIME: "text/plain", UploadedBy: "admin"}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.LegacyUploadsForMigration(ctx)
		if err != nil || len(got) != 2 {
			t.Fatalf("legacy uploads = %v, %v", got, err)
		}
		for _, u := range got {
			if !u.UpdatedAt.Equal(u.CreatedAt) || u.Order < 1 {
				t.Fatalf("legacy upload = %+v", u)
			}
		}
		if err := meta.AddLegacyUpdatedColumnForTest(ctx, s, 1800000000); err != nil {
			t.Fatal(err)
		}
		got, err = s.LegacyUploadsForMigration(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range got {
			if u.UpdatedAt.Unix() != 1800000000 {
				t.Fatalf("updated time = %v", u.UpdatedAt)
			}
		}
	})
}
