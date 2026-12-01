package workspace

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Delivery describes how a captured change relates to the repository checkout
// the Director selected.
type Delivery string

const (
	// DeliveryInPlace means the change was made in the selected checkout.
	DeliveryInPlace Delivery = "IN_PLACE"
	// DeliveryApplies means the change merges into the checkout without conflict.
	DeliveryApplies Delivery = "APPLIES"
	// DeliveryConflicts means the checkout's commits conflict with the change.
	DeliveryConflicts Delivery = "CONFLICTS"
	// DeliveryLocalChanges means uncommitted work in the checkout touches the
	// same files, so applying the change would be refused.
	DeliveryLocalChanges Delivery = "LOCAL_CHANGES"
)

// CheckDelivery tells whether snapshot can be applied to repositoryDir. It only
// reads the checkout: no ref, index or file in the working tree changes.
func CheckDelivery(ctx context.Context, repositoryDir, snapshot string, files []File) (Delivery, error) {
	status, err := run(ctx, nil, "-C", repositoryDir, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
	if err != nil {
		return "", fmt.Errorf("inspect delivery checkout: %w", err)
	}
	changed := make(map[string]bool, len(files))
	for _, file := range files {
		changed[file.Path] = true
	}
	for _, record := range strings.Split(status, "\x00") {
		// Each record is two status letters, a space and the path.
		if len(record) > 3 && changed[record[3:]] {
			return DeliveryLocalChanges, nil
		}
	}
	_, err = run(ctx, nil, "-C", repositoryDir, "merge-tree", "--write-tree", "--no-messages", "HEAD", snapshot)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return DeliveryConflicts, nil
	}
	if err != nil {
		return "", fmt.Errorf("check delivery merge: %w", err)
	}
	return DeliveryApplies, nil
}
