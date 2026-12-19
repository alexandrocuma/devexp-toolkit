package agents

import (
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func parsePiOutput(t *testing.T, out string) (map[string]any, string) {
	t.Helper()
	fm, body, ok := splitPiFrontmatter(out)
	if !ok {
		t.Fatalf("output has no front matter:\n%s", out)
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(fm), &m); err != nil {
		t.Fatalf("output front matter is not YAML (%v):\n%s", err, fm)
	}
	return m, body
}

func TestPiTools(t *testing.T) {
	tools, dropped := piTools([]string{"Read", "Glob", "Grep", "Skill", "Read", "Agent", "WebFetch", "mcp__ctx__q", "TaskCreate", "LS"})
	if got := strings.Join(tools, ","); got != "read,find,grep,mcp__ctx__q,ls" {
		t.Errorf("tools = %s", got)
	}
	if got := strings.Join(dropped, ","); got != "Agent,WebFetch,TaskCreate" {
		t.Errorf("dropped = %s", got)
	}
}

func TestTransformForPi(t *testing.T) {
	src := kimiAgent(
		"name: dev-agent",
		`description: "Does things.\n\nWith <example> blocks: and colons."`,
		"color: cyan",
		"memory: user",
		"model: opus",
		"tools: Read, Write, Agent, WebFetch",
	) + "Read `~/.claude/agents/other.md` and follow it.\nAtlas: `~/.claude/agent-memory/x/`.\n"

	out, name, dropped, err := transformForPi(src, "dev-agent", "~/.pi/agent/agents", "")
	if err != nil {
		t.Fatalf("transformForPi: %v", err)
	}
	if name != "dev-agent" || strings.Join(dropped, ",") != "Agent,WebFetch" {
		t.Errorf("name = %q, dropped = %v", name, dropped)
	}
	m, body := parsePiOutput(t, out)
	if m["name"] != "dev-agent" || m["tools"] != "read, write" {
		t.Errorf("front matter = %v", m)
	}
	if m["description"] != "Does things.\n\nWith <example> blocks: and colons." {
		t.Errorf("description did not survive: %q", m["description"])
	}
	for _, k := range []string{"color", "memory", "model"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s must not be written without --model / at all: %v", k, m)
		}
	}
	if !strings.Contains(body, "~/.pi/agent/agents/other.md") || !strings.Contains(body, "~/.claude/agent-memory/x/") {
		t.Errorf("body = %s", body)
	}

	out, _, _, err = transformForPi(src, "dev-agent", "/opt/pi/agents", "strix/qwen-agent")
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := parsePiOutput(t, out); m["model"] != "strix/qwen-agent" {
		t.Errorf("model = %v, want the one passed in", m["model"])
	}
}

func TestTransformForPi_NoToolsMeansNoRestriction(t *testing.T) {
	out, _, _, err := transformForPi(kimiAgent("name: free", "description: x"), "free", "~/.pi/agent/agents", "")
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := parsePiOutput(t, out); m["tools"] != nil {
		t.Errorf("an agent with no tools line must get no tools key: %v", m)
	}
}

func TestTransformForPi_Refusals(t *testing.T) {
	cases := map[string]string{
		"no front matter":        "# just a body\n",
		"no description":         kimiAgent("name: x"),
		"empty description":      kimiAgent("name: x", `description: ""`),
		"name not kebab-case":    kimiAgent("name: Dev_Agent", "description: x"),
		"no tool has an equal":   kimiAgent("name: x", "description: x", "tools: Agent, WebSearch"),
		"empty body":             "---\nname: x\ndescription: x\n---\n\n",
		"front matter not a map": "---\n- a\n---\nbody\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, _, err := transformForPi(src, "x", "~/.pi/agent/agents", ""); err == nil {
				t.Fatalf("transformForPi accepted %q", src)
			}
		})
	}
}

func TestInstallPi_Agents(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeAgentFiles(t, src, map[string]string{
		"dev-agent.md": kimiAgent("name: dev-agent", "description: x", "tools: Read, Bash"),
		"renamed.md":   kimiAgent("name: real-name", "description: x"),
		"broken.md":    "# no front matter\n",
		"off.md":       kimiAgent("name: off", "description: x"),
		"README.md":    "# not an agent\n",
	})
	var installed []string
	var err error
	out := captureStdout(t, func() {
		installed, err = InstallPi(src, dst, "~/.pi/agent/agents", "", []string{"off"}, false)
	})
	if err != nil {
		t.Fatalf("InstallPi: %v\n%s", err, out)
	}
	if got := strings.Join(installed, ","); got != "dev-agent.md,real-name.md" {
		t.Errorf("installed = %s", got)
	}
	if !exists(filepath.Join(dst, "real-name.md")) || exists(filepath.Join(dst, "renamed.md")) {
		t.Error("an agent is installed under its own name, which is how a subagent extension finds it")
	}
	if exists(filepath.Join(dst, "off.md")) || exists(filepath.Join(dst, "README.md")) {
		t.Error("disabled agents and README.md must not be installed")
	}
	if !strings.Contains(out, "broken.md") {
		t.Errorf("an agent that cannot be transformed must be reported:\n%s", out)
	}
}
