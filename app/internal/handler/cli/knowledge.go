package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

// envKnowledge names the directory Antra wrote an agent's knowledge to. The
// knowledge commands read it directly and need no running application.
const envKnowledge = "ANTRA_KNOWLEDGE_DIR"

// maxKnowledgeBytes bounds one file the knowledge commands read.
const maxKnowledgeBytes = 4 << 20

const knowledgeUsage = `Usage:
  antra knowledge <command> [arguments] [flags]

Commands:
  list                List the engineering knowledge documents for your role
  show <id>...        Print documents by id
  show --required     Print every document required before engineering work

Documents marked required apply before engineering work (design, code,
review or tests). Draft documents are provisional guidance, not approval.
`

type knowledgeDocument struct {
	knowledgeapi.IndexedDocument
	Body string `json:"body"`
}

func runKnowledge(args []string, env IO) int {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(env.Stdout, knowledgeUsage)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	command := args[0]
	fs := flag.NewFlagSet("antra knowledge "+command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOut := fs.Bool("json", false, "print the result, or the error, as JSON on stdout")
	required := fs.Bool("required", false, "print every required document")
	report := func(e *Error) int {
		if *jsonOut {
			writeResult(env.Stdout, errorEnvelope{Error: e})
		} else {
			fmt.Fprintf(env.Stderr, "antra: %s\n", e.Message)
		}
		return ExitCode(e.Code)
	}
	ids, err := parse(fs, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(env.Stdout, knowledgeUsage)
		return ExitOK
	}
	if err != nil {
		return report(failure(CodeUsage, err.Error()))
	}
	if command != "list" && command != "show" {
		fmt.Fprintf(env.Stderr, "antra: unknown knowledge command %q\n\n%s", command, knowledgeUsage)
		return ExitUsage
	}
	if command == "list" && (len(ids) > 0 || *required) || command == "show" && (len(ids) == 0) == !*required {
		return report(failure(CodeUsage, "usage: antra knowledge list | antra knowledge show <id>... | antra knowledge show --required"))
	}
	dir := strings.TrimSpace(env.Getenv(envKnowledge))
	if dir == "" || !filepath.IsAbs(dir) {
		return report(failure(CodeNotReady, "no engineering knowledge is available to this session"))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return report(failure(CodeNotReady, "the engineering knowledge directory is unavailable"))
	}
	defer root.Close()
	index, problem := readKnowledgeIndex(root)
	if problem != nil {
		return report(problem)
	}
	if command == "list" {
		if *jsonOut {
			writeResult(env.Stdout, index)
			return ExitOK
		}
		printKnowledgeIndex(env.Stdout, index)
		return ExitOK
	}
	var chosen []knowledgeapi.IndexedDocument
	if *required {
		for _, document := range index.Documents {
			if document.Required {
				chosen = append(chosen, document)
			}
		}
	} else {
		byID := make(map[string]knowledgeapi.IndexedDocument, len(index.Documents))
		for _, document := range index.Documents {
			byID[document.ID] = document
		}
		for _, id := range ids {
			document, ok := byID[id]
			if !ok {
				return report(failure(CodeNotFound, fmt.Sprintf("no knowledge document %q for this role; run antra knowledge list", id)))
			}
			chosen = append(chosen, document)
		}
	}
	documents := make([]knowledgeDocument, 0, len(chosen))
	for _, document := range chosen {
		raw, err := readLimited(root, document.Path)
		if err != nil {
			return report(failure(CodeNotFound, fmt.Sprintf("knowledge document %q could not be read", document.ID)))
		}
		documents = append(documents, knowledgeDocument{IndexedDocument: document, Body: withoutFrontMatter(raw)})
	}
	noteKnowledgeReads(root, documents)
	if *jsonOut {
		writeResult(env.Stdout, documents)
		return ExitOK
	}
	for _, document := range documents {
		fmt.Fprintf(env.Stdout, "--- %s (%s, %s) ---\n%s\n", document.Title, document.ID, document.Status, strings.TrimSpace(document.Body))
	}
	return ExitOK
}

// noteKnowledgeReads records which documents were read, so the session's trace
// can show reads that happened. It is best effort: a read is never refused
// because the note could not be written.
func noteKnowledgeReads(root *os.Root, documents []knowledgeDocument) {
	file, err := root.OpenFile(knowledgeapi.ReadsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	for _, document := range documents {
		if _, err := fmt.Fprintln(file, document.ID); err != nil {
			return
		}
	}
}

func readKnowledgeIndex(root *os.Root) (knowledgeapi.KnowledgeIndex, *Error) {
	var index knowledgeapi.KnowledgeIndex
	raw, err := readLimited(root, knowledgeapi.IndexFile)
	if err != nil {
		return index, failure(CodeNotReady, "the engineering knowledge index is unavailable")
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return index, failure(CodeInternal, "the engineering knowledge index is not valid")
	}
	return index, nil
}

func readLimited(root *os.Root, name string) ([]byte, error) {
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxKnowledgeBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxKnowledgeBytes {
		return nil, errors.New("knowledge file is too large")
	}
	return raw, nil
}

func printKnowledgeIndex(w io.Writer, index knowledgeapi.KnowledgeIndex) {
	revision := index.Revision
	if len(revision) > 12 {
		revision = revision[:12]
	}
	fmt.Fprintf(w, "Knowledge for role %s: %s %s (%s, revision %s)\n", index.Role, index.Pack, index.Version, index.Status, revision)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tREQUIRED\tSTATUS\tTITLE\tDESCRIPTION")
	for _, document := range index.Documents {
		need := ""
		if document.Required {
			need = "required"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", document.ID, need, document.Status, document.Title, document.Description)
	}
	_ = tw.Flush()
	fmt.Fprintln(w, "Read with: antra knowledge show <id>")
}

// withoutFrontMatter drops a leading YAML front matter block; the index
// already carries its fields.
func withoutFrontMatter(raw []byte) string {
	text := string(raw)
	if !strings.HasPrefix(text, "---\n") {
		return text
	}
	end := strings.Index(text[4:], "\n---\n")
	if end == -1 {
		return text
	}
	return text[4+end+5:]
}
