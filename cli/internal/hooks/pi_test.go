package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePiRepo is writeOpencodeRepo plus the Pi entry.
func writePiRepo(t *testing.T, repoDir string, names ...string) {
	t.Helper()
	writeOpencodeRepo(t, repoDir, names...)
	dir := filepath.Join(repoDir, "hooks", "pi")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	entry := "/**\n * devexp-extension.js — entry point for devexp Pi hooks\n */\nexport default async function devexp() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "devexp-extension.js"), []byte(entry), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestSelectPi(t *testing.T) {
	reg := opencodeRegistry()
	// Pi inherits opencode's enablement, including graphify-read-guard's
	// opencode-only switch-on, and never picks a hook with no module.
	if got := strings.Join(names(SelectPi(reg, nil)), ","); got != "secret-guard,lint-on-save,graphify-read-guard" {
		t.Errorf("SelectPi = %s", got)
	}
	if got := strings.Join(names(SelectPi(reg, []string{"lint-on-save"})), ","); got != "secret-guard,graphify-read-guard" {
		t.Errorf("SelectPi with lint-on-save disabled = %s", got)
	}

	// A pi block's own enabled wins over opencode's, and its reason is what
	// the install says.
	off := false
	reg[1].Targets[TargetPi] = TargetSpec{Enabled: &off, Reason: "Pi would do X"}
	if got := strings.Join(names(SelectPi(reg, nil)), ","); got != "secret-guard,graphify-read-guard" {
		t.Errorf("SelectPi with a pi block off = %s", got)
	}
	if got := piSkipReason(reg[1]); got != "Pi would do X" {
		t.Errorf("piSkipReason = %q", got)
	}
	if got := piSkipReason(reg[0]); got != "disabled" {
		t.Errorf("piSkipReason without a pi block = %q", got)
	}
}

func TestInstallPi_LayoutAndUninstall(t *testing.T) {
	repoDir, home := t.TempDir(), t.TempDir()
	writePiRepo(t, repoDir, "secret-guard", "lint-on-save", "graphify-read-guard")
	ext := filepath.Join(home, ".pi", "agent", "extensions")

	// Another extension that lives there already must be left alone.
	other := filepath.Join(ext, "subagent", "index.ts")
	if err := os.MkdirAll(filepath.Dir(other), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("// theirs\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var recorded []string
	var err error
	out := captureOutput(t, func() {
		recorded, err = InstallPi(opencodeRegistry(), repoDir, home, ext, nil, nil, false)
	})
	if err != nil {
		t.Fatalf("InstallPi: %v\n%s", err, out)
	}
	want := []string{
		"devexp.js", "devexp/graphify-read-guard.js", "devexp/hooks.json", "devexp/lint-on-save.js",
		"devexp/package.json", "devexp/secret-guard.js", "devexp/utils.js", "subagent/index.ts",
	}
	if got := listTree(t, ext); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("extensions tree = %v\nwant %v", got, want)
	}
	entry, _ := os.ReadFile(filepath.Join(ext, "devexp.js"))
	if !strings.Contains(string(entry), "devexp-extension.js") {
		t.Errorf("the entry is not the Pi one:\n%s", entry)
	}
	if recorded[0] != "devexp.js" {
		t.Errorf("the entry must be recorded first: %v", recorded)
	}
	if !strings.Contains(stripANSI(out), "Pi hooks (3)") {
		t.Errorf("output = %s", out)
	}

	// Pi must never load devexp/ as an extension of its own.
	if _, err := os.Stat(filepath.Join(ext, "devexp", "index.js")); !os.IsNotExist(err) {
		t.Error("devexp/ must have no index.js")
	}
	pkg, _ := os.ReadFile(filepath.Join(ext, "devexp", "package.json"))
	if strings.Contains(string(pkg), `"pi"`) {
		t.Errorf("devexp/package.json must have no pi key: %s", pkg)
	}

	out = captureOutput(t, func() {
		recorded, err = UninstallPi(opencodeRegistry(), home, ext, recorded, false)
	})
	if err != nil || len(recorded) != 0 {
		t.Fatalf("UninstallPi = %v, %v\n%s", recorded, err, out)
	}
	if got := listTree(t, ext); strings.Join(got, ",") != "subagent/index.ts" {
		t.Errorf("after uninstall: %v", got)
	}
}

// A devexp.js that is not devexp's — not recorded, no Pi entry header — is
// someone else's extension and is never overwritten. The opencode entry's
// header does not count either: it is a different file.
func TestInstallPi_RefusesAForeignEntry(t *testing.T) {
	for name, content := range map[string]string{
		"a user's own extension": "export default function (pi) {}\n",
		"an opencode entry":      "/**\n * devexp-plugin.js — entry point for devexp opencode hooks\n */\n",
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, home := t.TempDir(), t.TempDir()
			writePiRepo(t, repoDir, "secret-guard", "lint-on-save", "graphify-read-guard")
			ext := filepath.Join(home, "extensions")
			if err := os.MkdirAll(ext, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ext, "devexp.js"), []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			var err error
			captureOutput(t, func() {
				_, err = InstallPi(opencodeRegistry(), repoDir, home, ext, nil, nil, false)
			})
			if err == nil || !strings.Contains(err.Error(), "not a devexp extension entry") {
				t.Fatalf("InstallPi = %v, want a refusal", err)
			}
			if got, _ := os.ReadFile(filepath.Join(ext, "devexp.js")); string(got) != content {
				t.Error("the foreign file was changed")
			}
		})
	}
}

// With every hook disabled nothing is installed — an empty selection would
// make the entry block every tool call — and a previous install is removed.
func TestInstallPi_AllDisabledRemovesThePlugin(t *testing.T) {
	repoDir, home := t.TempDir(), t.TempDir()
	writePiRepo(t, repoDir, "secret-guard", "lint-on-save", "graphify-read-guard")
	ext := filepath.Join(home, "extensions")
	var recorded []string
	var err error
	captureOutput(t, func() { recorded, err = InstallPi(opencodeRegistry(), repoDir, home, ext, nil, nil, false) })
	if err != nil {
		t.Fatal(err)
	}
	all := []string{"secret-guard", "lint-on-save", "graphify-read-guard"}
	captureOutput(t, func() { recorded, err = InstallPi(opencodeRegistry(), repoDir, home, ext, all, recorded, false) })
	if err != nil || len(recorded) != 0 {
		t.Fatalf("InstallPi with all disabled = %v, %v", recorded, err)
	}
	if got := listTree(t, ext); len(got) != 0 {
		t.Errorf("left behind: %v", got)
	}
}
