package tenant

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

// CacheKey builds a cache key that starts with the tenant from ctx, so two
// tenants can never read each other's cached values:
//
//	tenant.CacheKey(ctx, "asset", assetID) // "t:<tenant-id>:asset:<asset-id>"
//
// Parts must be non-empty and must not contain ':' (the separator).
func CacheKey(ctx context.Context, parts ...string) (string, error) {
	id, err := FromContext(ctx)
	if err != nil {
		return "", err
	}
	if len(parts) == 0 {
		return "", errors.New("tenant: cache key needs at least one part")
	}
	for _, p := range parts {
		if p == "" || strings.Contains(p, ":") {
			return "", fmt.Errorf("tenant: invalid cache key part %q", p)
		}
	}
	return "t:" + id.String() + ":" + strings.Join(parts, ":"), nil
}

// ObjectKey builds an object storage key under the tenant's own prefix:
//
//	tenant.ObjectKey(ctx, "attachments/2026/photo.jpg")
//	// "tenants/<tenant-id>/attachments/2026/photo.jpg"
//
// The relative path must stay inside that prefix: absolute paths, "..",
// "." segments, empty segments, and backslashes are rejected.
func ObjectKey(ctx context.Context, rel string) (string, error) {
	id, err := FromContext(ctx)
	if err != nil {
		return "", err
	}
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) || path.Clean(rel) != rel {
		return "", fmt.Errorf("tenant: invalid object path %q", rel)
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." || seg == "." {
			return "", fmt.Errorf("tenant: invalid object path %q", rel)
		}
	}
	return "tenants/" + id.String() + "/" + rel, nil
}
