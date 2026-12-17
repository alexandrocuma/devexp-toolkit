package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"go.yaml.in/yaml/v3"

	"devexp/internal/fsutil"
	"devexp/internal/ui"
)

// ── Pi ────────────────────────────────────────────────────────────────────────
//
// Pi implements the Agent Skills specification: a skill is a directory holding
// SKILL.md, the shape Claude Code uses, so the install is InstallClaude's copy
// with SKILL.md checked and its agent references repointed on the way through.
//
// What Pi does with the file, read from Pi 1.10 (core/skills.js,
// utils/frontmatter.js):
//
//   - Front matter starts at a leading `---` and ends at the first line that
//     starts with `---`; it is parsed as YAML. A block that does not parse
//     drops the skill.
//   - `description` must be a non-empty string, at most 1024 characters. A
//     skill without one is dropped without a word.
//   - The name (front matter `name`, else the directory) must be lowercase
//     letters, digits and single hyphens, not at either end, at most 64
//     characters. A bad one is only a warning in Pi, but it is the name the
//     user types after /skill:, so devexp holds its sources to it.
//   - `allowed-tools` is parsed and ignored, and nothing in the body is
//     substituted: arguments after /skill:<name> are appended as text.
//
// devexp refuses anything Pi would drop or warn about, so an installed skill
// is always one Pi lists cleanly. A repo-level test holds the sources to it.

const (
	piMaxSkillName        = 64
	piMaxSkillDescription = 1024
)

var piSkillNameRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// piClaudeAgentRefRe matches a reference to an installed Claude Code agent
// file — the same form kimiClaudeAgentRefRe rewrites. `~/.claude/agent-memory`
// is left alone: agent memory is shared across CLIs on purpose.
var piClaudeAgentRefRe = regexp.MustCompile(`~/\.claude/agents/([a-z0-9][a-z0-9-]*\.md)`)

// splitPiFrontmatter applies Pi's rule: the content (BOM stripped, newlines
// normalised) must start with `---`, and the block ends at the first `\n---`.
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
	return normalized[start:end], normalized[end+4:], true
}

// CheckPiSkill validates a SKILL.md the way Pi reads it. dir is the skill's
// directory name. Exported for the repo-level test that holds every shipped
// skill to it.
func CheckPiSkill(content, dir string) error {
	fm, body, ok := splitPiFrontmatter(content)
	if !ok {
		return fmt.Errorf("no front matter block — Pi needs one with a description, or it drops the skill")
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(fm), &parsed); err != nil {
		return fmt.Errorf("front matter is not valid YAML, so Pi drops the skill: %w", err)
	}
	desc, isString := parsed["description"].(string)
	if !isString || strings.TrimSpace(desc) == "" {
		return fmt.Errorf("no description — Pi drops a skill without one")
	}
	// Pi measures a JavaScript string, so the limit is in UTF-16 code units.
	if n := len(utf16.Encode([]rune(desc))); n > piMaxSkillDescription {
		return fmt.Errorf("description is %d characters; Pi allows %d", n, piMaxSkillDescription)
	}
	name := dir
	if v, present := parsed["name"]; present {
		s, isStr := v.(string)
		if !isStr || s == "" {
			return fmt.Errorf("name is not a string")
		}
		name = s
	}
	if name != dir {
		return fmt.Errorf("name %q does not match the directory %q", name, dir)
	}
	if len(name) > piMaxSkillName {
		return fmt.Errorf("name %q is longer than %d characters", name, piMaxSkillName)
	}
	if !piSkillNameRe.MatchString(name) {
		return fmt.Errorf("name %q is not lowercase letters, digits and single hyphens", name)
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("body is empty")
	}
	return nil
}

// transformSkillForPi checks a SKILL.md and repoints its references to Claude
// Code's installed agents at the Pi copies. Only the body is rewritten; the
// front matter is copied byte for byte.
func transformSkillForPi(content, name, agentsRef string) (string, error) {
	if err := CheckPiSkill(content, name); err != nil {
		return "", err
	}
	return piClaudeAgentRefRe.ReplaceAllString(content, filepath.ToSlash(agentsRef)+"/$1"), nil
}

// InstallPi copies each skill directory into targetDir/<name>/ with SKILL.md
// checked for Pi and rewritten. agentsRef is how the installed agents are
// named in a body (the tilde form with Pi's default root). Returns the
// installed skill dirnames (including in dryRun mode), so callers can diff
// against a manifest to detect stale skills.
func InstallPi(srcDir, targetDir, agentsRef string, disabled []string, dryRun bool) ([]string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, err
	}
	var installed []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		skillDir := filepath.Join(srcDir, name)
		skillFile := filepath.Join(skillDir, "SKILL.md")
		if _, err := os.Stat(skillFile); err != nil {
			continue
		}
		if isDisabled(name, disabled) {
			ui.Skipped(name, "disabled in devexp.config.json")
			continue
		}
		content, err := os.ReadFile(skillFile)
		if err != nil {
			return installed, err
		}
		// Checked before anything is copied, so a skill Pi would refuse never
		// leaves a half-written directory behind.
		transformed, err := transformSkillForPi(string(content), name, agentsRef)
		if err != nil {
			ui.Warn(fmt.Sprintf("skill %s: %v — not installed for Pi", name, err))
			continue
		}

		destDir := filepath.Join(targetDir, name)
		if fsutil.IsSymlink(destDir) {
			warnSymlinked(destDir)
			installed = append(installed, name)
			continue
		}
		subst := func(rel string, original []byte) ([]byte, error) {
			if rel == "SKILL.md" {
				return []byte(transformed), nil
			}
			return original, nil
		}
		kept, err := copyDir(skillDir, destDir, dryRun, subst)
		if err != nil {
			// As for Kimi: a destination copyDir created is devexp's, so the
			// name goes back with the error.
			if _, statErr := os.Lstat(destDir); statErr == nil {
				installed = append(installed, name)
			}
			return installed, err
		}
		if dryRun {
			ui.DryRun(fmt.Sprintf("transform + write %s/", destDir))
		} else if !slices.Contains(kept, filepath.Join(destDir, "SKILL.md")) {
			ui.Added(fmt.Sprintf("%s/SKILL.md", name))
		}
		installed = append(installed, name)
	}
	return installed, nil
}
