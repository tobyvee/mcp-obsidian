// Command mcp-obsidian is a Model Context Protocol server that exposes the
// user's local Obsidian vault (Markdown files on disk) to MCP clients. It speaks
// MCP over stdio and reads and writes the vault directly on the filesystem.
//
// The vault typically lives inside a Cryptomator volume, so every tool first
// checks that the vault is mounted and unlocked and, if not, returns an
// actionable error rather than failing the RPC.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tobyvee/mcp-obsidian/internal/obsidian"
	"github.com/tobyvee/mcp-obsidian/internal/tools"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	vaultPath := flag.String("vault", os.Getenv("OBSIDIAN_VAULT"),
		"path to your Obsidian vault, or a folder that contains vaults (env OBSIDIAN_VAULT)")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	manager := obsidian.NewManager(*vaultPath)

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-obsidian",
		Version: version,
	}, nil)
	tools.Register(server, manager)

	// Log to stderr; stdout is reserved for the MCP protocol.
	log.SetOutput(os.Stderr)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp-obsidian: %v", err)
	}
}
