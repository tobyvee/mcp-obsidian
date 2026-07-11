package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tobyvee/mcp-obsidian/internal/obsidian"
)

// connect wires a client to a server over an in-memory transport, exercising the
// real MCP layer (schema generation from the input structs, plus dispatch).
func connect(t *testing.T, manager *obsidian.Manager) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	server := mcp.NewServer(&mcp.Implementation{Name: "mcp-obsidian", Version: "test"}, nil)
	Register(server, manager)

	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverT, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// singleVaultManager returns a Manager whose configured root is itself one vault.
func singleVaultManager(t *testing.T) *obsidian.Manager {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	return obsidian.NewManager(dir)
}

// multiVaultManager returns a Manager whose root contains two vaults, "A" and "B".
func multiVaultManager(t *testing.T) *obsidian.Manager {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"A", "B"} {
		if err := os.MkdirAll(filepath.Join(dir, name, ".obsidian"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return obsidian.NewManager(dir)
}

func textOf(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return res
}

func TestListToolsRegistersEveryTool(t *testing.T) {
	cs := connect(t, singleVaultManager(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range res.Tools {
		got[tool.Name] = true
	}
	for _, want := range []string{
		"obsidian_list_vaults", "obsidian_vault_info", "obsidian_list_notes",
		"obsidian_read_note", "obsidian_search", "obsidian_get_frontmatter",
		"obsidian_set_frontmatter", "obsidian_create_note", "obsidian_append_note",
		"obsidian_move_note", "obsidian_delete_note",
	} {
		if !got[want] {
			t.Errorf("tool %q was not registered", want)
		}
	}
}

func TestCreateReadThroughMCP(t *testing.T) {
	cs := connect(t, singleVaultManager(t))

	res := callTool(t, cs, "obsidian_create_note",
		map[string]any{"path": "Notes/hello", "content": "# Hello"})
	if res.IsError {
		t.Fatalf("create returned an error result: %s", textOf(res))
	}

	res = callTool(t, cs, "obsidian_read_note", map[string]any{"path": "Notes/hello"})
	if res.IsError {
		t.Fatalf("read returned an error result: %s", textOf(res))
	}
	if textOf(res) != "# Hello" {
		t.Errorf("read content = %q, want %q", textOf(res), "# Hello")
	}
}

func TestTraversalIsRejectedThroughMCP(t *testing.T) {
	cs := connect(t, singleVaultManager(t))
	res := callTool(t, cs, "obsidian_read_note", map[string]any{"path": "../../../etc/passwd"})
	if !res.IsError {
		t.Fatal("expected an error result for a path-traversal attempt")
	}
	if !strings.Contains(textOf(res), "escapes the vault") {
		t.Errorf("error text should explain the traversal rejection, got: %s", textOf(res))
	}
}

func TestAsksWhichVaultWhenAmbiguous(t *testing.T) {
	cs := connect(t, multiVaultManager(t))
	res := callTool(t, cs, "obsidian_list_notes", nil)
	if !res.IsError {
		t.Fatalf("expected an ask-which-vault error, got: %s", textOf(res))
	}
	text := textOf(res)
	if !strings.Contains(text, "several vaults") || !strings.Contains(text, "A") || !strings.Contains(text, "B") {
		t.Errorf("error should ask which vault and list A and B, got: %s", text)
	}
}

func TestSelectVaultByName(t *testing.T) {
	cs := connect(t, multiVaultManager(t))

	res := callTool(t, cs, "obsidian_create_note",
		map[string]any{"vault": "A", "path": "n", "content": "hi"})
	if res.IsError {
		t.Fatalf("create in vault A failed: %s", textOf(res))
	}
	// The note exists in A...
	res = callTool(t, cs, "obsidian_read_note", map[string]any{"vault": "A", "path": "n"})
	if res.IsError || textOf(res) != "hi" {
		t.Errorf("read from A = %q (err=%v)", textOf(res), res.IsError)
	}
	// ...but not in B.
	res = callTool(t, cs, "obsidian_read_note", map[string]any{"vault": "B", "path": "n"})
	if !res.IsError {
		t.Errorf("note should not exist in vault B, got: %s", textOf(res))
	}
}

func TestListVaultsThroughMCP(t *testing.T) {
	cs := connect(t, multiVaultManager(t))
	res := callTool(t, cs, "obsidian_list_vaults", nil)
	if res.IsError {
		t.Fatalf("list_vaults errored: %s", textOf(res))
	}
	text := textOf(res)
	if !strings.Contains(text, `"name":"A"`) || !strings.Contains(text, `"name":"B"`) {
		t.Errorf("list_vaults should include A and B, got: %s", text)
	}
}

func TestFrontmatterThroughMCP(t *testing.T) {
	cs := connect(t, singleVaultManager(t))

	callTool(t, cs, "obsidian_create_note",
		map[string]any{"path": "n", "content": "---\ntitle: Old\n---\nbody\n"})

	res := callTool(t, cs, "obsidian_set_frontmatter",
		map[string]any{"path": "n", "properties": map[string]any{"tags": []any{"x", "y"}}})
	if res.IsError {
		t.Fatalf("set_frontmatter errored: %s", textOf(res))
	}

	res = callTool(t, cs, "obsidian_get_frontmatter", map[string]any{"path": "n"})
	if res.IsError {
		t.Fatalf("get_frontmatter errored: %s", textOf(res))
	}
	text := textOf(res)
	if !strings.Contains(text, `"title":"Old"`) || !strings.Contains(text, `"tags"`) {
		t.Errorf("merged frontmatter should keep title and add tags, got: %s", text)
	}

	// The body must be preserved.
	res = callTool(t, cs, "obsidian_read_note", map[string]any{"path": "n"})
	if !strings.Contains(textOf(res), "body") {
		t.Errorf("body should be preserved, got: %s", textOf(res))
	}
}

func TestNoVaultConfigured(t *testing.T) {
	cs := connect(t, obsidian.NewManager(""))
	res := callTool(t, cs, "obsidian_list_notes", nil)
	if !res.IsError {
		t.Fatal("expected an error when no vault is configured")
	}
	if !strings.Contains(textOf(res), "OBSIDIAN_VAULT") {
		t.Errorf("error should tell the user to set OBSIDIAN_VAULT, got: %s", textOf(res))
	}
}
