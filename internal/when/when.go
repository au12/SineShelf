// Package when understands dates the way people say them: "summer 1994", "about 1987", "the 80s".
// Meaning is kept as EDTF (loc.gov/standards/datetime). The plain date holds only what is truly known.
package when

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Date struct {
	EDTF  string `json:"edtf"`
	Plain string `json:"plain"` // 2001, 2001-07 or 2001-07-14; may be empty
	Text  string `json:"text"`  // how it is shown
}

var months = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
var seasons = map[string]string{"spring": "21", "summer": "22", "fall": "23", "autumn": "23", "winter": "24"}
var seasonName = map[string]string{"21": "Spring", "22": "Summer", "23": "Fall", "24": "Winter"}

const (
	mon = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?`
	yr  = `((?:18|19|20)\d\d|'\d\d)`
)

type rule struct {
	re *regexp.Regexp
	fn func(m []string) string
}

var rules []rule
var bare int // the rule for a year with nothing around it

func init() {
	add := func(p string, fn func(m []string) string) {
		rules = append(rules, rule{regexp.MustCompile(`(?i)\b(?:` + p + `)\b`), fn})
	}
	add(`between\s+`+yr+`\s+(?:and|to)\s+`+yr, func(m []string) string { return "[" + year(m[1]) + ".." + year(m[2]) + "]" })
	add(yr+`\s+or\s+((?:18|19|20)?\d\d)`, func(m []string) string {
		y := year(m[1])
		if len(m[2]) == 2 {
			m[2] = y[:2] + m[2]
		}
		return "[" + y + "," + m[2] + "]"
	})
	add(`((?:18|19|20)\d\d)-(\d\d)-(\d\d)`, func(m []string) string { return day(m[1], m[2], m[3]) })
	add(`(\d{1,2})[/.](\d{1,2})[/.]((?:18|19|20)\d\d)`, func(m []string) string {
		if n, _ := strconv.Atoi(m[1]); n > 12 {
			m[1], m[2] = m[2], m[1]
		}
		return day(m[3], m[1], m[2])
	})
	add(`(\d{1,2})(?:st|nd|rd|th)?\s+(?:of\s+)?`+mon+`,?\s+`+yr, func(m []string) string { return day(year(m[3]), month(m[2]), m[1]) })
	add(mon+`\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+`+yr, func(m []string) string { return day(year(m[3]), month(m[1]), m[2]) })
	add(`christmas(?:\s+(?:day|morning))?,?\s+`+yr, func(m []string) string { return year(m[1]) + "-12-25" })
	add(`(spring|summer|fall|autumn|winter)(?:\s+of)?,?\s+`+yr, func(m []string) string { return year(m[2]) + "-" + seasons[strings.ToLower(m[1])] })
	add(mon+`,?\s+(?:of\s+)?`+yr, func(m []string) string { return year(m[2]) + "-" + month(m[1]) })
	add(`((?:18|19|20)\d\d)-(\d\d)`, func(m []string) string {
		if n, _ := strconv.Atoi(m[2]); n < 1 || n > 12 {
			return ""
		}
		return m[1] + "-" + m[2]
	})
	add(`(?:in\s+)?(?:the\s+)?(?:(early|mid|late)[\s-]+)?(?:the\s+)?((?:18|19|20)\d|['’]?[2-9])0'?s`, func(m []string) string {
		if len(m[2]) == 1 && m[1] == "" && !strings.Contains(strings.ToLower(m[0]), "the ") {
			return "" // a 30s spot is half a minute long
		}
		d := strings.Trim(m[2], "'’")
		if len(d) == 1 {
			d = "19" + d
		}
		switch strings.ToLower(m[1]) {
		case "early":
			return "[" + d + "0.." + d + "3]"
		case "mid":
			return "[" + d + "4.." + d + "6]"
		case "late":
			return "[" + d + "7.." + d + "9]"
		}
		return d + "X"
	})
	add(`(?:about|around|circa|ca?\.?|approximately|roughly|maybe|probably)\s*`+yr, func(m []string) string { return year(m[1]) + "~" })
	add(yr+`\s*(?:ish|or so)`, func(m []string) string { return year(m[1]) + "~" })
	bare = len(rules)
	add(yr, func(m []string) string { return year(m[1]) })
}

func year(s string) string {
	if s[0] == '\'' {
		if s[1:] <= time.Now().Format("06") {
			return "20" + s[1:]
		}
		return "19" + s[1:]
	}
	return s
}
func month(s string) string {
	for i, m := range months {
		if strings.HasPrefix(m, strings.ToLower(s[:3])) {
			return fmt.Sprintf("%02d", i+1)
		}
	}
	return ""
}
func day(y, m, d string) string {
	t, err := time.Parse("2006-1-2", y+"-"+strings.TrimLeft(m, "0")+"-"+strings.TrimLeft(d, "0"))
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// Find looks for a date anywhere in a line, and returns the line without it.
func Find(line string) (Date, string) {
	for i, r := range rules {
		m := r.re.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		// A year on its own is only a date at the end, or between commas. "Space 1999 theme" and "Room 2010, piano" aren't dated.
		if before := strings.TrimSpace(line[:m[0]]); i == bare && before != "" && strings.TrimSpace(line[m[1]:]) != "" && !strings.HasSuffix(before, ",") || i == bare && before == "" && strings.TrimSpace(line[m[1]:]) != "" && !strings.HasPrefix(strings.TrimSpace(line[m[1]:]), ",") {
			continue
		}
		// An apostrophe year ('94) has no word boundary in front; \b then sits inside a word.
		if m[0] > 0 && line[m[0]-1] == '-' {
			continue
		}
		var g []string
		for i := 0; i < len(m); i += 2 {
			if m[i] < 0 {
				g = append(g, "")
			} else {
				g = append(g, line[m[i]:m[i+1]])
			}
		}
		if e := r.fn(g); e != "" && strings.TrimLeft(e, "[") < time.Now().AddDate(1, 0, 0).Format("2006") {
			before, after := strings.TrimRight(line[:m[0]], " ,;-–(["), strings.TrimLeft(line[m[1]:], " ,;-–)]")
			rest := before
			if rest != "" && after != "" {
				rest += ", "
			}
			return Parse(e), rest + after
		}
	}
	return Date{}, line
}

// Say reads what a person typed into the date box. The whole of it has to be a date.
func Say(s string) (Date, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Date{}, true
	}
	if strings.HasPrefix(s, "'") { // give '94 the word boundary it needs
		s = "1" + s
		d, rest := Find(strings.Replace(s, "1'", year(s[1:4]), 1)[0:4] + s[4:])
		return d, rest == ""
	}
	s = regexp.MustCompile(`'(\d\d)\b`).ReplaceAllStringFunc(s, year)
	d, rest := Find(s)
	return d, d.EDTF != "" && rest == ""
}

// Parse shows a stored EDTF value.
func Parse(e string) Date {
	d := Date{EDTF: e, Text: e}
	switch {
	case e == "":
	case strings.HasPrefix(e, "[") && strings.Contains(e, ".."):
		a, b, _ := strings.Cut(strings.Trim(e, "[]"), "..")
		d.Text = "Between " + a + " and " + b
	case strings.HasPrefix(e, "["):
		d.Text = strings.ReplaceAll(strings.Trim(e, "[]"), ",", " or ")
	case strings.HasSuffix(e, "X"):
		d.Text = "The " + strings.TrimSuffix(e, "X") + "0s"
	case strings.HasSuffix(e, "~"):
		d.Plain = strings.TrimSuffix(e, "~")
		d.Text = "About " + d.Plain
	case len(e) == 7 && e[5] == '2':
		d.Plain = e[:4]
		d.Text = seasonName[e[5:]] + " " + e[:4]
	default:
		if len(e) > 10 {
			d.EDTF, e = e[:10], e[:10]
		}
		d.Plain = e
		d.Text = e
		if t, err := time.Parse("2006-01-02", e); err == nil {
			d.Text = t.Format("January 2, 2006")
		} else if t, err := time.Parse("2006-01", e); err == nil {
			d.Text = t.Format("January 2006")
		}
	}
	return d
}

var inName = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)[-_. ]?(0[1-9]|1[0-2])[-_. ]?(0[1-9]|[12]\d|3[01])(?:\D|$|_?\d{6}(?:\D|$))`),
	regexp.MustCompile(`(?:^|\D)(\d\d)(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])[-_ ]\d{4,6}(?:\D|$)`),
}

// InName finds the date a recorder or phone put in a file name.
func InName(name string) (Date, bool) {
	for _, re := range inName {
		if m := re.FindStringSubmatch(name); m != nil {
			y := m[1]
			if len(y) == 2 {
				y = "20" + y
			}
			if e := day(y, m[2], m[3]); e != "" && e <= time.Now().Format("2006-01-02") {
				return Parse(e), true
			}
		}
	}
	return Date{}, false
}
