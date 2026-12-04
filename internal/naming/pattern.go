package naming

import (
	"fmt"
	"strings"
	"time"
)

// Mode controls how a node with several capture dates is rendered.
type Mode int

const (
	// ModeEarliest uses the earliest date. Used for base (leaf) directories.
	ModeEarliest Mode = iota
	// ModeRange substitutes earliest-latest when a token spans values.
	// Used for parent directories.
	ModeRange
)

// Data is the input to a render operation.
type Data struct {
	OriginalName string
	Count        int
	Times        []time.Time // sorted ascending; effective capture times
}

// Result is the outcome of rendering a pattern.
type Result struct {
	Name        string
	Spans       bool // at least one token was rendered as a range
	MissingDate bool // a date token was used but no capture dates were available
}

// Pattern is a parsed naming pattern.
type Pattern struct {
	Raw      string
	Segments []Segment
	tokens   map[string]struct{}
}

// Segment is either a literal run of text or a single token.
type Segment struct {
	Literal string
	Token   string
}

// Parse parses a naming pattern. Unknown tokens and unterminated tokens are
// reported as errors. Use %% for a literal percent sign.
func Parse(raw string) (*Pattern, error) {
	p := &Pattern{
		Raw:    raw,
		tokens: make(map[string]struct{}),
	}
	var literal strings.Builder

	flush := func() {
		if literal.Len() > 0 {
			p.Segments = append(p.Segments, Segment{Literal: literal.String()})
			literal.Reset()
		}
	}

	for i := 0; i < len(raw); {
		if raw[i] != '%' {
			literal.WriteByte(raw[i])
			i++
			continue
		}
		if i+1 < len(raw) && raw[i+1] == '%' {
			literal.WriteByte('%')
			i += 2
			continue
		}
		end := strings.IndexByte(raw[i+1:], '%')
		if end < 0 {
			return nil, fmt.Errorf("unterminated token at position %d (use %%%% for a literal percent sign)", i)
		}
		end += i + 1
		name := strings.ToLower(raw[i+1 : end])
		if name == "" {
			return nil, fmt.Errorf("empty token at position %d", i)
		}
		if !IsKnownToken(name) {
			return nil, fmt.Errorf("unknown token %%%s%%", raw[i+1:end])
		}
		flush()
		p.Segments = append(p.Segments, Segment{Token: name})
		p.tokens[name] = struct{}{}
		i = end + 1
	}
	flush()
	return p, nil
}

// Tokens returns the tokens used by the pattern.
func (p *Pattern) Tokens() []string {
	out := make([]string, 0, len(p.tokens))
	for _, seg := range p.Segments {
		if seg.Token == "" {
			continue
		}
		found := false
		for _, existing := range out {
			if existing == seg.Token {
				found = true
				break
			}
		}
		if !found {
			out = append(out, seg.Token)
		}
	}
	return out
}

// HasToken reports whether the pattern uses a token.
func (p *Pattern) HasToken(token string) bool {
	_, ok := p.tokens[token]
	return ok
}

// UsesDates reports whether the pattern uses any capture-date token.
func (p *Pattern) UsesDates() bool {
	for token := range p.tokens {
		if IsDateToken(token) {
			return true
		}
	}
	return false
}

// HasStructuredTokens reports whether the pattern does more than echo the
// original directory name. Used to avoid flagging every folder as already
// matching a pattern that is only %originalname%.
func (p *Pattern) HasStructuredTokens() bool {
	for token := range p.tokens {
		if token != TokenOriginal {
			return true
		}
	}
	return false
}

// Render expands the pattern using data and mode.
func (p *Pattern) Render(data Data, mode Mode) Result {
	var b strings.Builder
	var res Result

	for _, seg := range p.Segments {
		if seg.Token == "" {
			b.WriteString(seg.Literal)
			continue
		}
		value, spans, ok := resolveToken(seg.Token, data, mode)
		if !ok {
			res.MissingDate = true
			b.WriteString(tokenDisplay(seg.Token))
			continue
		}
		if spans {
			res.Spans = true
		}
		b.WriteString(value)
	}
	res.Name = b.String()
	return res
}

func resolveToken(token string, data Data, mode Mode) (value string, spans bool, ok bool) {
	switch token {
	case TokenOriginal:
		return data.OriginalName, false, true
	case TokenCount:
		return fmt.Sprintf("%d", data.Count), false, true
	}

	if len(data.Times) == 0 {
		return "", false, false
	}

	earliest := data.Times[0]
	latest := data.Times[len(data.Times)-1]

	if mode == ModeEarliest {
		return tokenValue(earliest, token), false, true
	}

	firstKey := ""
	firstValue := ""
	spans = false
	for i, t := range data.Times {
		key, val := tokenKeyValue(t, token)
		if i == 0 {
			firstKey, firstValue = key, val
			continue
		}
		if key != firstKey {
			spans = true
			break
		}
	}
	if !spans {
		return firstValue, false, true
	}
	return rangeValue(token, earliest, latest), true, true
}

func tokenValue(t time.Time, token string) string {
	_, value := tokenKeyValue(t, token)
	return value
}

func tokenKeyValue(t time.Time, token string) (key, value string) {
	switch token {
	case TokenYear:
		return fmt.Sprintf("%04d", t.Year()), fmt.Sprintf("%04d", t.Year())
	case TokenMonth:
		return fmt.Sprintf("%02d", int(t.Month())), t.Month().String()
	case TokenMonthShort:
		return fmt.Sprintf("%02d", int(t.Month())), shortMonth(t.Month())
	case TokenMonthOfYear:
		return fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month())), fmt.Sprintf("%02d", int(t.Month()))
	case TokenDayOfMonth:
		return fmt.Sprintf("%02d", t.Day()), fmt.Sprintf("%02d", t.Day())
	case TokenDayOfWeek:
		return fmt.Sprintf("%d", int(t.Weekday())), t.Weekday().String()
	case TokenDayOfYear:
		return fmt.Sprintf("%03d", t.YearDay()), fmt.Sprintf("%03d", t.YearDay())
	case TokenDate:
		iso := t.Format("2006-01-02")
		return iso, iso
	}
	return "", ""
}
