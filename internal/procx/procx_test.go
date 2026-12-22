package procx

import (
	"os"
	"runtime"
	"slices"
	"testing"
)

// fakeTable is a process table for the tests: pid -> process.
type fakeTable map[int]Proc

func (f fakeTable) Proc(pid int) (Proc, bool) { p, ok := f[pid]; return p, ok }

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestAncestorAgent(t *testing.T) {
	agentEnv := env(map[string]string{"CLAUDECODE": "1"})
	for _, c := range []struct {
		name  string
		table fakeTable
		want  string
	}{
		{"no agent above", fakeTable{10: {PPID: 5, Name: "zsh"}, 5: {PPID: 1, Name: "Terminal"}, 1: {Name: "launchd"}}, ""},
		{"the parent holds the variable", fakeTable{10: {PPID: 1, Name: "sh", Env: agentEnv}}, "CLAUDECODE"},
		{"a grandparent holds it, the shell between has none", fakeTable{
			10: {PPID: 7, Name: "sh", Env: env(nil)}, 7: {PPID: 1, Name: "node", Env: agentEnv}}, "CLAUDECODE"},
		{"an empty variable is no marker", fakeTable{10: {PPID: 1, Name: "sh", Env: env(map[string]string{"CLAUDECODE": ""})}}, ""},
		{"known harness name, environment unreadable", fakeTable{
			10: {PPID: 7, Name: "sh"}, 7: {PPID: 1, Name: "claude"}}, "Claude Code"},
		{"known harness name with a path and case", fakeTable{10: {PPID: 1, Name: "/usr/local/bin/Codex"}}, "Codex"},
		{"windows program name", fakeTable{10: {PPID: 1, Name: "codex.exe"}}, "Codex"},
		{"node harness, the script names it", fakeTable{
			10: {PPID: 7, Name: "sh"},
			7:  {PPID: 1, Name: "node", Args: []string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}}}, "Claude Code"},
		{"node harness on windows", fakeTable{
			10: {PPID: 1, Name: "node.exe", Args: []string{`C:\Program Files\nodejs\node.exe`, `C:\Users\a\AppData\Roaming\npm\node_modules\@google\gemini-cli\dist\index.js`}}}, "Gemini CLI"},
		{"argv[0] names it under another process name", fakeTable{
			10: {PPID: 1, Name: "bun", Args: []string{"/home/a/.local/bin/opencode", "run"}}}, "OpenCode"},
		{"node with a flag before the script", fakeTable{
			10: {PPID: 1, Name: "node", Args: []string{"node", "--no-warnings", "/x/claude-code/cli.js"}}}, "Claude Code"},
		{"python -m names the module", fakeTable{
			10: {PPID: 1, Name: "python3", Args: []string{"python3", "-m", "aider"}}}, "Aider"},
		{"flags only, no harness", fakeTable{
			10: {PPID: 1, Name: "node", Args: []string{"node", "--a", "--b", "/home/a/build.js"}}}, ""},
		{"a person's node script is not an agent", fakeTable{
			10: {PPID: 1, Name: "node", Args: []string{"node", "/home/a/proj/build.js"}}}, ""},
		{"a name that only contains a harness name is not one", fakeTable{
			10: {PPID: 1, Name: "node", Args: []string{"node", "/home/a/my-claude-code-notes/x.js"}}}, ""},
		{"a loop ends the walk", fakeTable{10: {PPID: 11, Name: "a"}, 11: {PPID: 10, Name: "b"}}, ""},
		{"a missing process ends the walk", fakeTable{10: {PPID: 99, Name: "a"}}, ""},
	} {
		if got := AncestorAgent(c.table, 10); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// shellChain is a table of n shells above pid 10, the last one a child of
// init (pid 1).
func shellChain(n int) fakeTable {
	table := fakeTable{}
	for i := 10; i < 10+n; i++ {
		table[i] = Proc{PPID: i + 1, Name: "sh"}
	}
	table[10+n-1] = Proc{PPID: 1, Name: "sh"}
	return table
}

// A chain longer than the walk reads counts as an agent: what lies above
// the last process read is unknown.
func TestAncestorAgentLongChainCountsAsAgent(t *testing.T) {
	if got := AncestorAgent(shellChain(maxAncestors), 10); got != "" {
		t.Errorf("a chain of %d shells under init: %q, want a person", maxAncestors, got)
	}
	if got := AncestorAgent(shellChain(maxAncestors+1), 10); got == "" {
		t.Errorf("a chain of %d shells: a person, want an agent", maxAncestors+1)
	}
}

func TestEnvAgent(t *testing.T) {
	for _, k := range AgentEnv {
		if got := EnvAgent(env(map[string]string{k: "1"})); got != k {
			t.Errorf("%s=1: %q", k, got)
		}
	}
	if got := EnvAgent(env(map[string]string{"USER": "ana"})); got != "" {
		t.Errorf("no marker: %q", got)
	}
}

func TestParseProcStat(t *testing.T) {
	ppid, name, ok := parseProcStat("812 (my (odd) prog) S 77 812 812 0 -1")
	if !ok || ppid != 77 || name != "my (odd) prog" {
		t.Errorf("%d %q %v", ppid, name, ok)
	}
	if ppid, name, ok := parseProcStat("1 (x) S 5"); !ok || ppid != 5 || name != "x" {
		t.Errorf("the shortest stat line: %d %q %v", ppid, name, ok)
	}
	for _, bad := range []string{"", "812 no parens", "1 (x) S"} {
		if _, _, ok := parseProcStat(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestProcArgs(t *testing.T) {
	raw := []byte{2, 0, 0, 0}
	raw = append(raw, "/bin/sh\x00\x00\x00sh\x00-c\x00CLAUDECODE=1\x00A=b=c\x00\x00junk"...)
	args, lines := procArgs(raw)
	if !slices.Equal(args, []string{"sh", "-c"}) {
		t.Errorf("args %q", args)
	}
	get := envLookup(lines)
	if v := get("CLAUDECODE"); v != "1" {
		t.Errorf("CLAUDECODE: %q", v)
	}
	if v := get("A"); v != "b=c" {
		t.Errorf("A: %q", v)
	}
	if v := get("sh"); v != "" {
		t.Error("an argument counted as a variable")
	}
	if a, e := procArgs([]byte{1}); a != nil || e != nil {
		t.Error("a short buffer")
	}
}

// The table of this system finds this test process and its parent, with its
// command line, on the systems that have one.
func TestSystemTableReadsThisProcess(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("no process table on " + runtime.GOOS)
	}
	p, ok := systemTable().Proc(os.Getpid())
	if !ok {
		t.Fatal("this process is not in the table")
	}
	if p.PPID != os.Getppid() {
		t.Errorf("parent %d, want %d", p.PPID, os.Getppid())
	}
	if len(p.Args) == 0 || p.Name == "" {
		t.Errorf("name %q, args %q", p.Name, p.Args)
	}
	// Where the table reads the environment, a variable this process was
	// started with is in it.
	if home := os.Getenv("HOME"); home != "" && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
		if p.Env == nil || p.Env("HOME") != home {
			t.Error("the environment of this process was not read")
		}
	}
}

// A process ID that no process has is not in the table.
func TestSystemTableHasNoMissingProcess(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("no process table on " + runtime.GOOS)
	}
	if p, ok := systemTable().Proc(1 << 30); ok {
		t.Errorf("found %+v for a process ID no process has", p)
	}
}

// The scan of the command line ends at its last entry and at the entry
// maxArgScan, also when every entry is a flag or -m is the last one.
func TestProgramAgentScanEdges(t *testing.T) {
	flags := []string{"node", "-a", "-b", "-c", "-d", "-e", "-f", "-g"} // seven flags
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"only flags", []string{"node", "--x"}, ""},
		{"-m last", []string{"python", "-m"}, ""},
		{"the agent at entry maxArgScan", append(slices.Clone(flags), "claude"), "Claude Code"},
		{"the agent after entry maxArgScan", append(slices.Clone(flags), "-h", "claude"), ""},
	} {
		if got := programAgent(Proc{Name: "node", Args: c.args}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// procArgs stops at the end of the buffer wherever it ends, and the
// environment ends at the first empty entry.
func TestProcArgsStopsAtTheEnds(t *testing.T) {
	for _, c := range []struct {
		name      string
		argc      byte
		rest      string
		args, env []string
	}{
		{"only padding after the path", 1, "/bin/sh\x00\x00", nil, nil},
		{"fewer arguments than argc", 5, "/bin/sh\x00\x00a", []string{"a"}, nil},
		{"the environment to the end", 1, "/bin/sh\x00a\x00X=1", []string{"a"}, []string{"X=1"}},
		{"strings after the environment", 1, "/bin/sh\x00a\x00X=1\x00\x00apple=1", []string{"a"}, []string{"X=1"}},
	} {
		args, env := procArgs(append([]byte{c.argc, 0, 0, 0}, c.rest...))
		if !slices.Equal(args, c.args) || !slices.Equal(env, c.env) {
			t.Errorf("%s: args %q, env %q; want %q, %q", c.name, args, env, c.args, c.env)
		}
	}
}
