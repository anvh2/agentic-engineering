// Command measure builds context without inference or application database access.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

func run() error {
	root := flag.String("root", "", "verified knowledge checkout")
	role := flag.String("role", "developer", "configured role")
	task := flag.String("task", "GET health backend frontend", "issue requirements")
	phase := flag.String("phase", "implement", "execution phase")
	flag.Parse()
	request := knowledgeapi.KnowledgeContextRequest{
		Root:           *root,
		Role:           *role,
		Task:           *task,
		Phase:          *phase,
		Languages:      []string{"go", "typescript"},
		AssignedGroups: []string{"quality", "architecture"},
	}
	result, err := knowledge.BuildKnowledgeContext(context.Background(), request)
	if err != nil {
		return err
	}
	if result.Directory != "" {
		defer func() {
			if err := os.RemoveAll(result.Directory); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}()
	}
	output := struct {
		BootstrapBytes      int
		IndexBytes          int
		EstimatedTokens     int64
		Selected, Available []string
		IndexLines          int
	}{len(result.Bootstrap), len(result.Index), result.EstimatedTokens, result.Loaded, result.Available, len(strings.Split(strings.TrimSpace(result.Index), "\n"))}
	return json.NewEncoder(os.Stdout).Encode(output)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
