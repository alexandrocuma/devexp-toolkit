package cmd

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"devexp/internal/hooks"
	"devexp/internal/manifest"
	"devexp/internal/mcp"
	"devexp/internal/ui"
)

// ── Uninstall (Pi) ────────────────────────────────────────────────────────────
//
// As for Kimi, nothing on disk in the Pi root says which files are devexp's,
// so the manifest is the whole ownership record and the whole removal happens
// here, by the install's own rules:
//
//   - hooks:  hooks.UninstallPi — the opencode plugin rules, all-or-nothing on
//     the entry, so an entry without its hooks.json (which blocks every tool
//     call) is never left behind;
//   - skills and agents: removeStale with nothing installed;
//   - MCPs:   mcp.InstallPi with no registry, which prunes every entry devexp
//     still owns and leaves one the user has edited since.
//
// What could not be removed stays recorded, so a later run can finish.

func doUninstallPi(home string, dryRun bool) error {
	p, err := piTargetPaths(os.Getenv("PI_CODING_AGENT_DIR"), home, time.Now())
	if err != nil {
		return err
	}

	manifestInfo, statErr := os.Lstat(p.manifest)
	if os.IsNotExist(statErr) {
		ui.Info(fmt.Sprintf("No devexp install recorded for Pi (%q) — nothing to remove.", p.manifest))
		return nil
	}
	// An unreadable manifest stops the run before anything is touched, for
	// the reason doUninstallKimi gives: it is the only record there is.
	old, err := manifest.Load(p.manifest)
	if err != nil {
		return fmt.Errorf("manifest %q could not be read (%w) — nothing was removed, because it is the only record of what devexp installed here; repair or delete it and re-run", p.manifest, err)
	}
	kept := *old

	ui.Info(fmt.Sprintf("Removing devexp from Pi (%q)...", p.root))
	fmt.Println()

	// Hooks first: the extension is what guards the session, and it is
	// removed as a whole or not at all.
	registry, regErr := uninstallHookRegistry()
	if regErr != nil {
		ui.Warn(fmt.Sprintf("hooks registry: %v — hook modules are identified from the manifest only", regErr))
		registry = nil
	}
	ui.Info(fmt.Sprintf("Removing hooks (Pi extension → %q)...", p.extensions))
	keptPlugins, err := hooks.UninstallPi(registry, p.home, p.extensions, old.Plugins, dryRun)
	if err != nil {
		ui.Warn(fmt.Sprintf("Pi extension left in place: %v", err))
		keptPlugins = old.Plugins
	}
	kept.Plugins = keptPlugins

	// Skills before agents, the reverse of the install order.
	kept.Skills = removeStale(p.home, p.skills, old.Skills, nil, staleDir, (*os.Root).RemoveAll, dryRun)
	kept.Agents = removeStale(p.home, p.agents, old.Agents, nil, staleFile, (*os.Root).Remove, dryRun)

	if len(old.MCPs) > 0 {
		ui.Info(fmt.Sprintf("Removing MCP servers (Pi → %q)...", p.mcp))
		remaining, err := mcp.InstallPi(nil, nil, p.mcp, old.MCPs, dryRun, false)
		var refused *mcp.ConfigRefusedError
		if errors.As(err, &refused) {
			ui.Warn(fmt.Sprintf("%q could not be read (%v) — its MCP entries were left in place and are still recorded as devexp's.", p.mcp, refused.Reason))
		} else if err != nil {
			ui.Warn(fmt.Sprintf("MCP servers: %v", err))
		}
		kept.MCPs = remaining
		fmt.Println()
	}

	if dryRun {
		ui.DryRun("remove " + p.manifest)
		fmt.Println()
		ui.Info("Dry run — nothing above was removed.")
		return nil
	}

	savePiUninstallRecord(p, old, &kept, manifestInfo, statErr)
	fmt.Println()
	if !piRecordEmpty(&kept) {
		ui.Warn("Some entries were left in place (see above); they stay recorded so a later run can finish.")
	} else {
		ui.Success(fmt.Sprintf("Removed devexp from Pi (%q).", p.root))
	}
	ui.Info(fmt.Sprintf("Kept on purpose: %q (your pre-install copies) and ~/.claude/agent-memory (shared with Claude Code).", p.root+"/.devexp-backup-*"))
	ui.Info("Restart Pi, or run /reload in an open session, to finish.")
	return nil
}

// savePiUninstallRecord deletes the manifest when everything it recorded is
// gone and otherwise keeps only what had to stay — never through a symlink.
func savePiUninstallRecord(p piPaths, old, kept *manifest.Manifest, info os.FileInfo, statErr error) {
	if statErr != nil {
		ui.Warn(fmt.Sprintf("manifest %q could not be checked (%v), so it was left as it is", p.manifest, statErr))
		return
	}
	if !info.Mode().IsRegular() {
		ui.Warn(fmt.Sprintf("manifest %q is a symlink, so it was left untouched — it no longer matches what is on disk", p.manifest))
		return
	}
	if !piRecordEmpty(old) && piRecordEmpty(kept) {
		if err := os.Remove(p.manifest); err != nil {
			ui.Warn(fmt.Sprintf("could not remove manifest %q: %v", p.manifest, err))
			return
		}
		ui.Removed(p.manifest)
		return
	}
	if piRecordSame(old, kept) {
		return
	}
	if err := manifest.Save(p.manifest, kept); err != nil {
		ui.Warn(fmt.Sprintf("save manifest: %v", err))
	}
}

// piRecordEmpty reports whether the manifest still records anything devexp
// owns in the Pi root: agents, skills, extension files or MCP entries.
func piRecordEmpty(m *manifest.Manifest) bool {
	return len(m.Agents) == 0 && len(m.Skills) == 0 && len(m.Plugins) == 0 && len(m.MCPs) == 0
}

func piRecordSame(old, kept *manifest.Manifest) bool {
	if !slices.Equal(old.Agents, kept.Agents) ||
		!slices.Equal(old.Skills, kept.Skills) ||
		!slices.Equal(old.Plugins, kept.Plugins) ||
		len(old.MCPs) != len(kept.MCPs) {
		return false
	}
	for name, hash := range old.MCPs {
		if kept.MCPs[name] != hash {
			return false
		}
	}
	return true
}
