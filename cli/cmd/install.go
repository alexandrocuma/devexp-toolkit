package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"devexp/internal/config"
	"devexp/internal/mcp"
	"devexp/internal/repo"
	"devexp/internal/ui"
)

var (
	flagDryRun        bool
	flagModel         string
	flagReinstallMCPs bool
	flagMCPsOnly      bool
	flagAgentsOnly    bool
	flagSkillsOnly    bool
	flagTargets       []string
)

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install devexp agents, skills, hooks, and MCP servers",
	// Execute prints the error itself; without this cobra prints it too, so a
	// failed install said everything twice. uninstallCmd already does this.
	SilenceErrors: true,
	RunE:          runInstall,
}

func init() {
	f := installCmd.Flags()
	f.BoolVarP(&flagDryRun, "dry-run", "n", false, "Preview without making changes")
	f.StringVar(&flagModel, "model", "", "Override model for all agents (sonnet, opus, haiku, gpt4o, deepseek, kimi, or full model ID)")
	f.BoolVar(&flagReinstallMCPs, "reinstall-mcps", false, "Remove registry MCPs then re-add them (forces config refresh)")
	f.BoolVar(&flagMCPsOnly, "mcps-only", false, "Only register MCP servers — skip agents, skills, and hooks")
	f.BoolVar(&flagAgentsOnly, "agents-only", false, "Only install agents — skip skills, hooks, and MCPs")
	f.BoolVar(&flagSkillsOnly, "skills-only", false, "Only install skills — skip agents, hooks, and MCPs")
	f.StringSliceVar(&flagTargets, "target", nil, "Install only for these CLIs ("+targetIDs()+"); repeatable or comma-separated. Default: every detected CLI")
	rootCmd.AddCommand(installCmd)
}

// installOpts carries all resolved installation parameters.
type installOpts struct {
	repoDir        string
	cfg            *config.Config
	env            map[string]string
	dryRun         bool
	reinstallMCPs  bool
	mcpsOnly       bool
	agentsOnly     bool
	skillsOnly     bool
	selectedAgents []string // nil = all (respects cfg.DisabledAgents); non-nil = explicit list
	selectedMCPs   []string // nil = all; non-nil = explicit list from wizard
	selectedHooks  []string // nil = all (respects cfg.DisabledHooks); non-nil = explicit list from wizard
}

// wizardResult holds the answers collected from the interactive wizard.
type wizardResult struct {
	dryRun         bool
	reinstallMCPs  bool
	remove         bool
	mcpsOnly       bool
	agentsOnly     bool
	skillsOnly     bool
	targets        []target
	selectedAgents []string
	selectedMCPs   []string
	selectedHooks  []string
}

// installers dispatches each target to its installer. Adding a CLI is adding
// an entry here and a case in the target type, not a new branch in runInstall.
var installers = map[target]func(*installOpts) error{
	targetClaude:   doInstallClaude,
	targetOpencode: doInstallOpencode,
	targetKimi:     doInstallKimi,
	targetPi:       doInstallPi,
}

// ── Entry point ───────────────────────────────────────────────────────────────

