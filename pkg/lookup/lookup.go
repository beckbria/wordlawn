// Package lookup implements backend-sanitized RTF/plain-text definition rendering
// and strictly validated {entry} web lookup URL generation.
package lookup

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strings"
	"unicode"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/wld"
)

// WebProvider configures an external web dictionary search endpoint with an {entry} placeholder.
type WebProvider struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URLTemplate string `json:"urlTemplate"`
}

// DefaultWebProviders returns the built-in external puzzle and dictionary lookup providers.
func DefaultWebProviders() []WebProvider {
	return []WebProvider{
		{ID: "onelook", Name: "OneLook", URLTemplate: "https://www.onelook.com/?w={entry}"},
		{ID: "wiktionary", Name: "Wiktionary", URLTemplate: "https://en.wiktionary.org/wiki/{entry}"},
		{ID: "wikipedia", Name: "Wikipedia", URLTemplate: "https://en.wikipedia.org/wiki/Special:Search?search={entry}"},
		{ID: "merriam-webster", Name: "Merriam-Webster", URLTemplate: "https://www.merriam-webster.com/dictionary/{entry}"},
	}
}

// HasForbiddenURLChars reports whether s contains whitespace, control, quote, or bidi characters.
func HasForbiddenURLChars(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7F || unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
		switch r {
		case '"', '\'', '\\', '<', '>', '`', '|', ';', '$':
			return true
		}
		if (r >= 0x200B && r <= 0x200F) ||
			(r >= 0x2028 && r <= 0x202F) ||
			(r >= 0x2060 && r <= 0x206F) ||
			r == 0xFEFF ||
			(r >= 0xFFF0 && r <= 0xFFFF) {
			return true
		}
	}
	return false
}

// ValidateExternalURL verifies that rawURL is a clean http/https (or optional mailto) URL
// without userinfo, control/bidi characters, or shell/quote breakouts.
func ValidateExternalURL(rawURL string, allowMailto bool) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", fmt.Errorf("URL cannot be empty")
	}
	if HasForbiddenURLChars(trimmed) {
		return "", fmt.Errorf("URL contains forbidden whitespace, control, or quote characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("malformed URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https":
		if parsed.Host == "" {
			return "", fmt.Errorf("URL must include a host")
		}
		if parsed.User != nil {
			return "", fmt.Errorf("URL must not contain embedded credentials")
		}
	case "mailto":
		if !allowMailto {
			return "", fmt.Errorf("scheme %q is not permitted", parsed.Scheme)
		}
		if parsed.Opaque == "" && parsed.Path == "" {
			return "", fmt.Errorf("mailto URL must specify a recipient")
		}
	default:
		return "", fmt.Errorf("unsupported URL scheme %q (only http/https allowed)", parsed.Scheme)
	}
	return parsed.String(), nil
}

// ValidateURLTemplate ensures tpl is a valid http/https template whose {entry} placeholder
// never appears inside the scheme or authority/host component.
func ValidateURLTemplate(tpl string) error {
	trimmed := strings.TrimSpace(tpl)
	if trimmed == "" {
		return fmt.Errorf("URL template cannot be empty")
	}
	if HasForbiddenURLChars(trimmed) {
		return fmt.Errorf("URL template contains forbidden characters")
	}
	if !strings.Contains(trimmed, "{entry}") {
		return fmt.Errorf("URL template must include {entry} placeholder")
	}
	// Check that {entry} does not appear before the first '/' after "scheme://".
	schemeEnd := strings.Index(trimmed, "://")
	if schemeEnd <= 0 {
		return fmt.Errorf("URL template must begin with http:// or https://")
	}
	rest := trimmed[schemeEnd+3:]
	pathStart := strings.IndexAny(rest, "/?#")
	authority := rest
	if pathStart >= 0 {
		authority = rest[:pathStart]
	}
	if strings.Contains(authority, "{entry}") || strings.Contains(trimmed[:schemeEnd], "{entry}") {
		return fmt.Errorf("{entry} placeholder is not allowed inside URL scheme or host")
	}
	sample := BuildWebURL(trimmed, "sample")
	_, err := ValidateExternalURL(sample, false)
	return err
}

