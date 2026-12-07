package agent

import (
	"strings"
)

// shellReadPaths returns the files a shell command only reads and prints,
// when the command is exactly such a read: cat, head, tail, nl, bat, or sed in
// print-only mode (sed -n), on explicit paths. Anything with a pipe, redirect,
// substitution or command separator, or with a program that may do more than
// read, yields nothing, so a document is counted as read only on evidence.
func shellReadPaths(command string) []string {
	command = unwrapShell(strings.TrimSpace(command))
	if command == "" || strings.ContainsAny(command, ";|&><`\n") || strings.Contains(command, "$(") {
		return nil
	}
	words, ok := shellWords(command)
	if !ok || len(words) < 2 {
		return nil
	}
	program := words[0]
	if i := strings.LastIndex(program, "/"); i >= 0 {
		program = program[i+1:]
	}
	args := words[1:]
	switch program {
	case "cat", "nl", "bat":
		return operandFiles(args, nil)
	case "head", "tail":
		return operandFiles(args, map[string]bool{"-n": true, "-c": true})
	case "sed":
		quiet := false
		for _, a := range args {
			switch {
			case a == "-n" || a == "--quiet" || a == "--silent":
				quiet = true
			case strings.HasPrefix(a, "-") && strings.ContainsAny(a, "ie") && !strings.HasPrefix(a, "--"):
				return nil // in-place edit or script from an option
			}
		}
		if !quiet {
			return nil
		}
		files := operandFiles(args, nil)
		if len(files) < 2 {
			return nil // the first operand is the script
		}
		return files[1:]
	}
	return nil
}

// operandFiles returns the arguments that are not options. valued lists the
// options that take the next word as their value.
func operandFiles(args []string, valued map[string]bool) []string {
	var files []string
	skip := false
	for _, a := range args {
		switch {
		case skip:
			skip = false
		case valued[a]:
			skip = true
		case strings.HasPrefix(a, "-") && len(a) > 1:
		default:
			files = append(files, a)
		}
	}
	return files
}

// unwrapShell removes a login-shell wrapper such as /bin/zsh -lc 'script'.
func unwrapShell(command string) string {
	words := strings.SplitN(command, " ", 3)
	if len(words) < 3 {
		return command
	}
	shell := words[0]
	if i := strings.LastIndex(shell, "/"); i >= 0 {
		shell = shell[i+1:]
	}
	if (shell != "zsh" && shell != "bash" && shell != "sh") || (words[1] != "-lc" && words[1] != "-c") {
		return command
	}
	script := strings.TrimSpace(words[2])
	if n := len(script); n >= 2 && (script[0] == '\'' || script[0] == '"') && script[n-1] == script[0] {
		script = script[1 : n-1]
	}
	return script
}

// shellWords splits a command into words, honoring single and double quotes. An
// unterminated quote is not a command it can read.
func shellWords(command string) ([]string, bool) {
	var words []string
	var current strings.Builder
	var quote rune
	inWord := false
	for _, r := range command {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, true
}
