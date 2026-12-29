package desktop

import (
	"context"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestConfirmIsYesOnlyForTheConfirmButton(t *testing.T) {
	var asked runtime.MessageDialogOptions
	answer := ""
	defer func(original func(context.Context, runtime.MessageDialogOptions) (string, error)) {
		messageDialog = original
	}(messageDialog)
	messageDialog = func(_ context.Context, options runtime.MessageDialogOptions) (string, error) {
		asked = options
		return answer, nil
	}
	session := &Session{}
	session.Set(context.Background())
	console := &HarnessConsole{session: session}

	for _, tc := range []struct {
		answer string
		want   bool
	}{{"Start", true}, {"Cancel", false}, {"", false}} {
		answer = tc.answer
		got, err := console.Confirm("Start execution of ANT-1?", "Start")
		if err != nil || got != tc.want {
			t.Fatalf("answer %q: got %v, %v; want %v", tc.answer, got, err, tc.want)
		}
	}
	if asked.Type != runtime.QuestionDialog || asked.CancelButton != "Cancel" || len(asked.Buttons) != 2 || asked.Buttons[0] != "Start" {
		t.Fatalf("dialog options = %+v", asked)
	}
}

func TestConfirmBeforeTheDesktopIsReadyIsAnError(t *testing.T) {
	console := &HarnessConsole{session: &Session{}}
	if ok, err := console.Confirm("Start?", "Start"); ok || err == nil {
		t.Fatalf("got %v, %v; want false and an error", ok, err)
	}
	if err := console.Notify("hello"); err == nil {
		t.Fatal("Notify before the desktop is ready should fail")
	}
}
