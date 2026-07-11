# mcp-obsidian

A [Model Context Protocol](https://modelcontextprotocol.io) server that gives an
MCP client (Claude Desktop, Claude Code, etc.) **read and write** access to your
**local** Obsidian vault. It works directly against the Markdown files on disk —
no plugin, no Obsidian API, no cloud.

Built in Go with the [official MCP Go SDK][go-sdk]. It's a sibling of
[`mcp-zotero`](https://github.com/tobyvee/mcp-zotero) and shares its conventions.

## Prerequisites

- One or more **Obsidian vaults** (folders of Markdown notes, each containing an
  `.obsidian` folder) on the local filesystem.
- `OBSIDIAN_VAULT` set to a **vault** or a **folder that contains vaults** (see
  [Configuration](#configuration)). There is no default.
- If the vault lives inside a **Cryptomator** (or similar) encrypted volume, that
  volume must be **mounted and unlocked**. When it's locked the path disappears,
  and every tool returns an actionable "unlock the vault" error instead of
  operating on stale or missing files.

## Install

### Homebrew (macOS / Linux)

```sh
brew install tobyvee/tap/mcp-obsidian
```

### From source

Requires **Go 1.25+** (or the included devcontainer):

```sh
make build      # -> ./bin/mcp-obsidian
```

## Development

```sh
make build      # host binary  -> ./bin/mcp-obsidian
make cross      # all platforms -> ./bin/mcp-obsidian-<os>-<arch>
make test       # go test -race ./...
make lint       # vet + gofmt + golangci-lint
make help       # list all targets
```

## Tools

Every tool takes an optional `vault` selector (a name from `obsidian_list_vaults`,
or a path). If the configured path holds several vaults and you don't name one,
the call returns the list to choose from. Reads return the note (or a JSON value)
verbatim; writes are gated on vault availability, confined to the vault by a
path-safety check, and return a short JSON status.

| Tool                       | Access | Description                                                        |
| -------------------------- | ------ | ------------------------------------------------------------------ |
| `obsidian_list_vaults`     | read   | List the vaults available under the configured path                |
| `obsidian_vault_info`      | read   | Vault path, whether it's unlocked/accessible, folders, note count  |
| `obsidian_list_notes`      | read   | List Markdown notes (optionally under a subfolder)                 |
| `obsidian_read_note`       | read   | Read a note's Markdown content                                     |
| `obsidian_search`          | read   | Search note contents (case-insensitive substring)                 |
| `obsidian_backlinks`       | read   | Find notes that link to a note via `[[wikilinks]]`                 |
| `obsidian_get_frontmatter` | read   | Get a note's YAML frontmatter (tags, aliases, custom fields)       |
| `obsidian_set_frontmatter` | write  | Set frontmatter properties (merge, or `replace=true`); body kept   |
| `obsidian_create_note`     | write  | Create a note (or overwrite with `overwrite=true`)                 |
| `obsidian_append_note`     | write  | Append to a note, creating it if absent (never overwrites)         |
| `obsidian_move_note`       | write  | Move / rename a note (refuses to clobber without `overwrite=true`) |
| `obsidian_delete_note`     | write  | Delete a note — to `.trash` by default, or `permanent=true`        |

### Write guardrails

- **Availability check** — no tool touches the filesystem unless the vault is
  mounted, unlocked, and has an `.obsidian` marker.
- **Path safety** — every path is relative to the vault root; absolute paths,
  `..` traversal, and symlink escapes are rejected.
- **No accidental clobber** — `create` and `move` refuse to overwrite an existing
  note unless you pass `overwrite=true`.
- **Recoverable delete** — `delete` moves notes to the vault's `.trash` folder
  unless you pass `permanent=true`.

## Configuring an MCP client

Point your client at the built binary. For Claude Desktop
(`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "obsidian": {
      "command": "/absolute/path/to/bin/mcp-obsidian",
      "env": {
        "OBSIDIAN_VAULT": "/absolute/path/to/your/vault-or-folder"
      }
    }
  }
}
```

### Configuration

| Env var          | Flag      | Default             |
| ---------------- | --------- | ------------------- |
| `OBSIDIAN_VAULT` | `--vault` | *(none — required)* |

`OBSIDIAN_VAULT` is a **vault** or a **folder that contains vaults** — there is no
default. When it points at a single vault, that vault is used. When it holds
several vaults (or is a vault that nests other vaults), a call without a `vault`
argument returns the candidate list; pass `vault` (a name from
`obsidian_list_vaults`, or a path) to pick one.

## License

[MIT](LICENSE)

[go-sdk]: https://github.com/modelcontextprotocol/go-sdk
