package imports

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
)

func TestTransientErrors(t *testing.T) {
	yes := []struct {
		name string
		err  error
	}{
		{"categories busy", categories.ErrBusy},
		{"wrapped categories busy", fmt.Errorf("lock: %w", categories.ErrBusy)},
		{"assets busy", assets.ErrBusy},
		{"pg lock_not_available", &pgconn.PgError{Code: "55P03"}},
		{"pg deadlock_detected", &pgconn.PgError{Code: "40P01"}},
		{"wrapped pg 55P03", fmt.Errorf("tx: %w", &pgconn.PgError{Code: "55P03"})},
		{"context canceled", context.Canceled},
		{"context deadline", context.DeadlineExceeded},
	}
	for _, tc := range yes {
		if !transient(tc.err) {
			t.Errorf("%s: transient(%v) = false, want true", tc.name, tc.err)
		}
	}

	no := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"generic", errors.New("boom")},
		{"pg unique_violation", &pgconn.PgError{Code: "23505"}},
	}
	for _, tc := range no {
		if transient(tc.err) {
			t.Errorf("%s: transient(%v) = true, want false", tc.name, tc.err)
		}
	}
}

type failingStorage struct {
	*storage.Memory
	statErr error
	headErr error
}

func (f *failingStorage) Stat(ctx context.Context, key string) (storage.ObjectInfo, error) {
	if f.statErr != nil {
		return storage.ObjectInfo{}, f.statErr
	}
	return f.Memory.Stat(ctx, key)
}

func (f *failingStorage) Head(ctx context.Context, key string, n int, ifMatchETag string) ([]byte, error) {
	if f.headErr != nil {
		return nil, f.headErr
	}
	return f.Memory.Head(ctx, key, n, ifMatchETag)
}

func TestVerifyObjectTransientStoragePreservesFile(t *testing.T) {
	csvBytes := []byte("name,roles\nAcme,SUPPLIER\n")
	key := "tenants/t/imports/j"
	job := Job{
		ID:        uuid.New(),
		Format:    importfile.FormatCSV,
		SizeBytes: int64(len(csvBytes)),
		ObjectKey: key,
	}

	t.Run("transient stat error preserves file and does not fail job", func(t *testing.T) {
		mem := storage.NewMemory()
		mem.Put(key, importfile.FormatCSV.ContentType(), csvBytes)
		transientErr := errors.New("s3 503 slow down")
		svc := &Service{files: &failingStorage{Memory: mem, statErr: transientErr}}

		failed := false
		err := svc.verifyObject(t.Context(), job, func(context.Context, uuid.UUID, string) error {
			failed = true
			return nil
		})
		if !errors.Is(err, transientErr) {
			t.Fatalf("err = %v, want %v", err, transientErr)
		}
		if failed {
			t.Error("fail callback was called on transient Stat error")
		}
		if !mem.Has(key) {
			t.Error("uploaded object was deleted on transient Stat error")
		}
	})

	t.Run("transient head error preserves file and does not fail job", func(t *testing.T) {
		mem := storage.NewMemory()
		mem.Put(key, importfile.FormatCSV.ContentType(), csvBytes)
		transientErr := errors.New("s3 timeout")
		svc := &Service{files: &failingStorage{Memory: mem, headErr: transientErr}}

		failed := false
		err := svc.verifyObject(t.Context(), job, func(context.Context, uuid.UUID, string) error {
			failed = true
			return nil
		})
		if !errors.Is(err, transientErr) {
			t.Fatalf("err = %v, want %v", err, transientErr)
		}
		if failed {
			t.Error("fail callback was called on transient Head error")
		}
		if !mem.Has(key) {
			t.Error("uploaded object was deleted on transient Head error")
		}
	})

	t.Run("missing object fails with file_missing", func(t *testing.T) {
		mem := storage.NewMemory()
		svc := &Service{files: mem}

		var gotCode string
		err := svc.verifyObject(t.Context(), job, func(_ context.Context, _ uuid.UUID, code string) error {
			gotCode = code
			return nil
		})
		var fe *FileError
		if !errors.As(err, &fe) || fe.Code != "file_missing" || gotCode != "file_missing" {
			t.Fatalf("err = %v, fail code = %q, want file_missing", err, gotCode)
		}
	})

	t.Run("mismatched size deletes object and fails with file_mismatch", func(t *testing.T) {
		mem := storage.NewMemory()
		mem.Put(key, importfile.FormatCSV.ContentType(), []byte("short"))
		svc := &Service{files: mem}

		var gotCode string
		err := svc.verifyObject(t.Context(), job, func(_ context.Context, _ uuid.UUID, code string) error {
			gotCode = code
			return nil
		})
		var fe *FileError
		if !errors.As(err, &fe) || fe.Code != "file_mismatch" || gotCode != "file_mismatch" {
			t.Fatalf("err = %v, fail code = %q, want file_mismatch", err, gotCode)
		}
		if mem.Has(key) {
			t.Error("mismatched object was not deleted")
		}
	})

	t.Run("valid object passes", func(t *testing.T) {
		mem := storage.NewMemory()
		mem.Put(key, importfile.FormatCSV.ContentType(), csvBytes)
		svc := &Service{files: mem}

		failed := false
		err := svc.verifyObject(t.Context(), job, func(context.Context, uuid.UUID, string) error {
			failed = true
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected err = %v", err)
		}
		if failed {
			t.Error("fail callback was called for valid object")
		}
		if !mem.Has(key) {
			t.Error("valid object was deleted")
		}
	})
}
