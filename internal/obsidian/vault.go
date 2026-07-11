// Package obsidian is a filesystem-backed client for a local Obsidian vault: a
// directory of Markdown notes, conventionally marked by an .obsidian folder.
//
// Unlike an HTTP API client, it reads and writes files directly, so two
// invariants run through everything here:
//
//   - Availability. The vault usually lives inside a Cryptomator volume. When
//     that volume is locked or unmounted the path disappears, so every operation
//     first calls available() and, on failure, returns an actionable error
//     telling the user to unlock the vault.
//   - Path safety. Every note path is relative to the vault root and is resolved
//     through resolve(), which rejects absolute paths, ".." traversal, and
//     symlinks that escape the root. Nothing else in the package touches the
//     filesystem with a raw, caller-supplied path.
package obsidian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// markerDir is the folder Obsidian keeps at a vault root. Its presence is our
// proxy for "the vault is mounted and unlocked": a locked Cryptomator volume
// makes the whole path vanish, so a successful stat of <root>/.obsidian means
// the vault is really there.
const markerDir = ".obsidian"

// trashDir is Obsidian's in-vault trash, where Delete moves notes by default.
const trashDir = ".trash"

// Vault is a handle to one Obsidian vault on disk.
type Vault struct {
	root string
}

// New returns a Vault rooted at path. Most callers go through a Manager, which
// resolves which vault to use; New is for addressing one vault directly.
func New(path string) *Vault {
	if path != "" {
		path = filepath.Clean(path)
	}
	return &Vault{root: path}
}

// Root is the configured vault root path.
func (v *Vault) Root() string { return v.root }

// available reports whether the vault is mounted, unlocked, and looks like a
// real Obsidian vault. The returned error is written for the model to relay to
// the user.
func (v *Vault) available() error {
	info, err := os.Stat(v.root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("cannot access the Obsidian vault at %q: the path is missing — "+
			"unlock the Cryptomator volume (and make sure it is mounted), or point "+
			"--vault / OBSIDIAN_VAULT at a valid vault", v.root)
	}
	marker, err := os.Stat(filepath.Join(v.root, markerDir))
	if err != nil || !marker.IsDir() {
		return fmt.Errorf("%q exists but is not an Obsidian vault (no %s folder): if this "+
			"is a Cryptomator volume, make sure it is unlocked; otherwise point "+
			"--vault / OBSIDIAN_VAULT at the vault root", v.root, markerDir)
	}
	return nil
}

// resolve turns a caller-supplied note path (relative to the vault root) into an
// absolute path guaranteed to stay inside the vault. It rejects absolute paths
// and ".." traversal, and defends against symlinks that would escape the root.
func (v *Vault) resolve(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("note path is empty")
	}
	if filepath.IsAbs(name) {
		return "", fmt.Errorf("note path must be relative to the vault, not absolute: %q", name)
	}
	clean := filepath.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("note path escapes the vault: %q", name)
	}
	full := filepath.Join(v.root, clean)
	if err := v.ensureInside(full); err != nil {
		return "", err
	}
	return full, nil
}

// ensureInside verifies that full, after resolving symlinks on its deepest
// existing ancestor, is still within the vault root.
func (v *Vault) ensureInside(full string) error {
	rootReal, err := filepath.EvalSymlinks(v.root)
	if err != nil {
		return err
	}
	// Walk up to the deepest ancestor that exists, so EvalSymlinks can run even
	// when the leaf (a note we're about to create) doesn't exist yet.
	anc := full
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		anc = parent
	}
	ancReal, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootReal, ancReal)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("note path escapes the vault: %q", full)
	}
	return nil
}

