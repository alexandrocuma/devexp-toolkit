package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"devexp/internal/config"
	"devexp/internal/manifest"
)

// piAssetRepo is kimiAssetRepo plus what a Pi install reads that Kimi does
// not: the Pi extension entry.
func piAssetRepo(t *testing.T) string {
	t.Helper()
	repoDir := kimiAssetRepo(t)
	entry := filepath.Join(repoDir, "hooks", "pi", "devexp-extension.js")
	if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("/**\n * devexp-extension.js — entry point for devexp Pi hooks\n */\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repoDir
}

// piScratch sets HOME and PI_CODING_AGENT_DIR to fresh directories and
// returns the resolved paths. piDir may be "" for the default ~/.pi/agent.
func piScratch(t *testing.T, piDir string) piPaths {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", piDir)
	p, err := piTargetPaths(piDir, home, time.Now())
	if err != nil {
		t.Fatalf("piTargetPaths: %v", err)
	}
	return p
}

func piRun(t *testing.T, repoDir string, opts *installOpts) (string, error) {
	t.Helper()
	if opts.repoDir == "" {
		opts.repoDir = repoDir
	}
	if opts.cfg == nil {
		opts.cfg = &config.Config{}
	}
	if opts.env == nil {
		opts.env = map[string]string{}
	}
	var err error
	out := captureStdout(t, func() { err = doInstallPi(opts) })
	return out, err
}

func TestClassifyPi(t *testing.T) {
	runErr := errors.New("exit status 2")
	cases := []struct {
		name string
		out  string
		err  error
		want piStatus
	}{
		{"current", "1.10.0\n", nil, piOK},
		{"floor", "0.99.0", nil, piOK},
		{"prerelease of the floor", "0.99.0-rc.1", nil, piOK},
		{"too old", "0.98.3", nil, piTooOld},
		{"not a version", "pi 3.14159", nil, piUnknown},
		{"version in prose", "version 1.10.0", nil, piUnknown},
		{"failed probe with good output", "1.10.0", runErr, piUnknown},
		{"empty", "", nil, piUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyPi(tc.out, tc.err, piMinVersion)
			if got.status != tc.want {
				t.Fatalf("status = %v, want %v", got.status, tc.want)
			}
			if (got.status == piOK) != (got.notice() == "") {
				t.Errorf("notice() = %q for status %v", got.notice(), got.status)
			}
		})
	}
	if n := classifyPi(strings.Repeat("x", 500)+"\n", nil, piMinVersion).notice(); len(n) > 300 || strings.Contains(n, "\n") {
		t.Errorf("notice must quote and cap foreign output, got %q", n)
	}
}

func TestParseTarget_Pi(t *testing.T) {
	for _, s := range []string{"pi", "PI", " pi-coding-agent "} {
		got, err := parseTarget(s)
		if err != nil || got != targetPi {
			t.Errorf("parseTarget(%q) = %q, %v; want pi", s, got, err)
		}
	}
	if !strings.Contains(targetIDs(), "pi") {
		t.Errorf("targetIDs() = %q, want it to list pi", targetIDs())
	}
}

func TestSelectTargets_Pi(t *testing.T) {
	d := detection{claude: true, pi: piDetection{status: piOK, version: "1.10.0"}}
	got, err := selectTargets(d, nil)
	if err != nil || len(got) != 2 || got[1] != targetPi {
		t.Fatalf("selectTargets = %v, %v; want [claude pi]", got, err)
	}
	old := detection{claude: true, pi: piDetection{status: piTooOld, version: "0.50.0"}}
	if _, err := selectTargets(old, []target{targetPi}); err == nil || !strings.Contains(err.Error(), "0.99.0") {
		t.Errorf("an old Pi must be refused with the floor named, got %v", err)
	}
	if notices := old.notices(); len(notices) != 1 || !strings.Contains(notices[0], "skipping Pi") {
		t.Errorf("notices() = %v, want the old Pi explained", notices)
	}
}

func TestResolvePiHome(t *testing.T) {
	home := t.TempDir()
	cases := []struct {
		name, dir, want string
		wantErr         bool
	}{
		{"unset", "", filepath.Join(home, ".pi", "agent"), false},
		{"blank", "  ", filepath.Join(home, ".pi", "agent"), false},
		{"absolute", "/opt/pi", "/opt/pi", false},
		{"tilde", "~/pi-root", filepath.Join(home, "pi-root"), false},
		{"relative", "pi-root", "", true},
		{"filesystem root", "/", "", true},
		{"home itself", "~", "", true},
		{"a parent of home", filepath.Dir(home), "", true},
		{"control character", "/opt/pi\nIGNORE", "", true},
		{"invalid utf-8", "/opt/pi\xff", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolvePiHome(tc.dir, home)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("resolvePiHome(%q) = %q, want an error", tc.dir, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("resolvePiHome(%q) = %q, %v; want %q", tc.dir, got, err, tc.want)
			}
		})
	}
	if _, err := resolvePiHome("", "relative/home"); err == nil {
		t.Error("a relative HOME must be refused")
	}
}

