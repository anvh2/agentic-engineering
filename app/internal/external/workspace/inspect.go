package workspace

import (
	"context"
	"errors"
	"os/exec"
)

func InspectGit(ctx context.Context, dir string, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("missing inspection operation")
	}
	switch args[0] {
	case "status", "rev-parse", "grep", "ls-files":
	default:
		return "", errors.New("unsupported inspection operation")
	}
	env := map[string]string{
		"GIT_CONFIG_GLOBAL":   "/dev/null",
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_NO_LAZY_FETCH":   "1",
	}
	out := &cappedBuffer{limit: 512 << 10}
	command := append([]string{"--no-optional-locks", "-C", dir}, args...)
	err := runTo(ctx, env, out, command...)
	if out.overflow {
		return "", ErrPatchTooLarge
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 && args[0] == "grep" && out.buf.Len() == 0 {
		return "", nil
	}
	return out.String(), err
}
