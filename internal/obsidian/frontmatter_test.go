package obsidian

import (
	"context"
	"strings"
	"testing"
)

func TestSplitFrontmatter(t *testing.T) {
	fm, body, err := splitFrontmatter([]byte("---\ntitle: Hi\ntags:\n  - a\n  - b\n---\n# Body\ntext\n"))
	if err != nil {
		t.Fatal(err)
	}
	if fm["title"] != "Hi" {
		t.Errorf("title = %v, want Hi", fm["title"])
	}
	if body != "# Body\ntext\n" {
		t.Errorf("body = %q", body)
	}
}

func TestSplitNoFrontmatter(t *testing.T) {
	fm, body, err := splitFrontmatter([]byte("# Just a note\nno frontmatter here\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(fm) != 0 {
		t.Errorf("expected empty frontmatter, got %v", fm)
	}
	if body != "# Just a note\nno frontmatter here\n" {
		t.Errorf("body = %q", body)
	}
}

func TestSplitDashesInBodyAreNotFrontmatter(t *testing.T) {
	// A horizontal rule mid-body must not be mistaken for a frontmatter block.
	in := "# Title\n\n---\n\nsome text\n"
	fm, body, err := splitFrontmatter([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(fm) != 0 {
		t.Errorf("expected no frontmatter, got %v", fm)
	}
	if body != in {
		t.Errorf("body should be unchanged, got %q", body)
	}
}

func TestSetFrontmatterMergePreservesBody(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "n.md", "---\ntitle: Old\n---\nthe body\n")

	if _, err := v.SetFrontmatter(ctx, "n.md", map[string]any{"status": "done"}, false); err != nil {
		t.Fatal(err)
	}
	b, _ := v.Read(ctx, "n.md")
	got := string(b)
	if !strings.Contains(got, "title: Old") || !strings.Contains(got, "status: done") {
		t.Errorf("merge should keep title and add status, got:\n%s", got)
	}
	if !strings.Contains(got, "the body") {
		t.Errorf("body should be preserved, got:\n%s", got)
	}
}

func TestSetFrontmatterOnNoteWithoutBlock(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "n.md", "# Heading\nbody\n")

	if _, err := v.SetFrontmatter(ctx, "n.md", map[string]any{"tags": []any{"x"}}, false); err != nil {
		t.Fatal(err)
	}
	b, _ := v.Read(ctx, "n.md")
	got := string(b)
	if !strings.HasPrefix(got, "---\n") || !strings.Contains(got, "tags:") {
		t.Errorf("a frontmatter block should have been prepended, got:\n%s", got)
	}
	if !strings.Contains(got, "# Heading") {
		t.Errorf("original body should remain, got:\n%s", got)
	}
}

func TestSetFrontmatterNullRemovesKey(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()
	mustCreate(t, v, "n.md", "---\na: 1\nb: 2\n---\nbody\n")

	if _, err := v.SetFrontmatter(ctx, "n.md", map[string]any{"a": nil}, false); err != nil {
		t.Fatal(err)
	}
	fm, _ := v.Frontmatter(ctx, "n.md")
	got := string(fm)
	if strings.Contains(got, `"a"`) {
		t.Errorf("key a should have been removed, got: %s", got)
	}
	if !strings.Contains(got, `"b"`) {
		t.Errorf("key b should remain, got: %s", got)
	}
}
