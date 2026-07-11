// Package tools registers the Obsidian MCP tools on an mcp.Server. Each tool is
// a thin wrapper that resolves a vault (via the obsidian.Manager) and calls a
// vault method: it takes typed input, performs the (availability-checked,
// path-safe) filesystem operation, and returns the result as text content.
// Reads return the note (or a JSON value) verbatim; writes return a short JSON
// status.
//
// Every tool accepts an optional "vault" selector. When it's omitted the Manager
// uses the configured vault, the sole discovered vault, or — if several exist —
// returns a message asking which to use.
package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tobyvee/mcp-obsidian/internal/obsidian"
)

// Register adds every Obsidian tool to server, backed by manager.
func Register(server *mcp.Server, manager *obsidian.Manager) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_list_vaults",
		Description: "List the Obsidian vaults available under the configured path (each a " +
			"folder with an .obsidian marker). Use this to discover vault names to pass as the " +
			"'vault' argument of other tools.",
	}, listVaults(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_vault_info",
		Description: "Report a vault's path, whether it is currently accessible (the Cryptomator " +
			"volume is mounted and unlocked), its top-level folders, and note count.",
	}, vaultInfo(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_list_notes",
		Description: "List Markdown notes in a vault (recursively) as paths relative to the vault " +
			"root, sorted. Optionally restrict to a subfolder.",
	}, listNotes(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "obsidian_read_note",
		Description: "Read a note's Markdown content, given its path relative to the vault root.",
	}, readNote(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_search",
		Description: "Search note contents for a case-insensitive substring; returns matching " +
			"notes with their matching line numbers and text.",
	}, search(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_backlinks",
		Description: "Find notes that link to the given note via [[wikilinks]] (incoming " +
			"backlinks), returning each linking note with the lines that contain the link.",
	}, backlinks(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_get_frontmatter",
		Description: "Get a note's YAML frontmatter (its properties: tags, aliases, and any custom " +
			"fields) as a JSON object; an empty object if the note has none.",
	}, getFrontmatter(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_set_frontmatter",
		Description: "Set a note's YAML frontmatter properties, leaving the body untouched. Merges " +
			"by default (a null value removes a key); pass replace=true to replace all properties.",
	}, setFrontmatter(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_create_note",
		Description: "Create a note with the given content, creating parent folders as needed. " +
			"Refuses to overwrite an existing note unless overwrite=true.",
	}, createNote(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_append_note",
		Description: "Append text to the end of a note, creating it if it doesn't exist. Never " +
			"overwrites existing content.",
	}, appendNote(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_move_note",
		Description: "Move or rename a note. Refuses to overwrite an existing destination unless " +
			"overwrite=true.",
	}, moveNote(manager))

	mcp.AddTool(server, &mcp.Tool{
		Name: "obsidian_delete_note",
		Description: "Delete a note. By default it is moved to the vault's .trash folder " +
			"(recoverable); pass permanent=true to remove it outright.",
	}, deleteNote(manager))
}

func listVaults(m *obsidian.Manager) mcp.ToolHandlerFor[struct{}, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return result(m.ListVaults(ctx))
	}
}

// VaultInfoInput is the input for obsidian_vault_info.
type VaultInfoInput struct {
	Vault string `json:"vault,omitempty" jsonschema:"which vault to report on — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
}

func vaultInfo(m *obsidian.Manager) mcp.ToolHandlerFor[VaultInfoInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in VaultInfoInput) (*mcp.CallToolResult, any, error) {
		return result(m.Info(ctx, in.Vault))
	}
}

// ListNotesInput is the input for obsidian_list_notes.
type ListNotesInput struct {
	Vault     string `json:"vault,omitempty" jsonschema:"which vault to list — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Subfolder string `json:"subfolder,omitempty" jsonschema:"restrict the listing to this subfolder, relative to the vault root; omit to list the whole vault"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum number of notes to return (default: no limit)"`
}

func listNotes(m *obsidian.Manager) mcp.ToolHandlerFor[ListNotesInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListNotesInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.List(ctx, in.Subfolder, in.Limit))
	}
}

// ReadNoteInput is the input for obsidian_read_note.
type ReadNoteInput struct {
	Vault string `json:"vault,omitempty" jsonschema:"which vault to read from — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path  string `json:"path" jsonschema:"the note path relative to the vault root (the .md extension may be omitted)"`
}

func readNote(m *obsidian.Manager) mcp.ToolHandlerFor[ReadNoteInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ReadNoteInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Read(ctx, in.Path))
	}
}

// SearchInput is the input for obsidian_search.
type SearchInput struct {
	Vault string `json:"vault,omitempty" jsonschema:"which vault to search — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Query string `json:"query" jsonschema:"the text to find (case-insensitive substring match over note contents)"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of matching notes to return (default: no limit)"`
}

func search(m *obsidian.Manager) mcp.ToolHandlerFor[SearchInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Search(ctx, in.Query, in.Limit))
	}
}

