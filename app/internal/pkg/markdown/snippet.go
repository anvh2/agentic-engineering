package markdown

import (
	"strings"
	"unicode"
)

const snippetRunes = 160

// Snippet returns the text around the first match of any of the words, case
// ignored, on one line; the start of the text when none matches.
func Snippet(text string, words ...string) string {
	runes := []rune(text)
	// Lower rune by rune, so a position in one is a position in the other.
	lower := make([]rune, len(runes))
	for i, r := range runes {
		lower[i] = unicode.ToLower(r)
	}
	folded, at := string(lower), 0
	for _, word := range words {
		found := strings.Index(folded, strings.ToLower(word))
		if word != "" && found >= 0 {
			at = len([]rune(folded[:found]))
			break
		}
	}
	start := max(0, at-snippetRunes/3)
	end := min(len(runes), start+snippetRunes)
	snippet := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}
