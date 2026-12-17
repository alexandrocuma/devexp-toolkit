package hooks

// ── Pi extension install ──────────────────────────────────────────────────────
//
// Pi loads every *.ts/*.js file directly inside <root>/extensions, and every
// subdirectory there that has an index.ts/index.js or a package.json with a
// "pi" key (Pi 1.10, core/extensions/loader.js). devexp's opencode layout fits
// that exactly:
//
//	<extensions>/devexp.js            hooks/pi/devexp-extension.js
//	<extensions>/devexp/utils.js      shared helpers the modules import
//	<extensions>/devexp/package.json  {"type":"module"} — no "pi" key
//	<extensions>/devexp/<module>.js   one per selected hook (hooks/opencode/)
//	<extensions>/devexp/hooks.json    the selection the entry reads
//
// devexp/ has no index file and its package.json has no "pi" key, so Pi never
// loads it as an extension of its own; only the entry is loaded, and it
// imports the modules. The modules are the opencode ones, unchanged: the
// entry adapts Pi's tool_call and tool_result events to the opencode hook
// contract. So the install, ownership and removal rules are the opencode
// plugin's (installPlugin), with a different entry.

// TargetPi is the registry key for a hook's Pi block. A hook needs no Pi block
// to install for Pi: it is enabled for Pi exactly when it is for opencode,
// unless a "pi" block with its own "enabled" says otherwise — with a "reason",
// as for Kimi.
const TargetPi = "pi"

const piEntrySrc = "hooks/pi/devexp-extension.js"

// SelectPi returns, in registry order, the hooks to install for Pi: those
// with an opencode module that are enabled for Pi and not named in disabled.
func SelectPi(registry Registry, disabled []string) []Hook {
	off := make(map[string]bool, len(disabled))
	for _, d := range disabled {
		off[d] = true
	}
	var selected []Hook
	for _, h := range registry {
		spec, ok := h.Target(TargetOpencode)
		if !ok || spec.Module == "" || !enabledForPi(h) || off[h.Name] {
			continue
		}
		selected = append(selected, h)
	}
	return selected
}

// enabledForPi is the Pi block's own enabled when it sets one, else whatever
// opencode does — Pi runs the opencode module, so it inherits its default.
func enabledForPi(h Hook) bool {
	if spec, ok := h.Target(TargetPi); ok && spec.Enabled != nil {
		return *spec.Enabled
	}
	return h.EnabledFor(TargetOpencode)
}

// piSkipReason is what the install says about a hook it does not install.
func piSkipReason(h Hook) string {
	if spec, ok := h.Target(TargetPi); ok && spec.Enabled != nil && !*spec.Enabled && spec.Reason != "" {
		return spec.Reason
	}
	return "disabled"
}

// piKind is the plugin kind for a Pi extensions directory. home is the
// directory the removal guard resolves symlinks from — the Pi root's parent,
// because $PI_CODING_AGENT_DIR may sit outside $HOME.
func piKind(home string) *pluginKind {
	return &pluginKind{
		label:       "Pi extension",
		cli:         "Pi",
		noun:        "extension",
		entrySrc:    piEntrySrc,
		entryNoun:   "devexp extension entry",
		home:        func(string) string { return home },
		selectHooks: SelectPi,
		skipReason:  piSkipReason,
	}
}

// InstallPi brings extensionsDir in line with the hooks selected for Pi, by
// InstallOpencode's rules, and returns the paths (relative to extensionsDir,
// entry first) the manifest should record. recorded is the previous
// manifest's list. home is the Pi root's parent.
func InstallPi(registry Registry, repoDir, home, extensionsDir string, disabled, recorded []string, dryRun bool) ([]string, error) {
	return installPlugin(piKind(home), registry, repoDir, extensionsDir, disabled, recorded, dryRun)
}

// UninstallPi removes devexp's Pi extension by UninstallOpencode's rules and
// returns the paths still on disk. registry may be nil.
func UninstallPi(registry Registry, home, extensionsDir string, recorded []string, dryRun bool) ([]string, error) {
	return uninstallPlugin(piKind(home), registry, extensionsDir, recorded, dryRun)
}