// BacklinksInput is the input for obsidian_backlinks.
type BacklinksInput struct {
	Vault string `json:"vault,omitempty" jsonschema:"which vault the note is in — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path  string `json:"path" jsonschema:"the target note whose backlinks to find, relative to the vault root (the .md extension may be omitted)"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of linking notes to return (default: no limit)"`
}

func backlinks(m *obsidian.Manager) mcp.ToolHandlerFor[BacklinksInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in BacklinksInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Backlinks(ctx, in.Path, in.Limit))
	}
}

// GetFrontmatterInput is the input for obsidian_get_frontmatter.
type GetFrontmatterInput struct {
	Vault string `json:"vault,omitempty" jsonschema:"which vault the note is in — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path  string `json:"path" jsonschema:"the note path relative to the vault root (the .md extension may be omitted)"`
}

func getFrontmatter(m *obsidian.Manager) mcp.ToolHandlerFor[GetFrontmatterInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in GetFrontmatterInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Frontmatter(ctx, in.Path))
	}
}

// SetFrontmatterInput is the input for obsidian_set_frontmatter.
type SetFrontmatterInput struct {
	Vault      string         `json:"vault,omitempty" jsonschema:"which vault the note is in — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path       string         `json:"path" jsonschema:"the note path relative to the vault root (the .md extension may be omitted)"`
	Properties map[string]any `json:"properties" jsonschema:"the frontmatter properties to set (e.g. tags, aliases, custom fields); a null value removes that property"`
	Replace    bool           `json:"replace,omitempty" jsonschema:"if true, replace all frontmatter with these properties; if false (default), merge into the existing frontmatter"`
}

func setFrontmatter(m *obsidian.Manager) mcp.ToolHandlerFor[SetFrontmatterInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in SetFrontmatterInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.SetFrontmatter(ctx, in.Path, in.Properties, in.Replace))
	}
}

// CreateNoteInput is the input for obsidian_create_note.
type CreateNoteInput struct {
	Vault     string `json:"vault,omitempty" jsonschema:"which vault to write to — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path      string `json:"path" jsonschema:"the note path relative to the vault root (the .md extension may be omitted)"`
	Content   string `json:"content" jsonschema:"the Markdown content to write"`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"if true, replace an existing note at this path; if false (default), fail when one exists"`
}

func createNote(m *obsidian.Manager) mcp.ToolHandlerFor[CreateNoteInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CreateNoteInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Create(ctx, in.Path, in.Content, in.Overwrite))
	}
}

// AppendNoteInput is the input for obsidian_append_note.
type AppendNoteInput struct {
	Vault   string `json:"vault,omitempty" jsonschema:"which vault to write to — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path    string `json:"path" jsonschema:"the note path relative to the vault root (the .md extension may be omitted)"`
	Content string `json:"content" jsonschema:"the Markdown text to append to the end of the note"`
}

func appendNote(m *obsidian.Manager) mcp.ToolHandlerFor[AppendNoteInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in AppendNoteInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Append(ctx, in.Path, in.Content))
	}
}

// MoveNoteInput is the input for obsidian_move_note.
type MoveNoteInput struct {
	Vault     string `json:"vault,omitempty" jsonschema:"which vault the note is in — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	From      string `json:"from" jsonschema:"the current note path, relative to the vault root"`
	To        string `json:"to" jsonschema:"the destination note path, relative to the vault root"`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"if true, replace an existing note at the destination; if false (default), fail when one exists"`
}

func moveNote(m *obsidian.Manager) mcp.ToolHandlerFor[MoveNoteInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in MoveNoteInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Move(ctx, in.From, in.To, in.Overwrite))
	}
}

// DeleteNoteInput is the input for obsidian_delete_note.
type DeleteNoteInput struct {
	Vault     string `json:"vault,omitempty" jsonschema:"which vault the note is in — a name from obsidian_list_vaults, or a path; optional if the server has a single vault"`
	Path      string `json:"path" jsonschema:"the note path relative to the vault root"`
	Permanent bool   `json:"permanent,omitempty" jsonschema:"if true, remove the note outright; if false (default), move it to the vault's .trash folder"`
}

func deleteNote(m *obsidian.Manager) mcp.ToolHandlerFor[DeleteNoteInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in DeleteNoteInput) (*mcp.CallToolResult, any, error) {
		v, err := m.Resolve(in.Vault)
		if err != nil {
			return result(nil, err)
		}
		return result(v.Delete(ctx, in.Path, in.Permanent))
	}
}

// result adapts a (body, err) vault call into a tool result. A vault error is
// surfaced to the model as an error result (IsError) rather than a protocol
// error, so the model can read the message and, e.g., prompt the user to unlock
// the Cryptomator vault or pick which vault to use.
func result(body []byte, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
		}, nil, nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}, nil, nil
}