func runInstall(cmd *cobra.Command, args []string) error {
	// The flags parsed, so anything that fails from here on is a run that went
	// wrong, not a command typed wrong, and the usage block helps nobody. A
	// bad flag still gets usage, because this line has not run yet.
	cmd.SilenceUsage = true

	// Before anything else, flags and wizard alike: repo.Resolve may already
	// write (a standalone binary extracts its assets under the user cache dir,
	// which a relative HOME puts under the current directory), and MCP
	// registration runs before any target path is built.
	if _, err := targetHome(os.Getenv("HOME")); err != nil {
		return fmt.Errorf("%w — refusing to install anything; set HOME and re-run", err)
	}

	fmt.Println()
	fmt.Println("\033[1mdevexp Framework Installer\033[0m")
	fmt.Println("────────────────────────────────────────")
	fmt.Println()

	// The asset root is printed as soon as it is decided: before a standalone
	// binary extracts its assets, and before anything is installed from it.
	src, err := repo.Resolve(version, announceAssetRoot)
	if err != nil {
		return err
	}
	repoDir := src.RepoDir

	cfg, err := config.Load(filepath.Join(repoDir, "devexp.config.json"))
	if err != nil {
		ui.Warn("devexp.config.json not found — using defaults")
		cfg = &config.Config{}
	}
	if flagModel != "" {
		cfg.Model = flagModel
	}

	// Loading state never blocks an install, but a degraded load has to be
	// visible. Two cases hide behind one error here and they are not the same:
	// no mcps/.env at all is the ordinary case and says nothing, while a file
	// that exists and could not be read through says something — LoadDotenv
	// returns whatever it managed to parse alongside the error, so discarding
	// it silently would hand the install a PARTIAL environment that is
	// indistinguishable from a complete one. An MCP would then start without a
	// key it was configured with and fail somewhere that points nowhere near
	// the cause.
	dotenvPath := filepath.Join(repoDir, "mcps", ".env")
	dotenv, dotenvErr := config.LoadDotenv(dotenvPath)
	if dotenvErr != nil && !os.IsNotExist(dotenvErr) {
		ui.Warn(fmt.Sprintf("%s could not be read through (%v) — continuing with the %d variable(s) that parsed; any MCP expecting one of the rest will start without it",
			dotenvPath, dotenvErr, len(dotenv)))
	}
	if dotenv == nil {
		dotenv = map[string]string{}
	} else if len(dotenv) > 0 {
		ui.Info(fmt.Sprintf("Loaded %d var(s) from mcps/.env", len(dotenv)))
		fmt.Println()
	}

	env := buildEnv(dotenv, repoDir)

	// ── Decide: interactive wizard or flag-based path ─────────────────────────
	flagsProvided := cmd.Flags().Changed("dry-run") ||
		cmd.Flags().Changed("reinstall-mcps") ||
		cmd.Flags().Changed("mcps-only") ||
		cmd.Flags().Changed("agents-only") ||
		cmd.Flags().Changed("skills-only") ||
		cmd.Flags().Changed("target")

	mode := chooseInstallMode(flagsProvided, stdinIsTerminal())

	var opts *installOpts
	var targets []target

	if mode != modeWizard {
		if mode == modeDefault {
			announceDefaultMode()
		}
		// Non-interactive: use flags directly (CI / scripting path)
		if flagDryRun {
			fmt.Println("\033[1;33mDRY RUN MODE — no files will be written\033[0m")
			fmt.Println()
		}
		det := detectTargets()
		announceTargets(det)
		targets, err = resolveTargets(det, flagTargets)
		if err != nil {
			return err
		}
		fmt.Println()
		opts = &installOpts{
			repoDir:       repoDir,
			cfg:           cfg,
			env:           env,
			dryRun:        flagDryRun,
			reinstallMCPs: flagReinstallMCPs,
			mcpsOnly:      flagMCPsOnly,
			agentsOnly:    flagAgentsOnly,
			skillsOnly:    flagSkillsOnly,
		}
	} else {
		// Interactive wizard
		registry, warning := wizardRegistry(repoDir, cfg)
		if warning != "" {
			ui.Warn(warning)
			fmt.Println()
		}
		agentNames := listAgentNames(repoDir)

		wiz, err := runWizard(repoDir, registry, agentNames)
		if err != nil {
			return err
		}

		if wiz.remove {
			return runRemove(repoDir)
		}

		if wiz.dryRun {
			fmt.Println("\033[1;33mDRY RUN MODE — no files will be written\033[0m")
			fmt.Println()
		}

		targets = wiz.targets
		opts = &installOpts{
			repoDir:        repoDir,
			cfg:            cfg,
			env:            env,
			dryRun:         wiz.dryRun,
			reinstallMCPs:  wiz.reinstallMCPs,
			mcpsOnly:       wiz.mcpsOnly,
			agentsOnly:     wiz.agentsOnly,
			skillsOnly:     wiz.skillsOnly,
			selectedAgents: wiz.selectedAgents,
			selectedMCPs:   wiz.selectedMCPs,
			selectedHooks:  wiz.selectedHooks,
		}
	}

	if cfg.Model != "" {
		ui.Info(fmt.Sprintf("Model: \033[1m%s\033[0m", cfg.Model))
		fmt.Println()
	}

	for _, t := range targets {
		install, ok := installers[t]
		if !ok {
			return fmt.Errorf("no installer for target %q", string(t))
		}
		if err := install(opts); err != nil {
			return fmt.Errorf("%s install: %w", string(t), err)
		}
	}

	fmt.Printf("\033[0;32m\033[1mAll done.\033[0m\n\n")
	return nil
}

