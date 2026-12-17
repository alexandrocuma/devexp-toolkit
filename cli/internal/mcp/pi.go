package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"devexp/internal/ui"
)

// ── Pi ────────────────────────────────────────────────────────────────────────
//
// Pi reads its user-level MCP servers from the "mcpServers" object of
// <root>/mcp.json (root: $PI_CODING_AGENT_DIR, else ~/.pi/agent) — the same
// shape Kimi uses, so the merge, ownership and pruning rules are Kimi's
// (installServers). What differs, read from Pi 1.10's own loader
// (@earendil-works/pi-mcp config.js and pi's core/resolve-config-value.js):
//
//   - One invalid entry is reported and skipped; the rest of the file still
//     loads. So a bad entry costs that server, not every server.
//   - `type` is optional and, when present, is stdio, http or
//     streamable-http. The legacy sse transport is rejected outright.
//   - Pi expands values in env and headers: `$NAME` and `${NAME}` are
//     environment references, and a value that starts with `!` is run as a
//     shell command. devexp resolves every value at install time
//     (resolve.go), so what it writes must stay literal — a token that
//     happens to contain `$` or start with `!` would otherwise be rewritten,
//     or executed. Pi's escapes are `$$` for `$` and `$!` for `!`.
//
// The file is strict JSON: Pi parses it with JSON.parse.

// piServerName is Pi's rule for a server name.
var piServerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// piEntry is one mcpServers member as devexp writes it for Pi.
//
// type is always written out, as for Kimi, so an entry devexp wrote cannot
// change meaning if Pi's inference from command or url ever does.
type piEntry struct {
	Type    string            `json:"type"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// piLiteral escapes a resolved value so Pi's config resolver reads it back
// unchanged: every `$` becomes `$$`, and a leading `!` — which would make Pi
// run the whole value as a command — becomes `$!`.
func piLiteral(v string) string {
	v = strings.ReplaceAll(v, "$", "$$")
	if strings.HasPrefix(v, "!") {
		v = "$" + v
	}
	return v
}

func piLiterals(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = piLiteral(v)
	}
	return out
}

func piEntryFor(r resolved) piEntry {
	switch r.transport {
	case "http":
		return piEntry{Type: "http", URL: r.url, Headers: piLiterals(r.headers)}
	case "sse":
		// Written as it stands and rejected by validatePiEntry, so the
		// registry entry is reported rather than quietly turned into
		// something Pi would connect to differently.
		return piEntry{Type: "sse", URL: r.url, Headers: piLiterals(r.headers)}
	case "stdio", "":
		return piEntry{Type: "stdio", Command: r.command, Args: r.args, Env: piLiterals(r.env)}
	}
	return piEntry{Type: r.transport, Command: r.command, Args: r.args, Env: piLiterals(r.env)}
}

// validatePiEntry mirrors Pi 1.10's validateMcpServerConfig for the fields
// devexp writes, and for the base fields a user's own entry may carry.
// Unknown keys are accepted, because Pi keeps them.
func validatePiEntry(raw json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return errors.New("is not a JSON object")
	}
	if err := piBaseFields(obj); err != nil {
		return err
	}
	var typ string
	if t, ok := obj["type"]; ok {
		if err := json.Unmarshal(t, &typ); err != nil {
			return errors.New("type is not a string")
		}
	}
	if typ == "sse" {
		return errors.New("the legacy SSE transport is not supported; use the streamable HTTP URL")
	}
	if isJSONString(obj["url"]) && (typ == "" || typ == "http" || typ == "streamable-http") {
		var u string
		_ = json.Unmarshal(obj["url"], &u)
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return errors.New("url must be an http or https URL")
		}
		if h, ok := obj["headers"]; ok && !isStringMap(h) {
			return errors.New("headers must map names to strings")
		}
		return nil
	}
	if isJSONString(obj["command"]) && (typ == "" || typ == "stdio") {
		if a, ok := obj["args"]; ok && !isStringSlice(a) {
			return errors.New("args must be an array of strings")
		}
		if e, ok := obj["env"]; ok && !isStringMap(e) {
			return errors.New("env must map names to strings")
		}
		if c, ok := obj["cwd"]; ok && !isJSONString(c) {
			return errors.New("cwd must be a string")
		}
		return nil
	}
	return errors.New(`needs either "command" (stdio) or "url" (streamable HTTP)`)
}

// piBaseFields checks the fields every Pi entry may carry, whatever its type.
func piBaseFields(obj map[string]json.RawMessage) error {
	if v, ok := obj["enabled"]; ok {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return errors.New("enabled must be a boolean")
		}
	}
	if v, ok := obj["description"]; ok && !isJSONString(v) {
		return errors.New("description must be a string")
	}
	if v, ok := obj["timeout"]; ok {
		var n float64
		if json.Unmarshal(v, &n) != nil || !(n > 0) {
			return errors.New("timeout must be a positive number of seconds")
		}
	}
	return nil
}

func isStringMap(raw json.RawMessage) bool {
	var m map[string]string
	return !isJSONNull(raw) && json.Unmarshal(raw, &m) == nil
}

func isStringSlice(raw json.RawMessage) bool {
	var s []string
	if isJSONNull(raw) || json.Unmarshal(raw, &s) != nil {
		return false
	}
	// encoding/json decodes a null element into "" without complaint; Pi
	// requires every element to be a string.
	var elems []json.RawMessage
	if json.Unmarshal(raw, &elems) != nil {
		return false
	}
	for _, e := range elems {
		if !isJSONString(e) {
			return false
		}
	}
	return true
}

var piDialect = dialect{
	cli:      "Pi",
	entryFor: func(r resolved) any { return piEntryFor(r) },
	validate: validatePiEntry,
	nullWarning: func(path string) string {
		return fmt.Sprintf(`%q has "mcpServers": null, which Pi does not read as a set of servers. devexp repairs it if it writes anything below; if it writes nothing, replace it with {} by hand.`, path)
	},
	invalidWarning: func(path, name string, err error) string {
		return fmt.Sprintf("%q: the %q entry is one Pi rejects (%v) — Pi skips it and loads the rest. devexp left it alone; fix or remove it.", path, name, err)
	},
}

// InstallPi merges mcps into the "mcpServers" object of Pi's mcp.json, by
// InstallKimi's rules: owned is the manifest's record of the entries devexp
// wrote, and the returned map replaces it. An MCP whose name Pi would refuse
// is skipped before anything is written.
func InstallPi(mcps []MCP, env map[string]string, path string, owned map[string]string, dryRun, reinstall bool) (map[string]string, error) {
	var ok []MCP
	for _, m := range mcps {
		if !piServerName.MatchString(m.Name) {
			// A name Pi refuses never loads, whatever the entry holds; writing
			// it would only leave a line Pi reports at every start.
			ui.Skipped(m.Name, "Pi accepts only letters, digits, _ and - in a server name")
			continue
		}
		ok = append(ok, m)
	}
	return installServers(piDialect, ok, env, path, owned, dryRun, reinstall)
}
