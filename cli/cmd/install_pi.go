package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devexp/internal/agents"
	"devexp/internal/hooks"
	"devexp/internal/manifest"
	"devexp/internal/mcp"
	"devexp/internal/skills"
	"devexp/internal/ui"
)

// ── Pi ────────────────────────────────────────────────────────────────────────
//
// Everything devexp ships installs into the Pi root ($PI_CODING_AGENT_DIR,
// else ~/.pi/agent): MCP servers into mcp.json, agents into agents/, skills
// into skills/, and the hooks as an extension in extensions/. The manifest
// in the root is the only record of what is devexp's there, as for Kimi, and
// doUninstallPi takes it all out again.
//
// The order and the failure rules are doInstallKimi's: MCP servers, agents,
// skills, hooks; a refused mcp.json costs only the MCP step; a step that fails
// part-way records what it wrote and prunes nothing.

func doInstallPi(opts *installOpts) error {
	p, err := piTargetPaths(os.Getenv("PI_CODING_AGENT_DIR"), os.Getenv("HOME"), time.Now())
	if err != nil {
		return err
	}
	ui.Info(fmt.Sprintf("Installing for Pi (%q)...", p.root))
	fmt.Println()

	old := loadOldManifest(p.manifest)
	newManifest := *old
	if !opts.dryRun {
		defer func() {
			if err := manifest.Save(p.manifest, &newManifest); err != nil {
				ui.Warn(fmt.Sprintf("save manifest: %v", err))
			}
		}()
	}

	hooksInstalled := false

	if !opts.agentsOnly && !opts.skillsOnly {
		if piMCPDisabled(p.settings) {
			ui.Warn(fmt.Sprintf("%q turns off Pi's built-in MCP extension (\"-builtin:mcp\") — the servers below are installed, but Pi will not load them until it is turned back on (pi config → Built-in).", p.settings))
		}
		owned, err := installMCPsPi(opts, p, old.MCPs)
		if err != nil {
			var refused *mcp.ConfigRefusedError
			if !errors.As(err, &refused) {
				return err
			}
			warnMCPsSkipped(refused, "mcpServers")
			fmt.Println()
		}
		newManifest.MCPs = owned
	}

	if !opts.skillsOnly && !opts.mcpsOnly {
		backupExisting(p.agents, "*.md", p.backup, opts.dryRun)
		ui.Info("Installing agents (transformed for Pi)...")
		disabled := resolveAgentDisabled(opts.repoDir, opts.selectedAgents, opts.cfg.DisabledAgents)
		// The model goes into every agent only when one was asked for: which
		// model a Pi subagent runs on is the user's Pi configuration's call.
		installedAgents, err := agents.InstallPi(
			filepath.Join(opts.repoDir, "agents"),
			p.agents,
			p.agentsRef,
			opts.cfg.Model,
			disabled,
			opts.dryRun,
		)
		if err != nil {
			newManifest.Agents = mergeInstalled(old.Agents, installedAgents)
			return err
		}
		ui.Success(fmt.Sprintf("Installed %d agent(s).", len(installedAgents)))
		fmt.Println()
		kept := removeStale(p.home, p.agents, old.Agents, installedAgents, staleFile, (*os.Root).Remove, opts.dryRun)
		newManifest.Agents = append(installedAgents, kept...)
	}

	if !opts.agentsOnly && !opts.mcpsOnly {
		backupExistingDirs(p.skills, p.backup, opts.dryRun)
		ui.Info("Installing skills...")
		installedSkills, err := skills.InstallPi(
			filepath.Join(opts.repoDir, "skills"),
			p.skills,
			p.agentsRef,
			opts.cfg.DisabledSkills,
			opts.dryRun,
		)
		if err != nil {
			newManifest.Skills = mergeInstalled(old.Skills, installedSkills)
			return err
		}
		ui.Success(fmt.Sprintf("Installed %d skill(s).", len(installedSkills)))
		fmt.Println()
		kept := removeStale(p.home, p.skills, old.Skills, installedSkills, staleDir, (*os.Root).RemoveAll, opts.dryRun)
		newManifest.Skills = append(installedSkills, kept...)
	}

	if !opts.agentsOnly && !opts.skillsOnly && !opts.mcpsOnly {
		registry, err := hooks.LoadRegistry(filepath.Join(opts.repoDir, "hooks", "registry.json"))
		if err != nil {
			ui.Warn(fmt.Sprintf("hooks registry: %v", err))
		} else {
			ui.Info(fmt.Sprintf("Installing hooks (Pi extension → %q)...", p.extensions))
			disabled := resolveHookDisabled(registry, opts.selectedHooks, opts.cfg.DisabledHooks)
			installed, err := hooks.InstallPi(registry, opts.repoDir, p.home, p.extensions, disabled, old.Plugins, opts.dryRun)
			if err != nil {
				return err
			}
			newManifest.Plugins = installed
			hooksInstalled = len(installed) > 0
			fmt.Println()
		}
	}

	ui.Success("Pi installation complete.")
	if !opts.agentsOnly && !opts.skillsOnly {
		fmt.Printf("  MCPs   : %q\n", p.mcp)
	}
	if !opts.skillsOnly && !opts.mcpsOnly {
		fmt.Printf("  Agents : %q\n", p.agents)
	}
	if !opts.agentsOnly && !opts.mcpsOnly {
		fmt.Printf("  Skills : %q\n", p.skills)
	}
	if hooksInstalled {
		fmt.Printf("  Hooks  : %q\n", filepath.Join(p.extensions, "devexp.js"))
	}
	fmt.Println()
	warnPiFeatureSubset(opts, hasSubagentExtension(p.extensions))
	ui.Info("Restart Pi, or run /reload in an open session, to activate.")
	fmt.Println()
	return nil
}

