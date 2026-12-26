// Command fakeantra stands in for the Antra executable in the supervisor
// tests. It behaves like the parts the supervisor observes: the runtime lock,
// the CLI socket published when ready, schema migrations and turns. Its
// behavior comes from the file "mode" beside the executable.
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	exe, _ := os.Executable()
	if filepath.Base(os.Args[0]) == "antra" && len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("antra fake (" + mode(exe) + ")")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--watch-native-processes" {
		return
	}
	dir := os.Getenv("AE_DATA_DIR")
	db := filepath.Join(dir, "collaboration.sqlite")
	switch mode(exe) {
	case "crash":
		time.Sleep(200 * time.Millisecond)
		os.Exit(1)
	case "migrate-crash":
		sqlite(db, "insert into schema_migrations(version) select max(version)+1 from schema_migrations;")
		os.Exit(1)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "runtime.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		os.Exit(2)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		os.Exit(3) // another instance holds the data directory
	}
	socket := filepath.Join(dir, "antra-cli.sock")
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		os.Exit(4)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	sqlite(db, "insert into launches(mode) values('"+mode(exe)+"');")
	if mode(exe) == "busy" {
		go func() {
			time.Sleep(time.Second)
			sqlite(db, "insert into execution_turns default values;")
		}()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	<-stop
	sqlite(db, "insert into shutdowns(mode) values('"+mode(exe)+"');")
	_ = listener.Close()
	_ = os.Remove(socket)
}

func mode(exe string) string {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "mode"))
	if err != nil {
		return "good"
	}
	return strings.TrimSpace(string(data))
}

func sqlite(db, statement string) {
	_ = exec.Command("sqlite3", db, statement).Run()
}
