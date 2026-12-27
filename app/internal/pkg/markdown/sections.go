// Package markdown splits Markdown into the sections that Project Memory
// indexes, lists and reads.
package markdown

import (
	"strings"
)

// maxSections bounds the sections of one text. The last one keeps the rest.
const maxSections = 2000

const maxHeadingLevel = 6

// Section is the text under one heading, up to the next heading of any level.
// The text before the first heading is a section without a heading.
type Section struct {
	// Number is the position in the text, from 1.
	Number int
	// Level is 1 to 6; 0 for the text before the first heading.
	Level int
	// Path is the heading after those it is under, as in "Design > Limits".
	Path string
	// Start and End are byte offsets of the section, its heading included.
	Start, End int
}

// Sections splits text at its ATX headings ("## Limits"). Headings inside
// fenced code are text. A text without a heading is one section.
func Sections(text string) []Section {
	var sections []Section
	var headings [maxHeadingLevel]string
	fence := ""
	for start := 0; start < len(text); {
		end := len(text)
		if at := strings.IndexByte(text[start:], '\n'); at >= 0 {
			end = start + at + 1
		}
		line := text[start:end]
		if fence != "" {
			if closes(line, fence) {
				fence = ""
			}
			start = end
			continue
		}
		fence = opens(line)
		level, title := heading(line)
		if level > 0 && len(sections) < maxSections {
			headings[level-1] = title
			clear(headings[level:])
			sections = append(sections, Section{Number: len(sections) + 1, Level: level, Path: path(headings[:level]), Start: start})
		}
		if len(sections) == 0 && strings.TrimSpace(line) != "" {
			sections = append(sections, Section{Number: 1, Start: start})
		}
		start = end
	}
	if len(sections) == 0 {
		return []Section{{Number: 1, End: len(text)}}
	}
	for i := range sections[1:] {
		sections[i].End = sections[i+1].Start
	}
	sections[len(sections)-1].End = len(text)
	return sections
}

func path(headings []string) string {
	named := make([]string, 0, len(headings))
	for _, title := range headings {
		if title != "" {
			named = append(named, title)
		}
	}
	return strings.Join(named, " > ")
}

// unindent removes the up to three spaces Markdown allows before a heading or
// a fence; a line indented further is neither.
func unindent(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " ")
	return strings.TrimRight(trimmed, " \t\r\n"), len(line)-len(trimmed) <= 3
}

func heading(line string) (int, string) {
	line, ok := unindent(line)
	level := len(line) - len(strings.TrimLeft(line, "#"))
	if !ok || level < 1 || level > maxHeadingLevel {
		return 0, ""
	}
	title := line[level:]
	if title != "" && title[0] != ' ' && title[0] != '\t' {
		return 0, ""
	}
	title = strings.TrimSpace(title)
	if closed := strings.TrimRight(title, "#"); closed == "" || strings.HasSuffix(closed, " ") {
		title = strings.TrimSpace(closed)
	}
	return level, title
}

// opens returns the fence a line starts, such as "```", or nothing.
func opens(line string) string {
	line, ok := unindent(line)
	if !ok {
		return ""
	}
	for _, mark := range []string{"`", "~"} {
		size := len(line) - len(strings.TrimLeft(line, mark))
		if size >= 3 && (mark == "~" || !strings.Contains(line[size:], "`")) {
			return line[:size]
		}
	}
	return ""
}

func closes(line, fence string) bool {
	line, ok := unindent(line)
	return ok && len(line) >= len(fence) && strings.Trim(line, fence[:1]) == ""
}
