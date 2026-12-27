// Command contextbench records retrieval metrics for the pinned search
// baseline or, with -after, for Project Memory at the current commit.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"
)

const baselineCommit = "06e910ff7b9c79805f6acf9474a9376fd445cfda"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	after := flag.Bool("after", false, "measure Project Memory at the current commit")
	flag.Parse()
	if err := run(ctx, *after); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, after bool) (err error) {
	commit := baselineCommit
	if after {
		if commit, err = fixtureGit(ctx, ".", "", "rev-parse", "--verify", "HEAD"); err != nil {
			return err
		}
	}
	if err := verifyBaseline(ctx, ".", commit); err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "antra-contextbench-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	fixture, err := openFixture(ctx, root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fixture.db.Close()) }()

	answer := runQuery
	if after {
		answer = runMemoryQuery
	}
	result, err := measure(ctx, fixture, answer)
	if err != nil {
		return err
	}
	extra := afterReport{MeasuredCommit: commit}
	if after {
		if extra.Memory, err = measureMemory(ctx, &fixture); err != nil {
			return err
		}
	}
	if err := verifyBaseline(ctx, ".", commit); err != nil {
		return err
	}
	if !after {
		result.Commit = commit
	}
	result.GoVersion = runtime.Version()
	result.Platform = runtime.GOOS + "/" + runtime.GOARCH
	result.DocumentsSHA256 = fmt.Sprintf("%x", sha256.Sum256(documentData))
	result.QueriesSHA256 = fmt.Sprintf("%x", sha256.Sum256(queryData))
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if !after {
		return encoder.Encode(result)
	}
	extra.report = result
	return encoder.Encode(extra)
}

func verifyBaseline(ctx context.Context, dir, expected string) error {
	head, err := fixtureGit(ctx, dir, "", "rev-parse", "--verify", "HEAD")
	if err != nil {
		return fmt.Errorf("resolve baseline checkout HEAD: %w", err)
	}
	if head != expected {
		return fmt.Errorf("refusing to label results baseline at %s; need %s", head, expected)
	}
	change, err := fixtureGit(ctx, dir, "", "status", "--porcelain=v1", "--untracked-files=all", "--",
		":(top)app", ":(top,exclude)app/tests")
	if err != nil {
		return fmt.Errorf("check baseline application sources: %w", err)
	}
	if change != "" {
		return errors.New("refusing to label results baseline with application changes outside app/tests")
	}
	return nil
}