// List returns the vault's Markdown notes as a JSON array of paths relative to
// the vault root. If subdir is non-empty the listing is restricted to it. limit
// caps the number returned (<=0 means no cap).
func (v *Vault) List(ctx context.Context, subdir string, limit int) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	base := v.root
	if strings.TrimSpace(subdir) != "" {
		full, err := v.resolve(subdir)
		if err != nil {
			return nil, err
		}
		base = full
	}
	var notes []string
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if isHidden(d.Name()) && path != base {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			rel, err := filepath.Rel(v.root, path)
			if err != nil {
				return err
			}
			notes = append(notes, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(notes)
	if limit > 0 && len(notes) > limit {
		notes = notes[:limit]
	}
	return json.Marshal(notes)
}

// Read returns a note's raw bytes, verbatim.
func (v *Vault) Read(ctx context.Context, name string) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no note at %q", p)
		}
		return nil, err
	}
	return b, nil
}

// lineMatch is a single matching line within a note.
type lineMatch struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// noteHit is a note together with the lines that matched a scan.
type noteHit struct {
	Path    string      `json:"path"`
	Matches []lineMatch `json:"matches"`
}

// scanNotes walks the vault's Markdown notes and, for each, collects the lines
// for which keep returns true. The note whose relative (slash) path equals skip
// is ignored (skip may be ""). limit caps the number of notes returned.
func (v *Vault) scanNotes(keep func(line string) bool, skip string, limit int) ([]noteHit, error) {
	hits := []noteHit{}
	err := filepath.WalkDir(v.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if isHidden(d.Name()) && path != v.root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(v.root, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == skip {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var ms []lineMatch
		for i, line := range strings.Split(string(b), "\n") {
			if keep(line) {
				ms = append(ms, lineMatch{Line: i + 1, Text: strings.TrimSpace(line)})
			}
		}
		if len(ms) > 0 {
			hits = append(hits, noteHit{Path: relSlash, Matches: ms})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Path < hits[j].Path })
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// Search scans every Markdown note for query (case-insensitive substring) and
// returns JSON: for each matching note, its path and the matching lines. limit
// caps the number of notes returned (<=0 means no cap).
func (v *Vault) Search(ctx context.Context, query string, limit int) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("search query is empty")
	}
	lq := strings.ToLower(q)
	hits, err := v.scanNotes(func(line string) bool {
		return strings.Contains(strings.ToLower(line), lq)
	}, "", limit)
	if err != nil {
		return nil, err
	}
	return json.Marshal(hits)
}

// wikilinkRe matches Obsidian [[wikilinks]], capturing the text inside the
// brackets (which may carry an "|alias" and/or a "#heading" / "^block").
var wikilinkRe = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

// Backlinks finds notes that link to the given note via [[wikilinks]] and
// returns JSON: for each linking note, its path and the lines holding the links.
// Both bare-name links ([[Note]]) and path-qualified links ([[folder/Note]]) are
// matched, along with their alias/heading/block variants. limit caps the results.
func (v *Vault) Backlinks(ctx context.Context, name string, limit int) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	clean := filepath.ToSlash(filepath.Clean(notePath(name)))
	relNoExt := strings.ToLower(strings.TrimSuffix(clean, ".md"))
	baseNoExt := strings.ToLower(strings.TrimSuffix(filepath.Base(clean), ".md"))

	keep := func(line string) bool {
		if !strings.Contains(line, "[[") {
			return false
		}
		for _, m := range wikilinkRe.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if i := strings.IndexByte(target, '|'); i >= 0 {
				target = target[:i]
			}
			if i := strings.IndexByte(target, '#'); i >= 0 {
				target = target[:i]
			}
			target = strings.ToLower(strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(target)), ".md"))
			if target == "" {
				continue
			}
			if target == relNoExt {
				return true
			}
			if !strings.Contains(target, "/") && target == baseNoExt {
				return true
			}
		}
		return false
	}

	hits, err := v.scanNotes(keep, clean, limit)
	if err != nil {
		return nil, err
	}
	return json.Marshal(hits)
}

