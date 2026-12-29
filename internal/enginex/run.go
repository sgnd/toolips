package enginex

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sgnd/toolips/internal/confx"
)

// A long run is a command that runs an engine in a child process of its
// own: the same Toolips, started again without a shell, in its own session,
// so it goes on after the command that started it has answered. Each run
// has a folder in RunsRoot named by its ID:
//
//	lock    held (flock) by the child for its whole life; free means ended
//	run.json  the ID, the command's name, the child's PID and start time
//	out, err  what the child printed: the run's own answer
//	log     what the engine wrote, and when the run queued and started
//	queued  there while the run waits for another heavy run
//	exit    the child's exit code, written as it ends
//
// The lock is taken by the starter and handed to the child as an open file,
// so it is held from the first moment, and the kernel frees it when the
// child ends in any way: a crash leaves no lock that looks alive, and a PID
// is never trusted alone. heavy.lock in RunsRoot is held by the one run
// whose engine runs; the others wait for it.

// RunEnv names the run a child process belongs to.
const RunEnv = "TOOLIPS_RUN_ID"

// runKeep is how long an ended run's folder stays when nobody reads it.
const runKeep = 7 * 24 * time.Hour

// maxLogRead is the most bytes of the log one read returns.
const maxLogRead = 64 << 10

// The states of a run.
const (
	StateQueued  = "queued"  // waits for another heavy run
	StateRunning = "running" // the child runs
	StateDone    = "done"    // ended with exit 0
	StateFailed  = "failed"  // ended with another exit code
	StateLost    = "lost"    // ended without an answer: killed or crashed
)

var idPattern = regexp.MustCompile(`^[a-z2-7]{52}$`)

var (
	// ErrNoRun is an ID that names no run, or is not an ID at all.
	ErrNoRun = errors.New("no such run")
	// ErrRunning is a run that must end before this can be done.
	ErrRunning = errors.New("the run is still going")
)

