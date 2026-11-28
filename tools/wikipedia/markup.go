package main

import (
	"html"
	"strings"
	"unicode"
)

// ParseRedirectTarget checks whether wikitext is a MediaWiki #REDIRECT page and,
// if so, returns the target article title (normalized, with fragment stripped).
func ParseRedirectTarget(wikitext string) (string, bool) {
	trimmed := strings.TrimSpace(wikitext)
	if len(trimmed) < 9 || !strings.EqualFold(trimmed[:9], "#redirect") {
		return "", false
	}
	rest := trimmed[9:]
	start := strings.Index(rest, "[[")
	if start < 0 {
		return "", true
	}
	rest = rest[start+2:]
	end := strings.Index(rest, "]]")
	if end < 0 {
		return "", true
	}
	target := rest[:end]
	if pipe := strings.IndexByte(target, '|'); pipe >= 0 {
		target = target[:pipe]
	}
	if hash := strings.IndexByte(target, '#'); hash >= 0 {
		target = target[:hash]
	}
	target = strings.TrimSpace(strings.ReplaceAll(target, "_", " "))
	if strings.ContainsRune(target, ':') {
		return "", true
	}
	return target, true
}

// StripTitleDisambiguator removes a trailing MediaWiki parenthetical disambiguator
// such as "Mercury (planet)" -> "Mercury", leaving titles without a trailing " (...)" intact.
func StripTitleDisambiguator(title string) string {
	t := strings.TrimSpace(title)
	if !strings.HasSuffix(t, ")") {
		return t
	}
	open := strings.LastIndex(t, " (")
	if open <= 0 {
		return t
	}
	return strings.TrimSpace(t[:open])
}

// StripWikitext converts MediaWiki article markup into clean plain text in linear time
// while invoking onLink for each internal article wikilink target (excluding File/Category/interwiki links).
func StripWikitext(src string, onLink func(target string)) string {
	var out strings.Builder
	out.Grow(len(src) / 2)

	n := len(src)
	i := 0
	for i < n {
		c := src[i]

		// Strip HTML comments <!-- ... -->
		if c == '<' && i+4 <= n && src[i:i+4] == "<!--" {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			out.WriteByte(' ')
			continue
		}

		// Strip <ref>...</ref>, <gallery>...</gallery>, <math>...</math>, <score>...</score>, <timeline>...</timeline>, <syntaxhighlight>...</syntaxhighlight>, and general HTML tags.
		if c == '<' {
			if next, ok := skipBlockTag(src, i); ok {
				i = next
				out.WriteByte(' ')
				continue
			}
			if closeIdx := strings.IndexByte(src[i+1:], '>'); closeIdx >= 0 && closeIdx < 256 {
				i += 1 + closeIdx + 1
				out.WriteByte(' ')
				continue
			}
		}

		// Strip nested templates {{ ... }} and tables {| ... |}
		if c == '{' && i+1 < n {
			if src[i+1] == '{' {
				i = skipBalanced(src, i, "{{", "}}")
				out.WriteByte(' ')
				continue
			}
			if src[i+1] == '|' {
				i = skipBalanced(src, i, "{|", "|}")
				out.WriteByte(' ')
				continue
			}
		}

		// Parse internal wikilinks [[Target|Display]]
		if c == '[' && i+1 < n && src[i+1] == '[' {
			end := findLinkEnd(src, i+2)
			if end >= 0 {
				inner := src[i+2 : end]
				i = end + 2
				// Skip namespaced/interwiki links like [[File:...]], [[Category:...]], [[fr:...]].
				if !isNamespacedLink(inner) {
					target, display := splitWikilink(inner)
					if target != "" && onLink != nil {
						onLink(target)
					}
					if display != "" {
						out.WriteString(display)
					}
				} else {
					out.WriteByte(' ')
				}
				continue
			}
		}

		// External links [https://... optional label]
		if c == '[' && hasURLPrefix(src[i+1:]) {
			if end := strings.IndexByte(src[i+1:], ']'); end >= 0 && end < 1024 {
				inner := src[i+1 : i+1+end]
				i += 1 + end + 1
				if sp := strings.IndexByte(inner, ' '); sp >= 0 {
					out.WriteString(strings.TrimSpace(inner[sp+1:]))
				} else {
					out.WriteByte(' ')
				}
				continue
			}
		}

		// Strip bold/italic apostrophe runs ('' / ''' / ''''') while preserving single apostrophes in contractions.
		if c == '\'' && i+1 < n && src[i+1] == '\'' {
			for i < n && src[i] == '\'' {
				i++
			}
			continue
		}

		// Strip section heading delimiters (== Heading ==) while preserving the heading text.
		if c == '=' && i+1 < n && src[i+1] == '=' {
			for i < n && src[i] == '=' {
				i++
			}
			out.WriteByte(' ')
			continue
		}

		out.WriteByte(c)
		i++
	}

	return html.UnescapeString(out.String())
}

