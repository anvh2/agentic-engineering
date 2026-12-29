package markdown

import (
	"slices"
	"strings"
	"testing"
)

func TestSectionsSplitAtHeadingsAndKeepEveryByte(t *testing.T) {
	text := "Intro line\n\n# Design #\nWhy.\n## Limits\n```sh\n# not a heading\n```\nEight.\n   ### Search\nTen.\n## \nNo title.\n#hashtag\n    # indented code\n# Risks\r\nNone."
	want := []struct {
		level int
		path  string
	}{{0, ""}, {1, "Design"}, {2, "Design > Limits"}, {3, "Design > Limits > Search"}, {2, "Design"}, {1, "Risks"}}
	sections := Sections(text)
	if len(sections) != len(want) {
		t.Fatalf("sections = %+v, want %d", sections, len(want))
	}
	var joined strings.Builder
	for i, section := range sections {
		if section.Number != i+1 || section.Level != want[i].level || section.Path != want[i].path {
			t.Fatalf("section %d = %+v, want %+v", i, section, want[i])
		}
		joined.WriteString(text[section.Start:section.End])
	}
	if joined.String() != text {
		t.Fatalf("the sections hold %q, want the whole text", joined.String())
	}
}

func TestSectionsOfEdgeCases(t *testing.T) {
	for name, test := range map[string]struct {
		text  string
		paths []string
	}{
		"empty":             {"", []string{""}},
		"blank":             {"\n \n", []string{""}},
		"no heading":        {"Only text.", []string{""}},
		"fence never ends":  {"# A\n~~~\n# B\n```\n# C", []string{"A"}},
		"longer fence":      {"# A\n````\n```\n# B\n````\n# C", []string{"A", "C"}},
		"inline code":       {"```x``` text\n# A", []string{"", "A"}},
		"seven marks":       {"####### A", []string{""}},
		"skipped level":     {"# A\n### B\n## C", []string{"A", "A > B", "A > C"}},
		"leading blank":     {"\n\n# A", []string{"A"}},
		"hash inside title": {"# Use C# here\n# C#", []string{"Use C# here", "C#"}},
	} {
		t.Run(name, func(t *testing.T) {
			var paths []string
			for _, section := range Sections(test.text) {
				paths = append(paths, section.Path)
			}
			if !slices.Equal(paths, test.paths) {
				t.Fatalf("paths = %q, want %q", paths, test.paths)
			}
		})
	}
}

func TestSectionsAreBounded(t *testing.T) {
	text := strings.Repeat("# A\n", maxSections+5)
	sections := Sections(text)
	if len(sections) != maxSections || sections[maxSections-1].End != len(text) {
		t.Fatalf("%d sections, the last ends at %d of %d", len(sections), sections[len(sections)-1].End, len(text))
	}
}