// Info reports the vault path and whether it is currently accessible. Unlike the
// other operations it does not fail when the vault is locked — reporting that
// state is the point.
func (v *Vault) Info(ctx context.Context) ([]byte, error) {
	out := struct {
		Path      string   `json:"path"`
		Available bool     `json:"available"`
		Detail    string   `json:"detail,omitempty"`
		Folders   []string `json:"topLevelFolders,omitempty"`
		NoteCount int      `json:"noteCount"`
	}{Path: v.root}

	if err := v.available(); err != nil {
		out.Detail = err.Error()
		return json.Marshal(out)
	}
	out.Available = true

	if entries, err := os.ReadDir(v.root); err == nil {
		for _, e := range entries {
			if e.IsDir() && !isHidden(e.Name()) {
				out.Folders = append(out.Folders, e.Name())
			}
		}
	}
	_ = filepath.WalkDir(v.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && isHidden(d.Name()) && path != v.root {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			out.NoteCount++
		}
		return nil
	})
	return json.Marshal(out)
}

// Create writes a new note. By default it refuses to overwrite an existing note;
// pass overwrite to replace one. Parent folders are created as needed.
func (v *Vault) Create(ctx context.Context, name, content string, overwrite bool) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	if !overwrite {
		if _, err := os.Stat(full); err == nil {
			return nil, fmt.Errorf("note already exists at %q: pass overwrite=true to replace it", p)
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return nil, err
	}
	return status("written", p), nil
}

// Append adds content to the end of a note, creating it if absent. A newline is
// inserted between existing content and the appended text when needed.
func (v *Vault) Append(ctx context.Context, name, content string) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, err
	}
	existing, err := os.ReadFile(full)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var buf strings.Builder
	if len(existing) > 0 {
		buf.Write(existing)
		if !strings.HasSuffix(string(existing), "\n") {
			buf.WriteByte('\n')
		}
	}
	buf.WriteString(content)
	if err := os.WriteFile(full, []byte(buf.String()), 0o644); err != nil {
		return nil, err
	}
	return status("appended", p), nil
}

// Move renames or moves a note from src to dst. It refuses to overwrite an
// existing destination unless overwrite is set. Parent folders of dst are
// created as needed.
func (v *Vault) Move(ctx context.Context, src, dst string, overwrite bool) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	sp, dp := notePath(src), notePath(dst)
	srcFull, err := v.resolve(sp)
	if err != nil {
		return nil, err
	}
	dstFull, err := v.resolve(dp)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(srcFull); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no note at %q", sp)
		}
		return nil, err
	}
	if !overwrite {
		if _, err := os.Stat(dstFull); err == nil {
			return nil, fmt.Errorf("a note already exists at %q: pass overwrite=true to replace it", dp)
		}
	}
	if err := os.MkdirAll(filepath.Dir(dstFull), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(srcFull, dstFull); err != nil {
		return nil, err
	}
	return statusMove("moved", sp, dp), nil
}

// Delete removes a note. By default it moves the note to the vault's .trash
// folder (recoverable); pass permanent to remove it outright.
func (v *Vault) Delete(ctx context.Context, name string, permanent bool) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(full); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no note at %q", p)
		}
		return nil, err
	}
	if permanent {
		if err := os.Remove(full); err != nil {
			return nil, err
		}
		return status("deleted", p), nil
	}
	// Soft delete: move under .trash, preserving relative structure.
	rel, err := filepath.Rel(v.root, full)
	if err != nil {
		return nil, err
	}
	dest := filepath.Join(v.root, trashDir, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	_ = os.Remove(dest) // replace whatever is already in the trash at this path
	if err := os.Rename(full, dest); err != nil {
		return nil, err
	}
	return status("trashed", p), nil
}

// notePath normalizes a note name: it appends ".md" when the name has no
// extension, so callers can say "Projects/todo" as well as "Projects/todo.md".
func notePath(name string) string {
	name = strings.TrimSpace(name)
	if name != "" && filepath.Ext(name) == "" {
		return name + ".md"
	}
	return name
}

// isHidden reports whether a directory entry is a dotfile/dotfolder (.obsidian,
// .trash, .git, …), which List/Search/Info skip.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".")
}

func status(action, path string) []byte {
	b, _ := json.Marshal(map[string]string{"status": action, "path": path})
	return b
}

func statusMove(action, from, to string) []byte {
	b, _ := json.Marshal(map[string]string{"status": action, "from": from, "to": to})
	return b
}
