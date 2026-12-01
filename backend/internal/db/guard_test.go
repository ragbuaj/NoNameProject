package db

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTenantSettingOnlySetHere keeps app.tenant_id private to this package.
// A plain (session-level) SET elsewhere would survive on a pooled
// connection and hand the next request someone else's tenant.
func TestTenantSettingOnlySetHere(t *testing.T) {
	root := filepath.Join("..", "..") // backend/
	self, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}

	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == "bin" || name == "node_modules" || (strings.HasPrefix(name, ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		// internal/db and its subpackages (users, generated queries) are
		// the database layer.
		if dir := filepath.Dir(abs); dir == self || strings.HasPrefix(dir, self+string(filepath.Separator)) {
			return nil
		}
		b, err := os.ReadFile(path) //nolint:gosec // walking our own source tree
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "app.tenant_id") {
			t.Errorf("%s mentions app.tenant_id; only internal/db may set it (use db.InTx)", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
