package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"devexp/internal/fsutil"
	"devexp/internal/ui"
)

// ── Pi ────────────────────────────────────────────────────────────────────────
//
// Pi has no agents of its own. A subagent extension supplies them — Pi ships
// one as an example (examples/extensions/subagent), and users run that or
// their own variant of it. The convention all of them read is
// <root>/agents/<name>.md with front matter, parsed by Pi's parseFrontmatter:
//
//   - `name` and `description` must both be strings, or the file is skipped.
//   - `tools` is a comma-separated string or a list of Pi tool names, passed to
//     the child pi process as --tools, which *replaces* its tool selection.
//   - `model` is passed as --model.
//   - The body is appended to the child's system prompt
//     (--append-system-prompt), never substituted into.
//
// devexp's own skills do not need any of that: they read an agent file and
// follow it in the current session, they never delegate by name (agents/
// README.md). So these files are useful with no extension at all, and
// delegation to them works once one is installed.

var piNameRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// piToolMap maps Claude Code tool names onto Pi's built-in tools. Skill maps
// onto read, because that is how Pi loads a skill: the model reads its
// SKILL.md. A name absent from the map has no Pi equivalent and is dropped
// and reported: Agent (Pi has no built-in delegation, and devexp does not
// choose one for the user), the web tools, and the todo tools.
//
// Every name is listed, including the ones that only change case, so nothing
// passes through by accident of spelling.
var piToolMap = map[string]string{
	"Read":  "read",
	"Write": "write",
	"Edit":  "edit",
	"Bash":  "bash",
	"Grep":  "grep",
	"Glob":  "find",
	"LS":    "ls",
	"Skill": "read",
}

// piTools maps Claude tool names onto Pi's, in declaration order, without
// duplicates. dropped lists the names with no Pi equivalent. An `mcp__…` name
// passes through: --tools accepts MCP tool names and patterns, and which
// exist depends on the user's servers.
func piTools(claude []string) (tools, dropped []string) {
	seen := map[string]bool{}
	for _, name := range claude {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		mapped, ok := piToolMap[name]
		if !ok && strings.HasPrefix(name, "mcp__") {
			mapped, ok = name, true
		}
		if !ok {
			dropped = append(dropped, name)
			continue
		}
		if seen[mapped] {
			continue
		}
		seen[mapped] = true
		tools = append(tools, mapped)
	}
	return tools, dropped
}

// splitPiFrontmatter applies Pi's rule (utils/frontmatter.js): the content,
// BOM stripped and newlines normalised, must start with `---`, and the block
// ends at the first `\n---`. The body is what follows that line.
func splitPiFrontmatter(content string) (fm, body string, ok bool) {
	normalized := strings.TrimPrefix(content, "\ufeff")
	normalized = strings.ReplaceAll(normalized, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if !strings.HasPrefix(normalized, "---") {
		return "", "", false
	}
	end := strings.Index(normalized[3:], "\n---")
	if end < 0 {
		return "", "", false
	}
	end += 3
	start := min(4, end)
	rest := normalized[end+4:]
	// The rest of the closing fence line is not body.
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[i+1:]
	} else {
		rest = ""
	}
	return normalized[start:end], rest, true
}

