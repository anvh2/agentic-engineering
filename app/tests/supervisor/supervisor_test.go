package supervisor_test

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The supervisor is a shell script that drives a real process lifecycle, so
// these tests run it against fakeantra (testdata), an arm64 executable that
// holds the runtime lock and serves the CLI socket like Antra does. No Antra
// build, no harness and no inference are involved.

var (
	buildOnce sync.Once
	fakeExe   string
	buildErr  error
)

func fake(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("the supervisor targets Apple Silicon macOS")
	}
	for _, tool := range []string{"sqlite3", "lsof", "python3", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fakeantra")
		if err != nil {
			buildErr = err
			return
		}
		fakeExe = filepath.Join(dir, "Antra")
		out, err := exec.Command("go", "build", "-o", fakeExe, "./testdata/fakeantra").CombinedOutput()
		if err != nil {
			buildErr = errors.New(string(out))
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return fakeExe
}

type env struct {
	t     *testing.T
	root  string
	data  string
	db    string
	state string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	fake(t)
	// Unix socket paths are limited to 104 bytes on macOS: keep them short.
	root, err := os.MkdirTemp("/tmp", "asup")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, root: root, data: filepath.Join(root, "data")}
	e.db = filepath.Join(e.data, "collaboration.sqlite")
	e.state = e.data + ".supervisor"
	if err := os.MkdirAll(e.data, 0o700); err != nil {
		t.Fatal(err)
	}
	// WAL like Antra's database: once the last connection closes, the -shm
	// file is gone and a read-only connection can no longer open it.
	e.sql(`pragma journal_mode=wal;
		create table schema_migrations(version integer primary key);
		create table executions(id integer primary key, phase text not null);
		create table execution_turns(id integer primary key);
		create table launches(id integer primary key, mode text);
		create table shutdowns(id integer primary key, mode text);
		insert into schema_migrations values (59);`)
	t.Cleanup(func() {
		e.killAll()
		_ = os.RemoveAll(root)
	})
	return e
}

// bundle makes an Antra.app whose executable behaves as mode.
func (e *env) bundle(name, mode string) string {
	e.t.Helper()
	app := filepath.Join(e.root, name+".app")
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		e.t.Fatal(err)
	}
	data, err := os.ReadFile(fakeExe)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(macos, "Antra"), data, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(macos, "mode"), []byte(mode), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return app
}

// startInstance runs app as the instance that is live before the upgrade.
func (e *env) startInstance(app string) int {
	e.t.Helper()
	cmd := exec.Command(filepath.Join(app, "Contents", "MacOS", "Antra"))
	cmd.Env = append(os.Environ(), "AE_DATA_DIR="+e.data)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := net.Dial("unix", filepath.Join(e.data, "antra-cli.sock")); err == nil {
			_ = conn.Close()
			return cmd.Process.Pid
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatal("the instance never became ready")
	return 0
}

func (e *env) supervise(args ...string) (int, string) {
	e.t.Helper()
	script, err := filepath.Abs("../../tools/antra-supervisor.sh")
	if err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{script}, append(args, "--data-dir", e.data)...)...)
	cmd.Env = append(os.Environ(), "ANTRA_SUPERVISOR_READY_TIMEOUT=10", "ANTRA_SUPERVISOR_STOP_TIMEOUT=10")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), string(out)
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return 0, string(out)
}

func (e *env) upgrade(candidate, knownGood string, extra ...string) (int, string) {
	return e.supervise(append([]string{"upgrade", "--candidate", candidate, "--known-good", knownGood, "--quiet-seconds", "2"}, extra...)...)
}

