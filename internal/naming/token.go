// Package naming parses and renders directory naming patterns.
package naming

import "fmt"

// Supported tokens. Tokens are written in patterns as %name%.
const (
	TokenYear        = "year"
	TokenMonth       = "month"
	TokenMonthShort  = "monthshort"
	TokenMonthOfYear = "monthofyear"
	TokenDayOfMonth  = "dayofmonth"
	TokenDayOfWeek   = "dayofweek"
	TokenDayOfYear   = "dayofyear"
	TokenDate        = "date"
	TokenOriginal    = "originalname"
	TokenCount       = "count"
)

var knownTokens = map[string]struct{}{
	TokenYear:        {},
	TokenMonth:       {},
	TokenMonthShort:  {},
	TokenMonthOfYear: {},
	TokenDayOfMonth:  {},
	TokenDayOfWeek:   {},
	TokenDayOfYear:   {},
	TokenDate:        {},
	TokenOriginal:    {},
	TokenCount:       {},
}

// TokenDoc describes one token for help screens and documentation.
type TokenDoc struct {
	Token       string
	Description string
	Example     string
}

// TokenDocs returns the documented token list in display order.
func TokenDocs() []TokenDoc {
	return []TokenDoc{
		{TokenYear, "Four digit year", "2023"},
		{TokenMonth, "Full month name", "March"},
		{TokenMonthShort, "Short month name", "Mar"},
		{TokenMonthOfYear, "Zero padded month number", "03"},
		{TokenDayOfMonth, "Zero padded day of month", "07"},
		{TokenDayOfWeek, "Weekday name", "Tuesday"},
		{TokenDayOfYear, "Zero padded day of year", "066"},
		{TokenDate, "ISO date", "2023-03-07"},
		{TokenOriginal, "Original directory name (after stripPrefix)", "Trip to Rome"},
		{TokenCount, "Number of media files", "42"},
	}
}

// IsDateToken reports whether the token depends on capture dates.
func IsDateToken(token string) bool {
	switch token {
	case TokenYear, TokenMonth, TokenMonthShort, TokenMonthOfYear,
		TokenDayOfMonth, TokenDayOfWeek, TokenDayOfYear, TokenDate:
		return true
	}
	return false
}

// IsKnownToken reports whether token is supported.
func IsKnownToken(token string) bool {
	_, ok := knownTokens[token]
	return ok
}

func tokenDisplay(token string) string {
	return fmt.Sprintf("%%%s%%", token)
}
