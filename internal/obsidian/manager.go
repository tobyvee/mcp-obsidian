package obsidian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Manager resolves which Vault a tool call should act on from a single
// configured path. That path may be either a vault itself (a directory with an
// .obsidian marker) or a directory that *contains* vaults. There is deliberately
// no assumed vault: whenever more than one vault exists at/under the path and the
// call doesn't name one, the call is asked to pick.
//
// Resolution order for a per-call selection (see resolveRoot):
//
//  1. an explicit selection (a vault name/path under the configured root, or an
//     absolute path);
//  2. the sole vault discovered at/under the root, if there's exactly one;
//  3. otherwise an actionable "which vault?" error listing the candidates.
type Manager struct {
	root string // configured path: a vault, or a directory containing vaults
}

// NewManager builds a Manager for the configured root path.
func NewManager(root string) *Manager {
	if root != "" {
		root = filepath.Clean(root)
	}
	return &Manager{root: root}
}

// Discovered is one vault found under the root. Name is its path relative to the
// root (what a caller passes as the "vault" selection); Path is absolute.
type Discovered struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Resolve returns the Vault for a call, requiring it to be available (mounted,
// unlocked, and a real vault). Returns an actionable error otherwise.
func (m *Manager) Resolve(sel string) (*Vault, error) {
	root, err := m.resolveRoot(sel)
	if err != nil {
		return nil, err
	}
	v := &Vault{root: root}
	if err := v.available(); err != nil {
		return nil, err
	}
	return v, nil
}

// Info reports on the selected vault without hard-failing when it's locked, so
// the caller can learn whether it needs unlocking. It still asks which vault
// when the selection is ambiguous.
func (m *Manager) Info(ctx context.Context, sel string) ([]byte, error) {
	root, err := m.resolveRoot(sel)
	if err != nil {
		return nil, err
	}
	return (&Vault{root: root}).Info(ctx)
}

// ListVaults returns the vaults discovered under the root as JSON. If the root
// is itself a vault it is included, alongside any vaults nested within it.
func (m *Manager) ListVaults(ctx context.Context) ([]byte, error) {
	vaults, err := m.discover()
	if err != nil {
		return nil, err
	}
	return json.Marshal(vaults)
}

// resolveRoot turns a selection into a vault root path (without checking
// availability). See Manager for the resolution order.
func (m *Manager) resolveRoot(sel string) (string, error) {
	if sel = strings.TrimSpace(sel); sel != "" {
		return m.resolveSelection(sel)
	}

	if m.root == "" {
		return "", errors.New("no vault configured: set --vault / OBSIDIAN_VAULT, " +
			"or pass a 'vault' argument")
	}
	vaults, err := m.discover()
	if err != nil {
		return "", err
	}
	switch len(vaults) {
	case 0:
		return "", fmt.Errorf("no Obsidian vault found at or under %q — set --vault / "+
			"OBSIDIAN_VAULT to a vault, or pass a 'vault' argument", m.root)
	case 1:
		return vaults[0].Path, nil
	default:
		return "", fmt.Errorf("%q contains several vaults — tell me which to use by passing it "+
			"as the 'vault' argument (or call obsidian_list_vaults): %s",
			m.root, strings.Join(vaultNames(vaults), ", "))
	}
}

// resolveSelection resolves an explicit vault selection: an absolute path, a
// subpath under the root, or a discovered vault's name (which, for the root
// vault, is its base folder rather than a subpath).
func (m *Manager) resolveSelection(sel string) (string, error) {
	if filepath.IsAbs(sel) {
		return filepath.Clean(sel), nil
	}
	clean := filepath.Clean(sel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("vault selection escapes the configured path: %q", sel)
	}
	if m.root == "" {
		return "", fmt.Errorf("cannot resolve vault %q by name: no path is configured "+
			"(set --vault / OBSIDIAN_VAULT), so pass an absolute path instead", sel)
	}
	// A subpath that is itself a vault (covers child and nested vaults).
	if candidate := filepath.Join(m.root, clean); isVaultDir(candidate) {
		return candidate, nil
	}
	// Otherwise match a discovered vault by name (covers the root vault, named by
	// its base folder rather than ".").
	vaults, err := m.discover()
	if err != nil {
		return "", err
	}
	for _, v := range vaults {
		if strings.EqualFold(v.Name, filepath.ToSlash(clean)) {
			return v.Path, nil
		}
	}
	return "", fmt.Errorf("no vault named %q at or under %q — available: %s",
		sel, m.root, strings.Join(vaultNames(vaults), ", "))
}

// vaultNames returns the names of discovered vaults, for error messages.
func vaultNames(vaults []Discovered) []string {
	names := make([]string, len(vaults))
	for i, v := range vaults {
		names[i] = v.Name
	}
	return names
}

// discover walks the root and returns every directory that contains an
// .obsidian marker (the root itself, if it is a vault, plus any nested vaults).
func (m *Manager) discover() ([]Discovered, error) {
	if m.root == "" {
		return nil, errors.New("no path is configured: set --vault / OBSIDIAN_VAULT")
	}
	if err := rootAvailable(m.root); err != nil {
		return nil, err
	}
	out := []Discovered{}
	err := filepath.WalkDir(m.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries rather than aborting the whole walk
		}
		if !d.IsDir() {
			return nil
		}
		if isHidden(d.Name()) && path != m.root {
			return filepath.SkipDir
		}
		if isVaultDir(path) {
			rel, err := filepath.Rel(m.root, path)
			if err != nil {
				return nil
			}
			name := filepath.ToSlash(rel)
			if name == "." {
				name = filepath.Base(path)
			}
			out = append(out, Discovered{Name: name, Path: path})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// isVaultDir reports whether dir is a vault, i.e. contains an .obsidian folder.
func isVaultDir(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, markerDir))
	return err == nil && st.IsDir()
}

// rootAvailable checks that a directory (the configured root) is present. Like
// Vault.available but for a plain directory, with no .obsidian requirement.
func rootAvailable(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("cannot access %q: the path is missing — unlock the Cryptomator "+
			"volume (and make sure it is mounted), or set --vault / OBSIDIAN_VAULT", dir)
	}
	return nil
}