// BuildWebURL substitutes {entry} in tpl using context-appropriate URL escaping.
func BuildWebURL(tpl, word string) string {
	idx := strings.Index(tpl, "{entry}")
	if idx < 0 {
		return tpl
	}
	var encoded string
	if strings.Contains(tpl[:idx], "?") {
		encoded = url.QueryEscape(word)
	} else {
		encoded = url.PathEscape(word)
	}
	return strings.ReplaceAll(tpl, "{entry}", encoded)
}

// RenderDefinition converts a plain or RTF definition payload into backend-sanitized HTML
// (strictly allowlisting <b>, <i>, <u>, <br>) and clean plain text.
func RenderDefinition(text string, format wld.DefFormat) (safeHTML string, plainText string) {
	if format == wld.DefFormatRTF || strings.HasPrefix(strings.TrimSpace(text), `{\rtf`) {
		return rtfToSafeHTMLAndText(text)
	}
	plain := strings.TrimSpace(text)
	escaped := html.EscapeString(plain)
	escaped = strings.ReplaceAll(escaped, "\r\n", "\n")
	escaped = strings.ReplaceAll(escaped, "\n", "<br>")
	return escaped, plain
}

// rtfToSafeHTMLAndText strips RTF control headers and renders basic bold/italic/underline/newline
// formatting into strictly allowlisted HTML tags with all textual content escaped.
func rtfToSafeHTMLAndText(rtf string) (string, string) {
	type rtfState struct {
		bold, italic, under, skip bool
	}
	stack := []rtfState{{}}
	cur := rtfState{}

	var htmlOut strings.Builder
	var textOut strings.Builder
	openB, openI, openU := false, false, false

	syncTags := func(b, it, u bool) {
		if openU && !u {
			htmlOut.WriteString("</u>")
			openU = false
		}
		if openI && !it {
			htmlOut.WriteString("</i>")
			openI = false
		}
		if openB && !b {
			htmlOut.WriteString("</b>")
			openB = false
		}
		if !openB && b {
			htmlOut.WriteString("<b>")
			openB = true
		}
		if !openI && it {
			htmlOut.WriteString("<i>")
			openI = true
		}
		if !openU && u {
			htmlOut.WriteString("<u>")
			openU = true
		}
	}

	writeText := func(s string) {
		if cur.skip || s == "" {
			return
		}
		syncTags(cur.bold, cur.italic, cur.under)
		htmlOut.WriteString(html.EscapeString(s))
		textOut.WriteString(s)
	}

	n := len(rtf)
	for i := 0; i < n; {
		ch := rtf[i]
		switch ch {
		case '{':
			stack = append(stack, cur)
			i++
		case '}':
			if len(stack) > 1 {
				cur = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			i++
		case '\r', '\n':
			i++
		case '\\':
			i++
			if i >= n {
				break
			}
			c := rtf[i]
			switch c {
			case '\\', '{', '}':
				writeText(string(c))
				i++
			case '~':
				writeText(" ")
				i++
			case '-', '_':
				writeText("-")
				i++
			case '*':
				cur.skip = true
				i++
			case '\'':
				// Hex byte escape \'hh (CP1252)
				if i+2 < n {
					if v, ok := parseHexByte(rtf[i+1], rtf[i+2]); ok {
						writeText(alphabet.DecodeCP1252([]byte{v}))
					}
					i += 3
				} else {
					i++
				}
			default:
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
					start := i
					for i < n && ((rtf[i] >= 'a' && rtf[i] <= 'z') || (rtf[i] >= 'A' && rtf[i] <= 'Z')) {
						i++
					}
					word := rtf[start:i]
					hasParam := false
					param := 0
					neg := false
					if i < n && rtf[i] == '-' {
						neg = true
						i++
					}
					pStart := i
					for i < n && rtf[i] >= '0' && rtf[i] <= '9' {
						param = param*10 + int(rtf[i]-'0')
						i++
					}
					if i > pStart {
						hasParam = true
						if neg {
							param = -param
						}
					}
					if i < n && rtf[i] == ' ' {
						i++
					}
					switch word {
					case "fonttbl", "colortbl", "stylesheet", "info", "pict", "header", "footer":
						cur.skip = true
					case "b":
						cur.bold = !hasParam || param != 0
					case "i":
						cur.italic = !hasParam || param != 0
					case "ul":
						cur.under = !hasParam || param != 0
					case "ulnone":
						cur.under = false
					case "plain":
						cur.bold, cur.italic, cur.under = false, false, false
					case "par", "line":
						if !cur.skip {
							syncTags(false, false, false)
							htmlOut.WriteString("<br>")
							textOut.WriteByte('\n')
						}
					case "tab":
						writeText(" ")
					}
				} else {
					i++
				}
			}
		default:
			start := i
			for i < n && rtf[i] != '{' && rtf[i] != '}' && rtf[i] != '\\' && rtf[i] != '\r' && rtf[i] != '\n' {
				i++
			}
			writeText(rtf[start:i])
		}
	}
	syncTags(false, false, false)
	return strings.TrimSpace(htmlOut.String()), strings.TrimSpace(textOut.String())
}