func (e *env) sql(statement string) string {
	e.t.Helper()
	out, err := exec.Command("sqlite3", e.db, statement).CombinedOutput()
	if err != nil {
		e.t.Fatalf("sqlite3 %q: %v: %s", statement, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (e *env) snapshot() map[string]string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.state, "state.json"))
	if err != nil {
		e.t.Fatal(err)
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// holder returns the pid holding the runtime lock, 0 when none.
func (e *env) holder() int {
	out, _ := exec.Command("lsof", "-t", "--", filepath.Join(e.data, "runtime.lock")).Output()
	pid, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
	return pid
}

func (e *env) killAll() {
	for range 5 {
		pid := e.holder()
		if pid == 0 {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		time.Sleep(100 * time.Millisecond)
	}
}

func TestUpgradeStopsTheOldInstanceGracefullyAndStartsAHealthyCandidate(t *testing.T) {
	e := newEnv(t)
	old := e.startInstance(e.bundle("old", "good-old"))
	code, out := e.upgrade(e.bundle("candidate", "good-candidate"), e.bundle("known", "good-known"))
	if code != 0 {
		t.Fatalf("upgrade = %d\n%s", code, out)
	}
	if got := e.sql("select group_concat(mode) from shutdowns"); got != "good-old" {
		t.Fatalf("shutdowns = %q: the old instance was not stopped through its SIGTERM path", got)
	}
	if got := e.sql("select group_concat(mode) from launches"); got != "good-old,good-candidate" {
		t.Fatalf("launches = %q", got)
	}
	s := e.snapshot()
	if s["phase"] != "running-candidate" || s["previous_pid"] != strconv.Itoa(old) || s["restarts"] != "1" {
		t.Fatalf("state = %v", s)
	}
	if pid := e.holder(); pid == 0 || strconv.Itoa(pid) != s["running_pid"] {
		t.Fatalf("lock holder %d, state running_pid %s", pid, s["running_pid"])
	}
	backup := s["backup"]
	if out, err := exec.Command("sqlite3", backup, "pragma integrity_check; select max(version) from schema_migrations;").Output(); err != nil || strings.Fields(string(out))[1] != "59" {
		t.Fatalf("backup %s: %q, %v", backup, out, err)
	}
}

func TestACandidateThatFailsTwiceIsRolledBackToTheKnownGoodBundle(t *testing.T) {
	e := newEnv(t)
	e.startInstance(e.bundle("old", "good-old"))
	code, out := e.upgrade(e.bundle("candidate", "crash"), e.bundle("known", "good-known"))
	if code != 1 {
		t.Fatalf("upgrade = %d, want 1 (rolled back)\n%s", code, out)
	}
	s := e.snapshot()
	if s["phase"] != "rolled-back" || s["restarts"] != "2" {
		t.Fatalf("state = %v", s)
	}
	if got := e.sql("select group_concat(mode) from launches"); got != "good-old,good-known" {
		t.Fatalf("launches = %q", got)
	}
	if strings.Count(out, "candidate attempt") != 2 {
		t.Fatalf("want exactly two candidate attempts:\n%s", out)
	}
	if _, err := os.Stat(s["failed_evidence"]); err != nil {
		t.Fatalf("failed evidence: %v", err)
	}
}

func TestADatabaseTheCandidateMigratedIsRestoredFromTheBackupOnRollback(t *testing.T) {
	e := newEnv(t)
	e.startInstance(e.bundle("old", "good-old"))
	code, out := e.upgrade(e.bundle("candidate", "migrate-crash"), e.bundle("known", "good-known"))
	if code != 1 {
		t.Fatalf("upgrade = %d\n%s", code, out)
	}
	if got := e.sql("select max(version) from schema_migrations"); got != "59" {
		t.Fatalf("schema after rollback = %s, want the backup's 59", got)
	}
	migrated := filepath.Join(e.snapshot()["failed_evidence"], "collaboration.sqlite")
	got, err := exec.Command("sqlite3", migrated, "select max(version) from schema_migrations").Output()
	if err != nil || strings.TrimSpace(string(got)) != "61" {
		t.Fatalf("migrated copy %s = %q, %v; want it kept as evidence", migrated, got, err)
	}
	if e.snapshot()["phase"] != "rolled-back" {
		t.Fatalf("state = %v", e.snapshot())
	}
}

func TestAnInstanceThatStartsATurnWhileIdleFailsTheHealthCheck(t *testing.T) {
	e := newEnv(t)
	e.startInstance(e.bundle("old", "good-old"))
	code, out := e.upgrade(e.bundle("candidate", "busy"), e.bundle("known", "good-known"))
	if code != 1 || !strings.Contains(out, "a turn was created without an Owner or Lead action") {
		t.Fatalf("upgrade = %d\n%s", code, out)
	}
	if e.snapshot()["phase"] != "rolled-back" {
		t.Fatalf("state = %v", e.snapshot())
	}
}

func TestActiveExecutionsAndTheOwnerStopRefuseTheUpgradeWithoutChanges(t *testing.T) {
	e := newEnv(t)
	old := e.startInstance(e.bundle("old", "good-old"))
	e.sql("insert into executions(phase) values ('RUNNING')")
	if code, out := e.upgrade(e.bundle("candidate", "good-candidate"), e.bundle("known", "good-known")); code != 3 || !strings.Contains(out, "1 execution(s) are active") {
		t.Fatalf("upgrade with an active execution = %d\n%s", code, out)
	}
	e.sql("update executions set phase = 'STOPPED'")
	if code, out := e.supervise("stop"); code != 0 {
		t.Fatalf("stop = %d\n%s", code, out)
	}
	if code, out := e.upgrade(e.bundle("candidate", "good-candidate"), e.bundle("known", "good-known")); code != 3 || !strings.Contains(out, "the Owner stopped supervision") {
		t.Fatalf("upgrade after the Owner stop = %d\n%s", code, out)
	}
	if e.holder() != old || e.sql("select count(*) from shutdowns") != "0" {
		t.Fatal("a refused upgrade touched the running instance")
	}
	if entries, _ := os.ReadDir(filepath.Join(e.state, "backups")); len(entries) != 0 {
		t.Fatalf("a refused upgrade made a backup: %v", entries)
	}
}

func TestAFailedRollbackStopsSafelyAndKeepsTheBackup(t *testing.T) {
	e := newEnv(t)
	e.startInstance(e.bundle("old", "good-old"))
	code, out := e.upgrade(e.bundle("candidate", "crash"), e.bundle("known", "crash"))
	if code != 1 || !strings.Contains(out, "rollback failed; no instance is running") {
		t.Fatalf("upgrade = %d\n%s", code, out)
	}
	s := e.snapshot()
	if s["phase"] != "safe-stopped" || e.holder() != 0 {
		t.Fatalf("state = %v, holder %d", s, e.holder())
	}
	if _, err := os.Stat(s["backup"]); err != nil {
		t.Fatalf("backup: %v", err)
	}
}

func TestAFailedBackupStartsTheKnownGoodBundleInsteadOfTheCandidate(t *testing.T) {
	e := newEnv(t)
	e.startInstance(e.bundle("old", "good-old"))
	backups := filepath.Join(e.state, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(backups, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(backups, 0o700) })
	code, out := e.upgrade(e.bundle("candidate", "good-candidate"), e.bundle("known", "good-known"))
	if code != 1 || !strings.Contains(out, "the database backup failed") {
		t.Fatalf("upgrade = %d\n%s", code, out)
	}
	if got := e.sql("select group_concat(mode) from launches"); got != "good-old,good-known" {
		t.Fatalf("launches = %q: the candidate must not start without a backup", got)
	}
	if s := e.snapshot(); s["phase"] != "rolled-back" || e.holder() == 0 {
		t.Fatalf("state = %v, holder %d", s, e.holder())
	}
}
