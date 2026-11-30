package slack

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "`", "'", "://", ":/\u200b/")

// clean drops control characters and escapes mentions and links in host-supplied text.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return escaper.Replace(s)
}

var literalEscaper = strings.NewReplacer("<", "<\u200b", "`", "'", "://", ":/\u200b/")

// literal drops control characters and breaks mentions, links and code spans in unformatted host text.
func literal(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return literalEscaper.Replace(s)
}

var formatting = regexp.MustCompile(`(^|\s)[*_~]|[*_~](\s|$)`)

// plain is host-supplied text in a mrkdwn line, set as code only when it would otherwise turn bold, italic or struck.
func plain(s string) string {
	if c := clean(s); !formatting.MatchString(c) {
		return c
	}
	return code(s)
}

// code renders host-supplied text as an inline code span that cannot be broken out of.
func code(s string) string {
	s = clean(s)
	if s == "" {
		return ""
	}
	return "`" + s + "`"
}

func truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	cut := string(r[:limit-1])
	// Never leave a half escape entity at the cut.
	if i := strings.LastIndexByte(cut, '&'); i >= 0 && !strings.Contains(cut[i:], ";") {
		cut = cut[:i]
	}
	return cut + "…"
}
