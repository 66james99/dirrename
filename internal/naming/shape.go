package naming

import (
	"fmt"
	"regexp"
	"strings"
)

// ShapeRegexp compiles a loose matcher for the pattern's shape. Tokens are
// replaced with generic character classes (for example %dayofmonth% becomes
// \d{2}), while literals are matched exactly. It is used to warn when a
// directory already appears to follow the active pattern.
func (p *Pattern) ShapeRegexp() (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^(?:")
	for _, seg := range p.Segments {
		if seg.Token == "" {
			b.WriteString(regexp.QuoteMeta(seg.Literal))
			continue
		}
		shape, err := tokenShape(seg.Token)
		if err != nil {
			return nil, err
		}
		b.WriteString(shape)
	}
	b.WriteString(")$")
	return regexp.Compile(b.String())
}

func tokenShape(token string) (string, error) {
	switch token {
	case TokenYear:
		return `\d{4}`, nil
	case TokenMonthOfYear, TokenDayOfMonth:
		return `\d{2}`, nil
	case TokenDayOfYear:
		return `\d{3}`, nil
	case TokenDate:
		return `\d{4}-\d{2}-\d{2}`, nil
	case TokenMonth:
		return "(?i:" + monthAlternation(false) + ")", nil
	case TokenMonthShort:
		return "(?i:" + monthAlternation(true) + ")", nil
	case TokenDayOfWeek:
		return "(?i:" + weekdayAlternation() + ")", nil
	case TokenOriginal:
		return `.+`, nil
	case TokenCount:
		return `\d+`, nil
	}
	return "", fmt.Errorf("unknown token %q", token)
}

func monthAlternation(short bool) string {
	names := []string{
		"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December",
	}
	if short {
		for i, name := range names {
			names[i] = name[:3]
		}
	}
	// Longest first so that e.g. "March" wins over "Mar" in alternations.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if len(names[j]) > len(names[i]) {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	return strings.Join(names, "|")
}

func weekdayAlternation() string {
	return strings.Join([]string{
		"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday",
	}, "|")
}
