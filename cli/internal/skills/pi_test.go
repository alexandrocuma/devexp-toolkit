package skills

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPiSkill(t *testing.T) {
	long := strings.Repeat("a", piMaxSkillDescription+1)
	cases := map[string]struct {
		content, dir string
		wantErr      string
	}{
		"valid":                       {kimiSkill("devxp", "allowed-tools: Read", "# Body\n"), "devxp", ""},
		"name defaults to the dir":    {"---\ndescription: x\n---\n\nbody\n", "devxp", ""},
		"CRLF line endings":           {"---\r\nname: devxp\r\ndescription: x\r\n---\r\n\r\nbody\r\n", "devxp", ""},
		"no front matter":             {"# just a body\n", "devxp", "no front matter"},
		"unterminated front matter":   {"---\nname: devxp\ndescription: x\n", "devxp", "no front matter"},
		"invalid YAML":                {"---\nname: [devxp\ndescription: x\n---\nbody\n", "devxp", "not valid YAML"},
		"no description":              {"---\nname: devxp\n---\nbody\n", "devxp", "no description"},
		"blank description":           {"---\nname: devxp\ndescription: \"  \"\n---\nbody\n", "devxp", "no description"},
		"description too long":        {"---\nname: devxp\ndescription: " + long + "\n---\nbody\n", "devxp", "characters"},
		"name does not match the dir": {kimiSkill("other", "", "body\n"), "devxp", "does not match"},
		"uppercase name":              {kimiSkill("Devxp", "", "body\n"), "Devxp", "lowercase"},
		"double hyphen":               {kimiSkill("dev--xp", "", "body\n"), "dev--xp", "lowercase"},
		"trailing hyphen":             {kimiSkill("devxp-", "", "body\n"), "devxp-", "lowercase"},
		"name not a string":           {"---\nname: 3\ndescription: x\n---\nbody\n", "devxp", "not a string"},
		"empty body":                  {kimiSkill("devxp", "", "\n"), "devxp", "body is empty"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := CheckPiSkill(tc.content, tc.dir)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("CheckPiSkill = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("CheckPiSkill = %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestInstallPi_RewritesAgentRefsAndSkipsInvalid(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeSkillDir(t, src, "devxp", map[string]string{
		"SKILL.md":        kimiSkill("devxp", "", "Read `~/.claude/agents/gen-docs.md`.\nMemory at `~/.claude/agent-memory/x/`.\n"),
		"references/a.md": "Read `~/.claude/agents/gen-docs.md` too.\n",
	})
	writeSkillDir(t, src, "broken", map[string]string{"SKILL.md": "# no front matter\n"})
	writeSkillDir(t, src, "off", map[string]string{"SKILL.md": kimiSkill("off", "", "body\n")})

	var installed []string
	var err error
	out := captureStdout(t, func() {
		installed, err = InstallPi(src, dst, "~/.pi/agent/agents", []string{"off"}, false)
	})
	if err != nil {
		t.Fatalf("InstallPi: %v\n%s", err, out)
	}
	if strings.Join(installed, ",") != "devxp" {
		t.Fatalf("installed = %v", installed)
	}
	body := readSkillFile(t, filepath.Join(dst, "devxp", "SKILL.md"))
	if !strings.Contains(body, "~/.pi/agent/agents/gen-docs.md") || !strings.Contains(body, "~/.claude/agent-memory/x/") {
		t.Errorf("SKILL.md = %s", body)
	}
	// Only SKILL.md is rewritten; supporting files are copied as they are.
	if ref := readSkillFile(t, filepath.Join(dst, "devxp", "references", "a.md")); !strings.Contains(ref, "~/.claude/agents/gen-docs.md") {
		t.Errorf("supporting file changed: %s", ref)
	}
	if skillExists(filepath.Join(dst, "broken")) || !strings.Contains(out, "broken") {
		t.Errorf("an invalid skill must be reported and not installed:\n%s", out)
	}
	if skillExists(filepath.Join(dst, "off")) {
		t.Error("a disabled skill must not be installed")
	}
}
