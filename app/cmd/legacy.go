package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// collaborationDatabase is the store's file name in the data directory.
const collaborationDatabase = "collaboration.sqlite"

// showNotice shows the Owner a message they have to acknowledge.
func showNotice(ctx context.Context, message string) error {
	_, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type: wailsruntime.InfoDialog, Title: "Antra", Message: message, Buttons: []string{"OK"}, DefaultButton: "OK",
	})
	return err
}

// tellSetAside tells the Owner, once, about each earlier database that could
// not be upgraded and was set aside when the store opened.
func (a *application) tellSetAside(ctx context.Context) {
	if a.notify == nil {
		return
	}
	found, err := sqlite.SetAsideDatabases(filepath.Join(a.cfg.DataDir, collaborationDatabase))
	if err != nil {
		a.log.Error(err, "list databases set aside")
		return
	}
	for _, aside := range found {
		if aside.Notified {
			continue
		}
		if err := a.notify(ctx, setAsideMessage(aside)); err != nil {
			a.log.Error(err, "tell the Owner about a database set aside", "file", aside.File)
			return
		}
		if err := sqlite.MarkNotified(aside); err != nil {
			a.log.Error(err, "record that the Owner was told", "file", aside.File)
		}
	}
}

func setAsideMessage(aside sqlite.SetAside) string {
	when := aside.SetAsideAt
	if at, err := time.Parse(time.RFC3339Nano, when); err == nil {
		when = at.Local().Format("2 Jan 2006 15:04")
	}
	return fmt.Sprintf("Antra could not upgrade its database from an earlier version (schema %d), so it started with a new one on %s. Projects, issues and history from before are not shown.\n\nNothing was deleted: the earlier database is kept unchanged at\n%s",
		aside.FromVersion, when, aside.File)
}

// setAsideChecks lists the databases set aside in the environment health.
func (a *application) setAsideChecks() []doctorapi.Check {
	found, err := sqlite.SetAsideDatabases(filepath.Join(a.cfg.DataDir, collaborationDatabase))
	if err != nil {
		return []doctorapi.Check{{Name: "Earlier database", State: "NOT_VERIFIED", Detail: "Could not read the set-aside reports: " + err.Error()}}
	}
	checks := make([]doctorapi.Check, 0, len(found))
	for _, aside := range found {
		checks = append(checks, doctorapi.Check{
			Name:   "Earlier database",
			State:  "SET_ASIDE",
			Detail: fmt.Sprintf("Schema %d could not be upgraded and was set aside unchanged at %s", aside.FromVersion, aside.File),
			Action: "Keep the file to recover old data by hand, or delete it when it is no longer needed",
		})
	}
	return checks
}
