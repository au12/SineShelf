// Package names decides which file names a machine made up, and makes names every computer accepts.
package names

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var machine = regexp.MustCompile(`(?i)^(?:` + strings.Join([]string{
	`(?:dr|ste|rec|zoom|voice|audio|track|tape|wav|aud|msg|vn|ds|dm|dw|recording|new[ _-]recording|untitled|unnamed|test|memo|sound|clip|file|take|ptt|r|t|m|call|copy of)[ _-]*(?:\d[\d _.()-]*)?(?:[ _-]*(?:s\d\d|d\d\d|\(\d+\)|ms|xy|tr\d+|wa\d+))*`,
	`dr\d{4}_\d{4}.*`,
	`[\d _.()-]+(?:am|pm)?`,
	`(?:rec|audio|voice|recording|aud|ptt|vn)?[ _-]*(?:19|20)\d\d[-_. ]?\d\d[-_. ]?\d\d[\dT _.:-]*(?:wa\d+)?`,
	`[0-9a-f]{8}-?[0-9a-f-]{20,}`,
}, "|") + `)$`)

// Machine reports whether a recorder or phone made this name up, so it says nothing about the sound.
func Machine(file string) bool {
	return machine.MatchString(strings.TrimSpace(Stem(file)))
}

func Stem(file string) string { return strings.TrimSuffix(file, filepath.Ext(file)) }

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)$`)

// Clean makes a name that Windows, a Mac and Linux all accept. It returns "" when nothing is left.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == ':' || r == '/' || r == '\\' || r == '|' || r == 0xF022:
			return '-'
		case r == '"':
			return '\''
		case r == utf8.RuneError || unicode.IsControl(r) && r != ' ', strings.ContainsRune(`<>?*`, r), r >= 0xE000 && r <= 0xF8FF:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if n := []rune(s); len(n) > 120 {
		s = string(n[:120])
	}
	for len(s) > 230 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	s = strings.TrimLeft(strings.TrimRight(s, " ."), " .")
	if reserved.MatchString(s) {
		s += "_"
	}
	return s
}
