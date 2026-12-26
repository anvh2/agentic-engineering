package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/service/project/inspect"
)

// readCheckout reads the checkout of the agent's working directory, dir, and
// maps what cannot be read to the CLI's errors. It is read on the client side,
// where the agent works.
func readCheckout(ctx context.Context, dir string) (inspect.Checkout, error) {
	here, err := inspect.ReadCheckout(ctx, dir)
	if errors.Is(err, inspect.ErrNotCheckout) {
		return inspect.Checkout{}, failure(CodeUsage, "the working directory is not in a git checkout: "+dir)
	}
	if errors.Is(err, inspect.ErrNoCommit) {
		return inspect.Checkout{}, failure(CodeUsage, "the checkout has no commit at HEAD yet; commit before recording evidence")
	}
	if err != nil {
		return inspect.Checkout{}, failure(CodeInternal, "read the checkout status: "+err.Error())
	}
	return here, nil
}

// repositoryOf returns the name of the repository, among the project's, that
// the checkout belongs to. Paths are compared after symbolic links resolve.
func repositoryOf(root string, repositories []RepositoryView) (string, *Error) {
	want := realPath(root)
	for _, repository := range repositories {
		if realPath(repository.LocalPath) == want {
			return repository.Name, nil
		}
	}
	names := make([]string, len(repositories))
	for i, repository := range repositories {
		names[i] = repository.Name
	}
	return "", failure(CodeInvalid, fmt.Sprintf("the checkout of %s is not a repository of the project (%s); run the command in one of them or pass --repository", root, strings.Join(names, ", ")))
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Clean(path)
}
