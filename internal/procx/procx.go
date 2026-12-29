// Package procx finds out whether an AI agent started this program, from
// the environment and from the processes above it.
package procx

import (
	"bytes"
	"encoding/binary"
	"path"
	"strconv"
	"strings"
	"sync"
)

// AgentEnv are variables that the hosts of AI agents set in the programs
// they start. One of them set, and not empty, means an agent. A variable
// that people also have in their own shell (a token, a model name, an
// editor's terminal) is left out, so that it does not stop a person.
var AgentEnv = []string{
	"AI_AGENT", // a name any agent may set for the tools it runs
	"CLAUDECODE", "CLAUDE_CODE", "CLAUDE_CODE_ENTRYPOINT",
	"CODEX_SANDBOX", "CODEX_CI", "CODEX_THREAD_ID",
	"GEMINI_CLI",
	"CURSOR_AGENT",
	"OPENCODE_CLIENT",
	"AUGMENT_AGENT",
	"ANTIGRAVITY_AGENT",
	"COPILOT_CLI", "COPILOT_AGENT_SESSION_ID",
	"CI",
}

// EnvAgent is the first variable of AgentEnv that get finds set, or "".
func EnvAgent(get func(string) string) string {
	for _, k := range AgentEnv {
		if get(k) != "" {
			return k
		}
	}
	return ""
}

// Proc is what can be learnt about one process above this one.
type Proc struct {
	PPID int
	Name string // the program's name, as the system lists it
	// Args is the command line; nil when the system does not let this user
	// read it. A node program's Name is "node": an entry of Args names the
	// harness.
	Args []string
	// Env reads a variable of the process; nil when the system does not
	// let this user read its environment.
	Env func(string) string
}

// Table lists processes by id.
type Table interface {
	Proc(pid int) (Proc, bool)
}

// maxAncestors bounds the walk up the process tree. A longer chain counts
// as an agent (see AncestorAgent).
const maxAncestors = 64

// deepChain is what AncestorAgent names when the chain above is longer than
// it reads.
var deepChain = "unknown (more than " + strconv.Itoa(maxAncestors) + " processes above)"

// maxArgScan bounds how many entries after the program are read.
const maxArgScan = 8

// agentPrograms are the program names of agent harnesses (the base name
// without an extension, in lower case).
var agentPrograms = map[string]string{
	"claude":       "Claude Code",
	"codex":        "Codex",
	"cursor-agent": "Cursor",
	"gemini":       "Gemini CLI",
	"opencode":     "OpenCode",
	"openhands":    "OpenHands",
	"goose":        "Goose",
	"aider":        "Aider",
	"cline":        "Cline",
	"kiro":         "Kiro",
	"kiro-cli":     "Kiro",
	"kimi":         "Kimi Code",
	"droid":        "Factory",
	"copilot":      "GitHub Copilot",
}

// agentPackages are folder names a harness's script lives in (an npm
// package such as .../claude-code/cli.js); a whole path part must match.
var agentPackages = map[string]string{
	"claude-code":  "Claude Code",
	"gemini-cli":   "Gemini CLI",
	"codex-cli":    "Codex",
	"cursor-agent": "Cursor",
	"opencode-ai":  "OpenCode",
	"kimi-cli":     "Kimi Code",
	"kiro-cli":     "Kiro",
	"copilot":      "GitHub Copilot",
}

// slashed is a path with Windows separators turned into slashes, so that
// one rule reads the paths of every system.
func slashed(n string) string { return strings.ReplaceAll(n, `\`, "/") }

// baseAgent is the agent a program name or path names, or "".
func baseAgent(n string) string {
	base := strings.ToLower(path.Base(slashed(n)))
	base = strings.TrimSuffix(base, path.Ext(base))
	return agentPrograms[base]
}

// programAgent is the agent a process's name or command line names, or "".
// The name and the program are matched by base name. Of the entries after
// the program (the first maxArgScan), flags are skipped and the first other
// entry is matched by base name and by path part; after -m, the next entry
// is the module and is the one matched.
func programAgent(p Proc) string {
	if a := baseAgent(p.Name); a != "" {
		return a
	}
	if len(p.Args) > 0 {
		if a := baseAgent(p.Args[0]); a != "" {
			return a
		}
	}
	for i := 1; i < len(p.Args) && i <= maxArgScan; i++ {
		arg := p.Args[i]
		if arg == "-m" {
			if i+1 < len(p.Args) {
				return baseAgent(p.Args[i+1])
			}
			return ""
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if a := baseAgent(arg); a != "" {
			return a
		}
		for _, part := range strings.Split(slashed(arg), "/") {
			if a, ok := agentPackages[strings.ToLower(part)]; ok {
				return a
			}
		}
		return ""
	}
	return ""
}

// AncestorAgent names the AI agent among pid and the processes above it,
// or is "". It is the agent variable a process holds, or the harness its
// name or command line shows. A chain of more than maxAncestors processes
// counts as an agent, because what lies above the last one read is not
// known. A program that clears its own variables does not change the
// processes above it. What the walk cannot see: a process that left the
// tree (it forked, and its parent exited) has init as its parent, so
// whatever started it is no longer above it.
func AncestorAgent(t Table, pid int) string {
	seen := map[int]bool{}
	for i := 0; pid > 1 && !seen[pid]; i++ {
		if i == maxAncestors {
			return deepChain
		}
		seen[pid] = true
		p, ok := t.Proc(pid)
		if !ok {
			return ""
		}
		if p.Env != nil {
			if a := EnvAgent(p.Env); a != "" {
				return a
			}
		}
		if a := programAgent(p); a != "" {
			return a
		}
		pid = p.PPID
	}
	return ""
}

// ParentAgent is AncestorAgent for the parent of the running program,
// worked out once.
var ParentAgent = sync.OnceValue(func() string { return AncestorAgent(systemTable(), parentPID()) })

// parseProcStat reads the parent id and the name from /proc/PID/stat
// ("pid (name) state ppid ..."; the name may hold spaces and brackets).
func parseProcStat(s string) (ppid int, name string, ok bool) {
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return 0, "", false
	}
	rest := strings.Fields(s[end+1:])
	if len(rest) < 2 {
		return 0, "", false
	}
	ppid, err := strconv.Atoi(rest[1])
	return ppid, s[open+1 : end], err == nil
}

// procArgs is the command line and the environment lines of a macOS
// kern.procargs2 buffer: argc, the program path, padding, argc arguments,
// then KEY=value lines.
func procArgs(raw []byte) (args, env []string) {
	if len(raw) < 4 {
		return nil, nil
	}
	argc := int(binary.LittleEndian.Uint32(raw))
	parts := bytes.Split(raw[4:], []byte{0})
	i := 1 // the program path
	for i < len(parts) && len(parts[i]) == 0 {
		i++
	}
	for n := 0; n < argc && i < len(parts); n, i = n+1, i+1 {
		args = append(args, string(parts[i]))
	}
	for ; i < len(parts) && len(parts[i]) > 0; i++ {
		env = append(env, string(parts[i]))
	}
	return args, env
}

// envLookup reads variables from KEY=value lines.
func envLookup(lines []string) func(string) string {
	return func(k string) string {
		for _, l := range lines {
			if v, ok := strings.CutPrefix(l, k+"="); ok {
				return v
			}
		}
		return ""
	}
}
