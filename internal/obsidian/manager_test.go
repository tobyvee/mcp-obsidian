package obsidian

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkVault(t *testing.T, root, rel string) string {
	t.Helper()
	dir := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Join(dir, markerDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResolveRootIsVault(t *testing.T) {
	root := t.TempDir()
	mkVault(t, root, ".") // root itself is a vault
	m := NewManager(root)
	got, err := m.resolveRoot("")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(root) {
		t.Errorf("resolveRoot = %q, want the root %q", got, root)
	}
}

func TestResolveSoleDiscoveredVault(t *testing.T) {
	root := t.TempDir()
	vault := mkVault(t, root, "OnlyVault")
	m := NewManager(root)
	got, err := m.resolveRoot("")
	if err != nil {
		t.Fatal(err)
	}
	if got != vault {
		t.Errorf("resolveRoot = %q, want the sole vault %q", got, vault)
	}
}

func TestResolveAmbiguousAsks(t *testing.T) {
	root := t.TempDir()
	mkVault(t, root, "Alpha")
	mkVault(t, root, "Beta")
	m := NewManager(root)
	_, err := m.resolveRoot("")
	if err == nil {
		t.Fatal("expected an ambiguity error")
	}
	if !strings.Contains(err.Error(), "Alpha") || !strings.Contains(err.Error(), "Beta") {
		t.Errorf("error should list the vault names, got: %v", err)
	}
}

func TestRootVaultWithNestedAsks(t *testing.T) {
	root := t.TempDir()
	mkVault(t, root, ".")      // the root is itself a vault
	mkVault(t, root, "Nested") // and it contains a nested vault
	m := NewManager(root)
	if _, err := m.resolveRoot(""); err == nil {
		t.Fatal("expected an ask-which-vault error when the root vault also nests a vault")
	} else if !strings.Contains(err.Error(), "Nested") {
		t.Errorf("error should list the Nested vault, got: %v", err)
	}
}

func TestSelectRootVaultByName(t *testing.T) {
	root := t.TempDir()
	mkVault(t, root, ".")
	mkVault(t, root, "Nested")
	m := NewManager(root)

	// The root vault is selectable by its base-folder name...
	got, err := m.resolveRoot(filepath.Base(root))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(root) {
		t.Errorf("selecting the root vault by name = %q, want %q", got, root)
	}
	// ...and a nested vault resolves by subpath.
	if got, err := m.resolveRoot("Nested"); err != nil || got != filepath.Join(root, "Nested") {
		t.Errorf("nested selection = %q (err=%v)", got, err)
	}
}

func TestResolveSelectionEscapeRejected(t *testing.T) {
	m := NewManager(t.TempDir())
	if _, err := m.resolveRoot("../outside"); err == nil {
		t.Error("resolveRoot should reject a '..' selection")
	}
}

func TestDiscoverFindsNestedVaults(t *testing.T) {
	root := t.TempDir()
	mkVault(t, root, "Main")
	mkVault(t, root, "Main/Nested") // a vault inside a vault
	m := NewManager(root)
	vaults, err := m.discover()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, v := range vaults {
		names[v.Name] = true
	}
	if !names["Main"] || !names["Main/Nested"] {
		t.Errorf("discover should find both Main and Main/Nested, got: %v", vaults)
	}
}

func TestManagerInfoReportsUnavailable(t *testing.T) {
	// A configured path that doesn't exist: Info should not hard-fail; it should
	// report available=false so the user learns the volume needs unlocking.
	m := NewManager(filepath.Join(t.TempDir(), "locked-vault"))
	// Point at a would-be vault path so resolveRoot returns it (isVaultDir=false
	// falls through to discover, which fails on the missing root)...
	b, err := m.Info(context.Background(), filepath.Join(t.TempDir(), "explicit-locked"))
	if err != nil {
		t.Fatalf("Info with an explicit (missing) vault should still report, got err: %v", err)
	}
	if !strings.Contains(string(b), `"available":false`) {
		t.Errorf("expected available=false, got: %s", b)
	}
}