// Run is one long run.
type Run struct {
	ID      string    `json:"id"`
	Command string    `json:"command"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	State   string    `json:"state"`
	Exit    int       `json:"exit"` // set when the state is done or failed
}

// Alive says the run's child still runs.
func (r Run) Alive() bool { return r.State == StateQueued || r.State == StateRunning }

// RunsRoot is the folder of the runs: "runs" beside the engines. Tests
// replace it.
var RunsRoot = func() (string, error) {
	dir, err := confx.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "runs"), nil
}

// NewID is 256 random bits in lowercase base32 without padding: 52 letters
// and digits that cannot name a path.
func NewID() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func runsDir() (string, error) {
	root, err := RunsRoot()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	return root, checkDir(root)
}

// runDir is the folder of run id, after the ID and the folder are checked.
func runDir(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("%w: %q is not a run ID", ErrNoRun, id)
	}
	root, err := runsDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, id)
	if _, err := os.Lstat(filepath.Join(dir, "run.json")); errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %s", ErrNoRun, id)
	}
	return dir, checkDir(dir)
}

func create(dir, name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
}

// Start begins a long run of command: the program self with args, without
// a shell or terminal input, in a session of its own. The caller may Wait
// on the returned process or leave it.
func Start(command, self string, args []string) (Run, *exec.Cmd, error) {
	if !RunsSupported {
		return Run{}, nil, errors.ErrUnsupported
	}
	root, err := runsDir()
	if err != nil {
		return Run{}, nil, err
	}
	prune(root)
	r := Run{ID: NewID(), Command: command, Started: time.Now().UTC().Truncate(time.Second), State: StateRunning}
	dir := filepath.Join(root, r.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return Run{}, nil, err
	}
	// The record is there before the child starts, which needs it; the PID
	// follows. A record with PID 0 is a run that is starting.
	err = writeRecord(dir, r)
	var c *exec.Cmd
	if err == nil {
		c, err = spawn(dir, r.ID, self, args)
	}
	if err == nil {
		afterSpawn()
		r.PID = c.Process.Pid
		if err = writeRecord(dir, r); err != nil {
			_ = c.Process.Kill()
		}
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return Run{}, nil, err
	}
	return r, c, nil
}

// afterSpawn runs between the start of the child and the record of its
// PID. Tests replace it to widen that window.
var afterSpawn = func() {}

func spawn(dir, id, self string, args []string) (*exec.Cmd, error) {
	var files []*os.File
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	for _, name := range []string{"lock", "out", "err", "log"} {
		f, err := create(dir, name)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	if err := lock(files[0], false); err != nil {
		return nil, err
	}
	c := exec.Command(self, args...)
	c.Stdout, c.Stderr = files[1], files[2]
	c.ExtraFiles = files[:1] // the child's fd 3 keeps the lock
	c.Env = append(os.Environ(), RunEnv+"="+id)
	detach(c)
	return c, c.Start()
}

// writeRecord writes run.json whole or not at all: a new file, renamed
// over the old one.
func writeRecord(dir string, r Run) error {
	tmp := filepath.Join(dir, "run.json.new")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(tmp, filepath.Join(dir, "run.json"))
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// Look reads run id and its state.
func Look(id string) (Run, error) {
	dir, err := runDir(id)
	if err != nil {
		return Run{}, err
	}
	return look(dir)
}

func look(dir string) (Run, error) {
	var r Run
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err == nil && r.ID != filepath.Base(dir) {
		err = errors.New("run.json names another run")
	}
	if err != nil {
		return Run{}, fmt.Errorf("run %s: %w", filepath.Base(dir), err)
	}
	_, qerr := os.Lstat(filepath.Join(dir, "queued"))
	code, xerr := os.ReadFile(filepath.Join(dir, "exit"))
	switch {
	case held(filepath.Join(dir, "lock")) && qerr == nil:
		r.State = StateQueued
	case held(filepath.Join(dir, "lock")):
		r.State = StateRunning
	case xerr == nil:
		r.Exit, _ = strconv.Atoi(strings.TrimSpace(string(code)))
		r.State = StateDone
		if r.Exit != 0 {
			r.State = StateFailed
		}
	default:
		r.State = StateLost
	}
	return r, nil
}

// List is every run, the newest first. It removes the folders of runs
// that ended more than seven days after they started.
func List() ([]Run, error) {
	root, err := runsDir()
	if err != nil {
		return nil, err
	}
	prune(root)
	return runs(root), nil
}

func runs(root string) []Run {
	ents, _ := os.ReadDir(root)
	list := []Run{}
	for _, e := range ents {
		if !idPattern.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if checkDir(dir) != nil {
			continue
		}
		if r, err := look(dir); err == nil {
			list = append(list, r)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Started.After(list[j].Started) })
	return list
}

func prune(root string) {
	for _, r := range runs(root) {
		if !r.Alive() && time.Since(r.Started) > runKeep {
			_ = os.RemoveAll(filepath.Join(root, r.ID))
		}
	}
}

// ReadLog is the log of run id from byte offset on, at most 64 KiB, and
// the offset after it.
func ReadLog(id string, offset int64) (string, int64, error) {
	dir, err := runDir(id)
	if err != nil {
		return "", offset, err
	}
	f, err := os.Open(filepath.Join(dir, "log"))
	if err != nil {
		return "", offset, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, offset, 1<<62), maxLogRead))
	return string(b), offset + int64(len(b)), err
}

// Answer is what an ended run printed on its standard output and error.
func Answer(id string) (stdout, stderr []byte, err error) {
	dir, err := runDir(id)
	if err != nil {
		return nil, nil, err
	}
	stdout, err = os.ReadFile(filepath.Join(dir, "out"))
	if err == nil {
		stderr, err = os.ReadFile(filepath.Join(dir, "err"))
	}
	return stdout, stderr, err
}

// RemoveRun deletes the folder of an ended run.
func RemoveRun(id string) error {
	dir, err := runDir(id)
	if err != nil {
		return err
	}
	r, err := look(dir)
	if err == nil && r.Alive() {
		return ErrRunning
	}
	return os.RemoveAll(dir)
}

// Stop sends SIGTERM to the process group of the child of run id (the
// child leads it, and the engine is in it), only while the run's lock is
// held: the lock is held by that child alone, and a live process keeps its
// PID and its group's ID, so they name that run and nothing else. The child
// removes its unfinished output and ends with CANCELLED. A run that ended
// already, or is still starting (no PID yet), is left as it is.
//
// The request is recorded first: the signal reaches the engine too, and the
// child may see the engine end before its own signal handler runs.
func Stop(id string) (Run, error) {
	dir, err := runDir(id)
	if err != nil {
		return Run{}, err
	}
	r, err := look(dir)
	if err != nil || !r.Alive() || r.PID <= 0 {
		return r, err
	}
	if f, err := create(dir, "stop"); err == nil {
		_ = f.Close()
	} else if !errors.Is(err, os.ErrExist) {
		return r, err
	}
	return r, terminate(r.PID)
}

// Child is the run of a process that a long run started, open for the
// process to report into.
type Child struct {
	dir   string
	log   *os.File
	heavy *os.File
}

// OpenChild is the run named by RunEnv, or nil when the variable is not
// set. The variable is removed, so the engine does not inherit it.
func OpenChild() (*Child, error) {
	id, ok := os.LookupEnv(RunEnv)
	if !ok {
		return nil, nil
	}
	_ = os.Unsetenv(RunEnv)
	dir, err := runDir(id)
	if err != nil {
		return nil, err
	}
	keepLockFromEngine()
	log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, err
	}
	return &Child{dir: dir, log: log}, nil
}

// Log is where the engine's messages go.
func (c *Child) Log() io.Writer { return c.log }

func (c *Child) logf(format string, a ...any) {
	fmt.Fprintf(c.log, time.Now().UTC().Format(time.RFC3339)+" toolips: "+format+"\n", a...)
}

// Heavy waits until no other run's engine runs, and holds that place until
// the process ends.
func (c *Child) Heavy() error {
	if c.heavy != nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(c.dir), "heavy.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if lock(f, false) != nil {
		q, err := create(c.dir, "queued")
		if err == nil {
			_ = q.Close()
		}
		c.logf("queued: another run goes first")
		err = lock(f, true)
		_ = os.Remove(filepath.Join(c.dir, "queued"))
		if err != nil {
			_ = f.Close()
			return err
		}
	}
	c.heavy = f
	c.logf("started")
	return nil
}

// StopAsked says --stop asked this run to stop.
func (c *Child) StopAsked() bool {
	_, err := os.Lstat(filepath.Join(c.dir, "stop"))
	return err == nil
}

// Finish records the exit code of the run.
func (c *Child) Finish(code int) {
	if f, err := create(c.dir, "exit"); err == nil {
		_, _ = f.WriteString(strconv.Itoa(code))
		_ = f.Close()
	}
}
