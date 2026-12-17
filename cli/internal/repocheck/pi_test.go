package repocheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devexp/internal/hooks"
	"devexp/internal/skills"
)

// TestSkills_LoadCleanlyInPi holds every shipped skill to what Pi reads. The
// Pi install refuses a skill that fails, so one that slips through here is a
// skill that silently goes missing for every Pi user.
func TestSkills_LoadCleanlyInPi(t *testing.T) {
	entries, err := os.ReadDir(root("skills"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		content, err := os.ReadFile(root("skills", e.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		if err := skills.CheckPiSkill(string(content), e.Name()); err != nil {
			t.Errorf("skills/%s/SKILL.md: %v.\n  Fix: Pi would drop or misname this skill; keep its front matter within the Agent Skills rules.", e.Name(), err)
		}
	}
}

// TestHooks_PiEntryAndBlocks checks what the Pi hook install depends on: the
// entry it copies carries the header that marks it as devexp's (without it
// a re-install refuses its own file), and every pi block that switches a hook
// off says why.
func TestHooks_PiEntryAndBlocks(t *testing.T) {
	entry := readFile(t, "hooks", "pi", "devexp-extension.js")
	if lines := strings.SplitN(entry, "\n", 3); len(lines) < 2 || lines[0] != "/**" || !strings.HasPrefix(lines[1], " * devexp-extension.js — ") {
		t.Errorf("hooks/pi/devexp-extension.js must open with its devexp header (/** then \" * devexp-extension.js — …\").")
	}
	if _, err := os.Stat(root("hooks", "pi", "index.js")); err == nil {
		t.Error("hooks/pi/index.js must not exist: the installed devexp/ directory would then load as a second Pi extension")
	}
	for _, h := range loadRegistry(t) {
		spec, ok := h.Target(hooks.TargetPi)
		if !ok {
			continue
		}
		if spec.Enabled != nil && !*spec.Enabled && spec.Reason == "" {
			t.Errorf("hooks/registry.json: %q has pi.enabled = false with no reason.", h.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(root("hooks", "opencode"), "package.json")); err != nil {
		t.Errorf("hooks/opencode/package.json is installed into the Pi extension too: %v", err)
	}
}
