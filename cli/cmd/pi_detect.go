package cmd

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ── Pi detection ──────────────────────────────────────────────────────────────
//
// Pi (@earendil-works/pi-coding-agent) installs a `pi` binary that prints a
// bare semver for --version. Unlike `kimi`, the name is not shared with a
// legacy CLI devexp knows of, so the only shapes are: a version devexp can
// use, one that is too old, and output that is not a version at all — some
// other binary called `pi`, which devexp skips rather than guesses about.

// piMinVersion is the oldest Pi devexp installs for. 0.99.0 is the release
// that made MCP built in: on an older Pi the mcp.json devexp writes is never
// read, so an install would report servers that never load.
const piMinVersion = "0.99.0"

// piProbeTimeout bounds the version probe, for the same reason
// kimiProbeTimeout does: `pi` on PATH is whatever binary carries that name.
var piProbeTimeout = 5 * time.Second

type piStatus int

const (
	piAbsent  piStatus = iota // nothing named `pi` on PATH
	piOK                      // Pi, at or above piMinVersion
	piTooOld                  // Pi, but older than that
	piUnknown                 // named `pi`, but its output is not a version
)

// piDetection is what a PATH lookup plus one version probe found.
type piDetection struct {
	status  piStatus
	version string
	raw     string
	err     error
}

// classifyPi turns one version probe into a detection. Pure, so every output
// shape is a table row in a test rather than a binary on PATH.
func classifyPi(out string, runErr error, min string) piDetection {
	raw := strings.TrimSpace(out)
	if runErr != nil {
		return piDetection{status: piUnknown, raw: raw, err: runErr}
	}
	// Pi prints only the version; anything around it means this is not Pi.
	m := kimiSemverRe.FindStringSubmatch(raw)
	if m == nil {
		return piDetection{status: piUnknown, raw: raw}
	}
	version := m[1] + "." + m[2] + "." + m[3]
	if compareVersion(version, min) < 0 {
		return piDetection{status: piTooOld, version: version, raw: raw}
	}
	return piDetection{status: piOK, version: version, raw: raw}
}

// notice explains a `pi` that was found but cannot be used, and returns ""
// when there is nothing to say.
func (p piDetection) notice() string {
	switch p.status {
	case piTooOld:
		return fmt.Sprintf("Pi %s found — devexp needs %s or newer (the first with built-in MCP); skipping Pi", p.version, piMinVersion)
	case piUnknown:
		if p.err != nil {
			return fmt.Sprintf("`pi --version` failed (%v)%s — skipping Pi", p.err, p.describeOutput())
		}
		return fmt.Sprintf("could not identify `pi --version` output (%s) — skipping Pi", p.describeRaw())
	}
	return ""
}

// describeRaw quotes and caps what the probe printed, because it is whatever
// some binary on PATH chose to write (see kimiDetection.describeRaw).
func (p piDetection) describeRaw() string {
	if p.raw == "" {
		return "no output"
	}
	raw := p.raw
	if len(raw) > kimiRawLimit {
		raw = raw[:kimiRawLimit] + "…"
	}
	return strconv.Quote(raw)
}

func (p piDetection) describeOutput() string {
	if p.raw == "" {
		return ""
	}
	return ", output " + p.describeRaw()
}

// runPiVersion is a package var so tests can answer for the probe.
var runPiVersion = func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), piProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pi", "--version")
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

// detectPi reports what the `pi` on PATH is. It probes only when there is
// something to probe.
func detectPi() piDetection {
	if !commandExists("pi") {
		return piDetection{status: piAbsent}
	}
	out, err := runPiVersion()
	return classifyPi(out, err, piMinVersion)
}
