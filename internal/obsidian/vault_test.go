package obsidian

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestVault makes a temporary, unlocked vault (a dir with an .obsidian marker).
func newTestVault(t *testing.T) *Vault {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, markerDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return New(dir)
}

// mustCreate creates a note as test setup, failing the test on error.
func mustCreate(t *testing.T, v *Vault, name, content string) {
	t.Helper()
	if _, err := v.Create(context.Background(), name, content, false); err != nil {
		t.Fatal(err)
	}
}

func TestUnavailableGivesActionableError(t *testing.T) {
	// A path that doesn't exist stands in for a locked Cryptomator volume.
	v := New(filepath.Join(t.TempDir(), "does-not-exist"))
	_, err := v.Read(context.Background(), "note.md")
	if err == nil {
		t.Fatal("expected an error when the vault is unavailable")
	}
	if !strings.Contains(err.Error(), "Cryptomator") {
		t.Errorf("error should tell the user to unlock Cryptomator, got: %v", err)
	}
}

func TestNotAVaultGivesActionableError(t *testing.T) {
	// Exists, but has no .obsidian marker.
	v := New(t.TempDir())
	_, err := v.List(context.Background(), "", 0)
	if err == nil {
		t.Fatal("expected an error when the path is not an Obsidian vault")
	}
	if !strings.Contains(err.Error(), ".obsidian") {
		t.Errorf("error should mention the missing .obsidian marker, got: %v", err)
	}
}

func TestResolveRejectsTraversal(t *testing.T) {
	v := newTestVault(t)
	for _, bad := range []string{"../escape.md", "../../etc/passwd", "/etc/passwd", "  "} {
		if _, err := v.resolve(bad); err == nil {
			t.Errorf("resolve(%q) should have failed", bad)
		}
	}
}

func TestCreateReadRoundTrip(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	if _, err := v.Create(ctx, "Projects/todo", "# Todo\n- item", false); err != nil {
		t.Fatal(err)
	}
	// .md is appended, and parent folders are created.
	b, err := v.Read(ctx, "Projects/todo")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "# Todo\n- item" {
		t.Errorf("round-trip mismatch: %q", b)
	}
}

func TestCreateRefusesClobber(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	if _, err := v.Create(ctx, "a.md", "one", false); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Create(ctx, "a.md", "two", false); err == nil {
		t.Fatal("expected create to refuse clobbering an existing note")
	}
	if _, err := v.Create(ctx, "a.md", "two", true); err != nil {
		t.Fatalf("overwrite=true should succeed: %v", err)
	}
	if b, _ := v.Read(ctx, "a.md"); string(b) != "two" {
		t.Errorf("overwrite did not take effect: %q", b)
	}
}

func TestAppendCreatesAndSeparates(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	if _, err := v.Append(ctx, "log.md", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Append(ctx, "log.md", "second"); err != nil {
		t.Fatal(err)
	}
	if b, _ := v.Read(ctx, "log.md"); string(b) != "first\nsecond" {
		t.Errorf("append mismatch: %q", b)
	}
}

func TestDeleteMovesToTrash(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	if _, err := v.Create(ctx, "gone.md", "bye", false); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Delete(ctx, "gone.md", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(v.root, "gone.md")); !os.IsNotExist(err) {
		t.Error("note should be gone from its original path")
	}
	if _, err := os.Stat(filepath.Join(v.root, trashDir, "gone.md")); err != nil {
		t.Errorf("note should have been moved into .trash: %v", err)
	}
}

func TestDeletePermanent(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "gone.md", "bye")
	if _, err := v.Delete(ctx, "gone.md", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(v.root, trashDir, "gone.md")); !os.IsNotExist(err) {
		t.Error("permanent delete should not populate .trash")
	}
}

func TestMoveRefusesClobber(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "src.md", "s")
	mustCreate(t, v, "dst.md", "d")
	if _, err := v.Move(ctx, "src.md", "dst.md", false); err == nil {
		t.Fatal("expected move to refuse clobbering the destination")
	}
	if _, err := v.Move(ctx, "src.md", "sub/moved.md", false); err != nil {
		t.Fatalf("a clean move should succeed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(v.root, "sub", "moved.md")); err != nil {
		t.Errorf("moved note missing at destination: %v", err)
	}
}

func TestBacklinks(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "Projects/Target.md", "# Target")
	mustCreate(t, v, "A.md", "see [[Target]] for details")             // bare-name link
	mustCreate(t, v, "B.md", "path link [[Projects/Target|alias]] ok") // path + alias link
	mustCreate(t, v, "C.md", "links to [[Something Else]] only")       // unrelated link

	b, err := v.Backlinks(ctx, "Projects/Target", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, "A.md") {
		t.Errorf("bare-name backlink from A.md missing: %s", got)
	}
	if !strings.Contains(got, "B.md") {
		t.Errorf("path-qualified backlink from B.md missing: %s", got)
	}
	if strings.Contains(got, "C.md") {
		t.Errorf("C.md does not link to Target and should not appear: %s", got)
	}
}

func TestSearchFindsContent(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "a.md", "the quick brown fox")
	mustCreate(t, v, "b.md", "nothing to see here")
	b, err := v.Search(ctx, "QUICK", 0) // case-insensitive
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "a.md") {
		t.Errorf("search should have matched a.md: %s", b)
	}
	if strings.Contains(string(b), "b.md") {
		t.Errorf("search should not have matched b.md: %s", b)
	}
}