// transformForPi rewrites one agent file for Pi and returns it with the
// Claude tool names that had no Pi equivalent. model, when set, is written as
// the agent's model; otherwise none is written and the user's Pi setup
// decides. agentsRef is how installed agents are named in a body.
func transformForPi(content, fallbackName, agentsRef, model string) (out string, name string, dropped []string, err error) {
	fm, body, ok := splitPiFrontmatter(content)
	if !ok {
		return "", "", nil, fmt.Errorf("no front matter block — a Pi subagent needs a name and a description")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(fm), &doc); err != nil {
		return "", "", nil, fmt.Errorf("front matter is not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", "", nil, fmt.Errorf("front matter is not a mapping")
	}
	m := doc.Content[0]

	name = fallbackName
	var description *yaml.Node
	var tools []string
	hasTools := false
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, val := m.Content[i], m.Content[i+1]
		switch key.Value {
		case "name":
			name = strings.TrimSpace(val.Value)
		case "description":
			if val.Kind != yaml.ScalarNode || strings.TrimSpace(val.Value) == "" {
				return "", "", nil, fmt.Errorf("description is empty — a Pi subagent needs one")
			}
			description = val
		case "tools":
			list, err := parseStringList(val)
			if err != nil {
				return "", "", nil, fmt.Errorf("tools: %w", err)
			}
			tools, hasTools = list, true
		}
	}
	if description == nil {
		return "", "", nil, fmt.Errorf("no description — a Pi subagent needs one")
	}
	if !piNameRe.MatchString(name) {
		return "", "", nil, fmt.Errorf("name %q is not kebab-case", name)
	}
	if strings.TrimSpace(body) == "" {
		return "", "", nil, fmt.Errorf("body is empty")
	}

	// Built key by key: only what a Pi subagent reads is written, so nobody
	// reads an installed file and assumes `color` or `memory` does something.
	outMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	outMap.Content = append(outMap.Content, scalar("name"), scalar(name), scalar("description"), description)
	if hasTools {
		var mapped []string
		mapped, dropped = piTools(tools)
		if len(mapped) == 0 {
			// --tools with nothing left would hand the child no tools at all.
			return "", "", dropped, fmt.Errorf("none of its tools (%s) has a Pi equivalent, which would install an agent that can do nothing", strings.Join(tools, ", "))
		}
		outMap.Content = append(outMap.Content, scalar("tools"), scalar(strings.Join(mapped, ", ")))
	}
	if model != "" {
		outMap.Content = append(outMap.Content, scalar("model"), scalar(model))
	}
	encoded, err := yaml.Marshal(outMap)
	if err != nil {
		return "", "", dropped, fmt.Errorf("encode front matter: %w", err)
	}
	rewritten := kimiClaudeAgentRefRe.ReplaceAllString(body, filepath.ToSlash(agentsRef)+"/$1")
	return "---\n" + string(encoded) + "---\n" + rewritten, name, dropped, nil
}

// InstallPi transforms agent files for Pi and writes them to targetDir as
// <name>.md. agentsRef is how installed agents are named inside a body; model
// is written into every agent when set. Returns the filenames installed
// (including in dryRun mode), for the manifest.
func InstallPi(srcDir, targetDir, agentsRef, model string, disabled []string, dryRun bool) ([]string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		file := entry.Name()
		if file == "README.md" {
			continue
		}
		agentName := strings.TrimSuffix(file, ".md")
		if isDisabled(agentName, disabled) {
			ui.Skipped(file, "disabled in devexp.config.json")
			continue
		}
		content, err := os.ReadFile(filepath.Join(srcDir, file))
		if err != nil {
			return out, err
		}
		transformed, name, dropped, err := transformForPi(string(content), agentName, agentsRef, model)
		if err != nil {
			ui.Warn(fmt.Sprintf("transform %s: %v", file, err))
			continue
		}
		if len(dropped) > 0 {
			ui.Warn(fmt.Sprintf("%s: Pi has no equivalent for %s, so %s dropped from its tools",
				file, strings.Join(dropped, ", "), pluralWere(len(dropped))))
		}
		// The installed file is named after the agent, which is what a
		// subagent extension looks it up by.
		destFile := name + ".md"
		dest := filepath.Join(targetDir, destFile)
		if keepSymlinkedEntry(dest) {
			out = append(out, destFile)
			continue
		}
		if dryRun {
			ui.DryRun(fmt.Sprintf("transform + write %s", dest))
			out = append(out, destFile)
			continue
		}
		if err := os.MkdirAll(targetDir, 0755); err != nil {
			return out, err
		}
		existing, readErr := os.ReadFile(dest)
		if readErr == nil && string(existing) == transformed {
			out = append(out, destFile)
			continue
		}
		if err := fsutil.WriteFileAtomic(dest, []byte(transformed), 0644); err != nil {
			return out, err
		}
		if readErr == nil {
			ui.Updated(destFile)
		} else {
			ui.Added(destFile)
		}
		out = append(out, destFile)
	}
	return out, nil
}