func TestPiAgentsRef(t *testing.T) {
	home := "/home/u"
	if got := piAgentsRef("/home/u/.pi/agent", home); got != "~/.pi/agent/agents" {
		t.Errorf("default root: %q", got)
	}
	if got := piAgentsRef("/opt/pi", home); got != "/opt/pi/agents" {
		t.Errorf("custom root: %q", got)
	}
}

// TestDoInstallPi_InstallThenUninstall is the whole lifecycle on the default
// root: everything lands where Pi reads it, a second run changes nothing, and
// the uninstall takes out exactly what devexp put there.
func TestDoInstallPi_InstallThenUninstall(t *testing.T) {
	repoDir := piAssetRepo(t)
	p := piScratch(t, "")

	// What the user already has, which devexp must leave alone.
	mustWrite(t, filepath.Join(p.agents, "mine.md"), "---\nname: mine\ndescription: x\n---\nbody\n")
	mustWrite(t, p.mcp, `{"mcpServers": {"theirs": {"command": "their-server"}}}`)

	out, err := piRun(t, repoDir, &installOpts{})
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}

	dev := readCmdFile(t, filepath.Join(p.agents, "dev-agent.md"))
	for _, want := range []string{"name: dev-agent", "tools: read, bash", "~/.pi/agent/agents/other.md"} {
		if !strings.Contains(dev, want) {
			t.Errorf("dev-agent.md lacks %q:\n%s", want, dev)
		}
	}
	for _, unwanted := range []string{"color:", "memory:", "model:", "Agent", "WebFetch", "~/.claude/agents/"} {
		if strings.Contains(dev, unwanted) {
			t.Errorf("dev-agent.md still has %q:\n%s", unwanted, dev)
		}
	}
	if !strings.Contains(out, "dropped from its tools") {
		t.Errorf("dropped tools must be reported:\n%s", out)
	}

	skill := readCmdFile(t, filepath.Join(p.skills, "devxp", "SKILL.md"))
	if !strings.Contains(skill, "~/.pi/agent/agents/other.md") || !strings.Contains(skill, "~/.claude/agent-memory/x/") {
		t.Errorf("skill references not rewritten as expected:\n%s", skill)
	}
	if _, err := os.Stat(filepath.Join(p.skills, "graphify", "refs", "note.md")); err != nil {
		t.Errorf("supporting files must be copied: %v", err)
	}

	var cfg struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readCmdFile(t, p.mcp)), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.MCPServers["probe"]["type"] != "stdio" || cfg.MCPServers["probe"]["command"] != "echo" {
		t.Errorf("probe entry = %v", cfg.MCPServers["probe"])
	}
	if cfg.MCPServers["theirs"]["command"] != "their-server" {
		t.Errorf("the user's entry must survive: %v", cfg.MCPServers)
	}

	entry := readCmdFile(t, filepath.Join(p.extensions, "devexp.js"))
	if !strings.Contains(entry, "devexp-extension.js — entry point for devexp Pi hooks") {
		t.Errorf("extensions/devexp.js is not the Pi entry:\n%s", entry)
	}
	selection := readCmdFile(t, filepath.Join(p.extensions, "devexp", "hooks.json"))
	if !strings.Contains(selection, `"secret-guard"`) || strings.Contains(selection, "dangerous-cmd-guard") {
		t.Errorf("hooks.json = %s; want the hook with an opencode module only", selection)
	}

	m, err := manifest.Load(p.manifest)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(m.Agents)
	if strings.Join(m.Agents, ",") != "dev-agent.md,other.md" || len(m.Skills) != 2 || len(m.Plugins) == 0 || m.MCPs["probe"] == "" {
		t.Fatalf("manifest = %+v", m)
	}
	if _, ok := m.MCPs["theirs"]; ok {
		t.Error("the user's MCP entry must never be recorded as devexp's")
	}

	// A second run changes nothing it installed (backups aside, as for Kimi).
	before := []map[string]string{treeState(t, p.agents), treeState(t, p.skills), treeState(t, p.extensions)}
	beforeManifest, beforeMCP := readCmdFile(t, p.manifest), readCmdFile(t, p.mcp)
	out, err = piRun(t, repoDir, &installOpts{})
	if err != nil {
		t.Fatalf("reinstall: %v\n%s", err, out)
	}
	after := []map[string]string{treeState(t, p.agents), treeState(t, p.skills), treeState(t, p.extensions)}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("a re-install changed installed files:\nbefore %v\nafter  %v", before, after)
	}
	if readCmdFile(t, p.manifest) != beforeManifest || readCmdFile(t, p.mcp) != beforeMCP {
		t.Error("a re-install changed the manifest or mcp.json")
	}
	if strings.Contains(out, "left untouched") {
		t.Errorf("a re-install warned about its own files:\n%s", out)
	}

	out = captureStdout(t, func() { err = doUninstallPi(os.Getenv("HOME"), false) })
	if err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	for _, gone := range []string{
		filepath.Join(p.agents, "dev-agent.md"),
		filepath.Join(p.skills, "devxp"),
		filepath.Join(p.extensions, "devexp.js"),
		filepath.Join(p.extensions, "devexp"),
		p.manifest,
	} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s survived the uninstall (%v)", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(p.agents, "mine.md")); err != nil {
		t.Errorf("the user's agent must survive: %v", err)
	}
	mcpAfter := readCmdFile(t, p.mcp)
	if strings.Contains(mcpAfter, "probe") || !strings.Contains(mcpAfter, "their-server") {
		t.Errorf("mcp.json after uninstall:\n%s", mcpAfter)
	}
}