func skipBlockTag(src string, start int) (int, bool) {
	// Match opening tag name after '<'.
	j := start + 1
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	nameStart := j
	for j < len(src) && ((src[j] >= 'a' && src[j] <= 'z') || (src[j] >= 'A' && src[j] <= 'Z')) {
		j++
	}
	if j == nameStart {
		return 0, false
	}
	tag := strings.ToLower(src[nameStart:j])
	switch tag {
	case "ref", "gallery", "math", "chem", "score", "timeline", "imagemap", "syntaxhighlight", "source", "style", "script":
	default:
		return 0, false
	}
	// Ensure tag name ends at whitespace, '>', or '/'.
	if j < len(src) && src[j] != ' ' && src[j] != '\t' && src[j] != '\n' && src[j] != '>' && src[j] != '/' {
		return 0, false
	}
	openEnd := strings.IndexByte(src[j:], '>')
	if openEnd < 0 {
		return len(src), true
	}
	openEnd += j
	if openEnd > start && src[openEnd-1] == '/' {
		return openEnd + 1, true
	}
	closeNeedle := "</" + tag
	rest := src[openEnd+1:]
	// Case-insensitive search for closing tag.
	idx := indexFold(rest, closeNeedle)
	if idx < 0 {
		return openEnd + 1, true
	}
	afterClose := openEnd + 1 + idx + len(closeNeedle)
	if gt := strings.IndexByte(src[afterClose:], '>'); gt >= 0 {
		return afterClose + gt + 1, true
	}
	return afterClose, true
}

func indexFold(haystack, lowerNeedle string) int {
	nl := len(lowerNeedle)
	if nl == 0 || nl > len(haystack) {
		return -1
	}
	first := lowerNeedle[0]
	for i := 0; i <= len(haystack)-nl; i++ {
		if haystack[i] != first {
			continue
		}
		match := true
		for k := 1; k < nl; k++ {
			b := haystack[i+k]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerNeedle[k] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func skipBalanced(src string, start int, openTok, closeTok string) int {
	depth := 1
	i := start + len(openTok)
	n := len(src)
	for i < n && depth > 0 {
		if i+2 <= n && src[i:i+2] == openTok {
			depth++
			i += 2
			continue
		}
		if i+2 <= n && src[i:i+2] == closeTok {
			depth--
			i += 2
			continue
		}
		i++
	}
	return i
}

func findLinkEnd(src string, start int) int {
	depth := 1
	i := start
	n := len(src)
	for i+1 < n {
		if src[i] == '[' && src[i+1] == '[' {
			depth++
			i += 2
			continue
		}
		if src[i] == ']' && src[i+1] == ']' {
			depth--
			if depth == 0 {
				return i
			}
			i += 2
			continue
		}
		if src[i] == '\n' {
			return -1
		}
		i++
	}
	return -1
}

func isNamespacedLink(inner string) bool {
	// Examine text before first '|' or '#'.
	head := inner
	if p := strings.IndexAny(head, "|#"); p >= 0 {
		head = head[:p]
	}
	colon := strings.IndexByte(head, ':')
	if colon < 0 {
		return false
	}
	ns := strings.ToLower(strings.TrimSpace(head[:colon]))
	if ns == "" {
		return true
	}
	// Known non-article MediaWiki namespaces and 2-3 letter interwiki language codes.
	switch ns {
	case "file", "image", "category", "wikipedia", "wp", "help", "portal", "template", "special", "talk", "user", "media", "module", "draft", "timedtext", "wikt", "wiktionary", "commons", "meta", "wikisource", "wikiquote", "wikibooks", "wikinews", "wikiversity", "wikivoyage", "species":
		return true
	}
	if len(ns) == 2 || len(ns) == 3 {
		allLowerAlpha := true
		for i := 0; i < len(ns); i++ {
			if ns[i] < 'a' || ns[i] > 'z' {
				allLowerAlpha = false
				break
			}
		}
		if allLowerAlpha {
			return true
		}
	}
	return false
}

func splitWikilink(inner string) (target, display string) {
	if pipe := strings.LastIndexByte(inner, '|'); pipe >= 0 {
		target = inner[:pipe]
		display = inner[pipe+1:]
	} else {
		target = inner
		display = inner
	}
	if hash := strings.IndexByte(target, '#'); hash >= 0 {
		target = target[:hash]
	}
	target = strings.TrimSpace(strings.ReplaceAll(target, "_", " "))
	display = strings.TrimSpace(display)
	if display == "" {
		display = target
	}
	return target, display
}

func hasURLPrefix(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ftp://")
}

// ExtractLeadSentence returns a concise cleaned first sentence from stripped article text (up to maxRunes).
func ExtractLeadSentence(plainText string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 240
	}
	lines := strings.Split(plainText, "\n")
	for _, rawLine := range lines {
		line := collapseSpaces(rawLine)
		if len(line) < 20 {
			continue
		}
		// Skip leftover template/list/table noise lines.
		first := line[0]
		if first == '*' || first == '#' || first == ':' || first == '|' || first == '!' || first == '{' || first == '}' {
			continue
		}
		// Find first sentence terminator followed by space or end.
		sent := line
		for i := 15; i < len(line); i++ {
			if (line[i] == '.' || line[i] == '!' || line[i] == '?') && (i+1 == len(line) || line[i+1] == ' ') {
				sent = line[:i+1]
				break
			}
		}
		runes := []rune(sent)
		if len(runes) > maxRunes {
			sent = strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
		}
		return sent
	}
	return ""
}

func collapseSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
		} else {
			b.WriteRune(r)
			inSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}
