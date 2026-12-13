package workspace

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type Delivery string

const (
	DeliveryInPlace      Delivery = "IN_PLACE"
	DeliveryApplies      Delivery = "APPLIES"
	DeliveryConflicts    Delivery = "CONFLICTS"
	DeliveryLocalChanges Delivery = "LOCAL_CHANGES"
)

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