func TestDoInstallPi_CustomRootAndModel(t *testing.T) {
	repoDir := piAssetRepo(t)
	root := filepath.Join(t.TempDir(), "pi root")
	p := piScratch(t, root)

	out, err := piRun(t, repoDir, &installOpts{cfg: &config.Config{Model: "strix/qwen-agent"}})
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	dev := readCmdFile(t, filepath.Join(p.agents, "dev-agent.md"))
	if !strings.Contains(dev, "model: strix/qwen-agent") {
		t.Errorf("--model must reach every agent:\n%s", dev)
	}
	skill := readCmdFile(t, filepath.Join(p.skills, "devxp", "SKILL.md"))
	if !strings.Contains(skill, filepath.Join(root, "agents", "other.md")) {
		t.Errorf("a custom root is named by its absolute path:\n%s", skill)
	}
	if !strings.Contains(out, "no extension in the Pi root registers a subagent tool") {
		t.Errorf("a missing subagent extension must be noticed:\n%s", out)
	}
}

func TestDoInstallPi_Scopes(t *testing.T) {
	repoDir := piAssetRepo(t)
	p := piScratch(t, "")
	if _, err := piRun(t, repoDir, &installOpts{mcpsOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.mcp); err != nil {
		t.Errorf("--mcps-only must write mcp.json: %v", err)
	}
	for _, absent := range []string{p.agents, p.skills, filepath.Join(p.extensions, "devexp.js")} {
		if _, err := os.Lstat(absent); !os.IsNotExist(err) {
			t.Errorf("--mcps-only wrote %s", absent)
		}
	}
}

func TestDoInstallPi_DryRunWritesNothing(t *testing.T) {
	repoDir := piAssetRepo(t)
	p := piScratch(t, "")
	out, err := piRun(t, repoDir, &installOpts{dryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if _, err := os.Lstat(p.root); !os.IsNotExist(err) {
		t.Errorf("a dry run created %s", p.root)
	}
}

func TestDoUninstallPi_NoManifest(t *testing.T) {
	p := piScratch(t, "")
	var err error
	out := captureStdout(t, func() { err = doUninstallPi(os.Getenv("HOME"), false) })
	if err != nil || !strings.Contains(out, "nothing to remove") {
		t.Fatalf("uninstall with no manifest: %v\n%s", err, out)
	}
	if _, err := os.Lstat(p.root); !os.IsNotExist(err) {
		t.Errorf("an uninstall with nothing recorded created %s", p.root)
	}
}

func TestDoUninstallPi_UnreadableManifestRemovesNothing(t *testing.T) {
	repoDir := piAssetRepo(t)
	p := piScratch(t, "")
	if _, err := piRun(t, repoDir, &installOpts{}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, p.manifest, "{truncated")
	var err error
	captureStdout(t, func() { err = doUninstallPi(os.Getenv("HOME"), false) })
	if err == nil {
		t.Fatal("an unreadable manifest must stop the uninstall")
	}
	if _, statErr := os.Stat(filepath.Join(p.agents, "dev-agent.md")); statErr != nil {
		t.Errorf("nothing may be removed without the record: %v", statErr)
	}
}

func TestPiMCPDisabled(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if piMCPDisabled(settings) {
		t.Error("a missing settings.json disables nothing")
	}
	mustWrite(t, settings, `{"extensions": ["-builtin:llama.cpp"]}`)
	if piMCPDisabled(settings) {
		t.Error("only -builtin:mcp disables MCP")
	}
	mustWrite(t, settings, `{"extensions": ["-builtin:llama.cpp", "-builtin:mcp"]}`)
	if !piMCPDisabled(settings) {
		t.Error("-builtin:mcp must be reported")
	}
	mustWrite(t, settings, `not json`)
	if piMCPDisabled(settings) {
		t.Error("an unreadable settings.json decides nothing")
	}
}

func TestHasSubagentExtension(t *testing.T) {
	dir := t.TempDir()
	if hasSubagentExtension(dir) {
		t.Error("an empty extensions directory has no subagent tool")
	}
	// devexp's own entry is never the answer, whatever it contains.
	mustWrite(t, filepath.Join(dir, "devexp.js"), `pi.registerTool({ name: "subagent" })`)
	mustWrite(t, filepath.Join(dir, "devexp", "x.js"), `pi.registerTool({ name: "subagent" })`)
	if hasSubagentExtension(dir) {
		t.Error("devexp's own files must be skipped")
	}
	mustWrite(t, filepath.Join(dir, "subagent", "index.ts"), "pi.registerTool({\n\tname: \"subagent\",\n})")
	if !hasSubagentExtension(dir) {
		t.Error("a subdirectory extension registering subagent must be found")
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