// wizardRegistry loads the MCP registry for the wizard's checklist and reports
// a load failure as text instead of an error. Split out of runInstall so the
// decision is checkable without a terminal — the wizard's own prompt flow is
// not testable, but what it is handed is.
//
// A failure is warned about and swallowed rather than returned, deliberately.
// The registry is read here only to build the MCP checklist, and that happens
// before the wizard asks for scope, so returning would fail an agents-only or
// skills-only install over a file it never reads.
//
// The abort is not lost, only narrowed to the runs that need it:
// installMCPs{Claude,Opencode,Kimi} load the registry again and propagate this
// same error, so anything that actually installs MCPs still stops. What this
// fixes is the silence. The error used to be discarded outright, leaving
// registry nil — which wizard.go reads as "no MCPs to offer" (its len > 0
// guard), so the step vanished with no hint that a file had failed to parse.
// An empty list and an unreadable file looked identical.
//
// The message has to hold for every scope the user is about to be offered,
// because it is printed before they choose one. "The MCP step will be skipped"
// would be true only for Agents only and Skills only: on Everything and MCPs
// only the MCP install runs first (install_claude.go:32-41 and its opencode
// and kimi twins), returns this same error, and the run ends having written
// nothing at all. Telling someone a step will be skipped and then failing the
// whole install is worse than the silence this replaces, so the warning names
// both outcomes and the way out.
func wizardRegistry(repoDir string, cfg *config.Config) (registry []mcp.MCP, warning string) {
	registry, err := loadFullRegistry(repoDir, cfg)
	if err != nil {
		return nil, fmt.Sprintf(
			"%v — no MCPs can be offered, and \"Everything\" or \"MCPs only\" "+
				"will fail on this same error without installing anything. "+
				"Choose \"Agents only\" or \"Skills only\" to continue without MCPs.",
			err)
	}
	return registry, ""
}

// ── How an install run gets its answers ───────────────────────────────────────

// installMode is where the answers come from. Split out because the wizard is
// the default and the wizard cannot always run: promptui needs a terminal, so
// without one the wizard's very first prompt (ui.SelectAction) failed and the
// install ended having done nothing. That is exactly what a piped install got,
// since scripts/remote-install.sh runs a bare `devexp install` with stdin
// still on the curl pipe.
type installMode int

const (
	// modeWizard: no flags and a terminal — ask.
	modeWizard installMode = iota
	// modeFlags: flags were given, so they are the answer.
	modeFlags
	// modeDefault: no flags and nobody to ask — install the documented
	// default rather than dying at a prompt.
	modeDefault
)

// chooseInstallMode picks where the answers come from. Pure — no terminal
// lookup, no printing — so every combination is checkable here, including the
// ones that need a pty to reach for real.
//
// The default arm is deliberately an install and not an error: resolveTargets
// already answers the target prompt this way when there is no terminal, and a
// run that half-degrades (one prompt falling back, the next one fatal) is
// worse than either rule applied consistently.
func chooseInstallMode(flagsProvided, isTerminal bool) installMode {
	switch {
	case flagsProvided:
		return modeFlags
	case isTerminal:
		return modeWizard
	default:
		return modeDefault
	}
}

// announceDefaultMode says that the wizard was skipped and why, so a run that
// installs more than the user would have picked never does it silently.
func announceDefaultMode() {
	ui.Info("No terminal to prompt on — installing everything with defaults.")
	// Every flag flagsProvided counts, so the hint cannot send anyone back to
	// a full install for want of the one that would have served them.
	ui.Info("To choose: --dry-run, --reinstall-mcps, --mcps-only, --agents-only, --skills-only, --target.")
	fmt.Println()
}

// labelList renders targets the way the user sees them named.
func labelList(targets []target) string {
	labels := make([]string, len(targets))
	for i, t := range targets {
		labels[i] = t.label()
	}
	return strings.Join(labels, ", ")
}

// announceAssetRoot tells the user which directory devexp installs from and
// how it was chosen, after any warning about a source checkout that was
// skipped.
func announceAssetRoot(src repo.Source) {
	if src.Warning != "" {
		ui.Warn(src.Warning)
	}
	if src.Embedded {
		ui.Info("Running standalone — using assets bundled in this binary.")
	}
	ui.Info(fmt.Sprintf("Asset root: %s (%s)", src.RepoDir, src.Origin))
	fmt.Println()
}