// warnPiFeatureSubset says what a devexp install is not, on Pi — only the
// items that change what the user does next, and only for the steps that ran.
// The full list is in docs/guides/install.md ("Pi").
func warnPiFeatureSubset(opts *installOpts, subagents bool) {
	var items []string
	if !opts.skillsOnly && !opts.mcpsOnly && !subagents {
		items = append(items, "no extension in the Pi root registers a subagent tool, so agents cannot be delegated to — skills still read and follow them, and Pi's example subagent extension (examples/extensions/subagent in the pi package) adds delegation")
	}
	if !opts.agentsOnly && !opts.mcpsOnly {
		items = append(items,
			"skills run as /skill:<name>, and a skill's allowed-tools is ignored — Pi applies no per-skill tool restriction")
	}
	if !opts.agentsOnly && !opts.skillsOnly && !opts.mcpsOnly {
		items = append(items, "the guards run only while the extension loads — `pi --no-extensions` (-ne) turns them off, and on-save output goes to the terminal, not to the model")
	}
	if len(items) == 0 {
		return
	}
	ui.Warn("Pi supports less of what devexp's assets ask for than Claude Code does:")
	for _, item := range items {
		fmt.Printf("  - %s\n", item)
	}
	ui.Info("The full list is in docs/guides/install.md (\"Pi\").")
	fmt.Println()
}

// installMCPsPi merges the selected registry MCPs into Pi's mcp.json and
// returns what devexp now owns there. On a refusal it returns what was owned
// before.
func installMCPsPi(opts *installOpts, p piPaths, owned map[string]string) (map[string]string, error) {
	registry, err := loadFullRegistry(opts.repoDir, opts.cfg)
	if err != nil {
		return owned, err
	}
	registry = filterMCPs(registry, opts.selectedMCPs)

	ui.Info(fmt.Sprintf("Installing MCP servers (Pi → %q)...", p.mcp))
	newOwned, err := mcp.InstallPi(registry, opts.env, p.mcp, owned, opts.dryRun, opts.reinstallMCPs)
	fmt.Println()
	return newOwned, err
}

// piMCPDisabled reports whether Pi's settings.json turns off the built-in MCP
// extension. Read-only, and quiet about a file it cannot read: this only adds
// a warning, it decides nothing.
func piMCPDisabled(settingsPath string) bool {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return false
	}
	var settings struct {
		Extensions []any `json:"extensions"`
	}
	if json.Unmarshal(data, &settings) != nil {
		return false
	}
	return slices.ContainsFunc(settings.Extensions, func(v any) bool {
		s, ok := v.(string)
		return ok && strings.TrimSpace(s) == "-builtin:mcp"
	})
}

// subagentToolRe matches an extension registering a tool named "subagent" —
// the name Pi's example subagent extension, and its variants, use.
var subagentToolRe = regexp.MustCompile(`name:\s*["'` + "`" + `]subagent["'` + "`" + `]`)

// hasSubagentExtension reports whether an extension Pi would load from
// extensionsDir registers a subagent tool: the top-level *.ts/*.js files and
// the *.ts/*.js files one directory down, which is where Pi looks. devexp's
// own extension is skipped. Extensions from Pi packages are not checked, so a
// false answer only adds a notice.
func hasSubagentExtension(extensionsDir string) bool {
	var files []string
	for _, pattern := range []string{"*.ts", "*.js", "*/*.ts", "*/*.js"} {
		matches, _ := filepath.Glob(filepath.Join(extensionsDir, pattern))
		files = append(files, matches...)
	}
	for _, f := range files {
		rel, _ := filepath.Rel(extensionsDir, f)
		if rel == "devexp.js" || strings.HasPrefix(rel, "devexp"+string(filepath.Separator)) {
			continue
		}
		info, err := os.Stat(f)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
			continue
		}
		data, err := os.ReadFile(f)
		if err == nil && subagentToolRe.Match(data) {
			return true
		}
	}
	return false
}
