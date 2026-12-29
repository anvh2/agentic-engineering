package desktop

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// The macOS WebView in Wails v2 has no alert or confirm panel: window.confirm
// returns false and window.alert shows nothing. Confirm and Notify use the
// native message dialog instead.
var messageDialog = runtime.MessageDialog

const cancelLabel = "Cancel"

// Confirm asks the Owner a yes/no question and reports whether they chose the
// confirm button. Closing the dialog or choosing Cancel is a no.
func (h *HarnessConsole) Confirm(message, confirm string) (bool, error) {
	ctx, err := h.session.get()
	if err != nil {
		return false, err
	}
	return confirmWith(ctx, message, confirm)
}

// Notify shows a message the Owner has to acknowledge.
func (h *HarnessConsole) Notify(message string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	_, err = messageDialog(ctx, runtime.MessageDialogOptions{Type: runtime.InfoDialog, Title: "Antra", Message: message, Buttons: []string{"OK"}, DefaultButton: "OK"})
	return err
}

func confirmWith(ctx context.Context, message, confirm string) (bool, error) {
	if confirm == "" || confirm == cancelLabel {
		confirm = "OK"
	}
	selected, err := messageDialog(ctx, runtime.MessageDialogOptions{
		Type:          runtime.QuestionDialog,
		Title:         "Antra",
		Message:       message,
		Buttons:       []string{confirm, cancelLabel},
		DefaultButton: confirm,
		CancelButton:  cancelLabel,
	})
	if err != nil {
		return false, err
	}
	return selected == confirm, nil
}
