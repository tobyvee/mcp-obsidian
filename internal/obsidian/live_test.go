package obsidian

import (
	"context"
	"os"
	"testing"
)

// TestLiveVaults runs read-only checks against a real configured path when
// OBSIDIAN_VAULT is set (skipped otherwise, so it never runs in CI). It never
// writes, so it's safe to point at a real setup — e.g. a Cryptomator volume:
//
//	OBSIDIAN_VAULT="/path/to/vaults" go test ./internal/obsidian -run TestLiveVaults -v
func TestLiveVaults(t *testing.T) {
	root := os.Getenv("OBSIDIAN_VAULT")
	if root == "" {
		t.Skip("set OBSIDIAN_VAULT to run the live, read-only vault check")
	}
	m := NewManager(root)
	ctx := context.Background()

	vaults, err := m.ListVaults(ctx)
	if err != nil {
		t.Fatalf("list vaults: %v", err)
	}
	t.Logf("discovered vaults: %s", vaults)

	// Resolve with no selection: reports how the server would behave on a bare
	// call — a single/sole vault is used, several trigger an ask-which-vault.
	if root, err := m.resolveRoot(""); err != nil {
		t.Logf("bare resolve asks/needs input: %v", err)
	} else {
		t.Logf("bare resolve -> %s", root)
	}
}