func parseHexByte(hi, lo byte) (byte, bool) {
	hv, ok1 := hexNibble(hi)
	lv, ok2 := hexNibble(lo)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (hv << 4) | lv, true
}

func hexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

// DefinitionCard is one backend-sanitized definition returned to UI/CLI callers.
type DefinitionCard struct {
	DictName  string `json:"dictName"`
	Headword  string `json:"headword"`
	Qualifier string `json:"qualifier,omitempty"`
	HTML      string `json:"html"`
	PlainText string `json:"plainText"`
}

// WebLink pairs a provider descriptor with the constructed URL for the queried word.
type WebLink struct {
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName"`
	URL          string `json:"url"`
}

// Result holds all local definition cards and web fallback links for a word lookup.
type Result struct {
	Word        string           `json:"word"`
	Definitions []DefinitionCard `json:"definitions"`
	WebLinks    []WebLink        `json:"webLinks"`
}

// Options configures Lookup.
type Options struct {
	WebProviders []WebProvider
}

// Lookup retrieves local definitions across dicts for word and generates validated web lookup URLs.
func Lookup(ctx context.Context, word string, dicts []*wld.Dictionary, opts Options) (*Result, error) {
	trimmed := strings.TrimSpace(word)
	res := &Result{
		Word:        trimmed,
		Definitions: []DefinitionCard{},
		WebLinks:    []WebLink{},
	}
	if trimmed == "" {
		return res, nil
	}

	canon, _ := alphabet.FoldString(trimmed, nil)
	if len(canon) > 0 {
		for _, d := range dicts {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if d == nil || !d.HasDefinitions() {
				continue
			}
			start, end := d.LookupRange(canon)
			for id := start; id < end; id++ {
				recs, err := d.Definitions(id)
				if err != nil {
					continue
				}
				hw := d.DisplayString(id)
				for _, rec := range recs {
					safeHTML, plain := RenderDefinition(rec.Text, rec.Format)
					res.Definitions = append(res.Definitions, DefinitionCard{
						DictName:  d.Name(),
						Headword:  hw,
						Qualifier: rec.Qualifier,
						HTML:      safeHTML,
						PlainText: plain,
					})
				}
			}
		}
	}

	providers := opts.WebProviders
	if len(providers) == 0 {
		providers = DefaultWebProviders()
	}
	for _, p := range providers {
		if err := ValidateURLTemplate(p.URLTemplate); err != nil {
			continue
		}
		res.WebLinks = append(res.WebLinks, WebLink{
			ProviderID:   p.ID,
			ProviderName: p.Name,
			URL:          BuildWebURL(p.URLTemplate, trimmed),
		})
	}
	return res, nil
}
