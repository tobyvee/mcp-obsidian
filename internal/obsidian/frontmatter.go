package obsidian

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// fmDelim is the line that opens and closes an Obsidian/YAML frontmatter block.
const fmDelim = "---"

// Frontmatter returns a note's YAML frontmatter as a JSON object (an empty
// object if the note has none).
func (v *Vault) Frontmatter(ctx context.Context, name string) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no note at %q", p)
		}
		return nil, err
	}
	fm, _, err := splitFrontmatter(content)
	if err != nil {
		return nil, fmt.Errorf("note %q has invalid frontmatter: %w", p, err)
	}
	return json.Marshal(fm)
}

// SetFrontmatter updates a note's frontmatter, leaving the body untouched. By
// default it merges props into the existing frontmatter (a JSON null value
// removes that key); if replace is true it replaces the frontmatter with props.
// Removing every key drops the frontmatter block entirely.
func (v *Vault) SetFrontmatter(ctx context.Context, name string, props map[string]any, replace bool) ([]byte, error) {
	if err := v.available(); err != nil {
		return nil, err
	}
	p := notePath(name)
	full, err := v.resolve(p)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no note at %q", p)
		}
		return nil, err
	}
	existing, body, err := splitFrontmatter(content)
	if err != nil {
		return nil, fmt.Errorf("note %q has invalid frontmatter: %w", p, err)
	}

	merged := map[string]any{}
	if !replace {
		for k, val := range existing {
			merged[k] = val
		}
	}
	for k, val := range props {
		if val == nil {
			delete(merged, k)
		} else {
			merged[k] = val
		}
	}

	out, err := composeNote(merged, body)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(full, out, 0o644); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"status":      "frontmatter updated",
		"path":        p,
		"frontmatter": merged,
	})
}

// splitFrontmatter separates a note's YAML frontmatter from its body. It returns
// an always-non-nil map (empty when there's no frontmatter) and the body text.
// A note has frontmatter only when its first line is exactly "---" and a later
// line is exactly "---"; anything else is treated as all-body.
func splitFrontmatter(content []byte) (map[string]any, string, error) {
	s := string(content)
	nl := strings.IndexByte(s, '\n')
	if nl == -1 || strings.TrimRight(s[:nl], "\r") != fmDelim {
		return map[string]any{}, s, nil
	}
	rest := s[nl+1:]

	for offset := 0; ; {
		lineEnd := strings.IndexByte(rest[offset:], '\n')
		var line string
		var next int
		if lineEnd == -1 {
			line, next = rest[offset:], len(rest)
		} else {
			line, next = rest[offset:offset+lineEnd], offset+lineEnd+1
		}
		if strings.TrimRight(line, "\r") == fmDelim {
			fm := map[string]any{}
			if yamlPart := rest[:offset]; strings.TrimSpace(yamlPart) != "" {
				if err := yaml.Unmarshal([]byte(yamlPart), &fm); err != nil {
					return nil, "", err
				}
				if fm == nil { // e.g. the YAML was only comments
					fm = map[string]any{}
				}
			}
			return fm, rest[next:], nil
		}
		if lineEnd == -1 {
			// No closing delimiter — treat the whole file as body.
			return map[string]any{}, s, nil
		}
		offset = next
	}
}

// composeNote renders frontmatter + body back into a note. With no frontmatter
// it returns the body unchanged (no block is written).
func composeNote(fm map[string]any, body string) ([]byte, error) {
	if len(fm) == 0 {
		return []byte(body), nil
	}
	y, err := yaml.Marshal(fm)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(fmDelim + "\n")
	buf.Write(y) // yaml.Marshal already ends with a newline
	buf.WriteString(fmDelim + "\n")
	buf.WriteString(body)
	return buf.Bytes(), nil
}
