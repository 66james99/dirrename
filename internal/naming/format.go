package naming

import (
	"fmt"
	"time"
)

func shortMonth(m time.Month) string {
	switch m {
	case time.January:
		return "Jan"
	case time.February:
		return "Feb"
	case time.March:
		return "Mar"
	case time.April:
		return "Apr"
	case time.May:
		return "May"
	case time.June:
		return "Jun"
	case time.July:
		return "Jul"
	case time.August:
		return "Aug"
	case time.September:
		return "Sep"
	case time.October:
		return "Oct"
	case time.November:
		return "Nov"
	case time.December:
		return "Dec"
	}
	return ""
}

func sameYear(a, b time.Time) bool  { return a.Year() == b.Year() }
func sameMonth(a, b time.Time) bool { return sameYear(a, b) && a.Month() == b.Month() }
func sameDay(a, b time.Time) bool   { return sameMonth(a, b) && a.Day() == b.Day() }

// rangeValue renders a token that spans multiple values. Endpoints are the
// earliest and latest full dates; narrower tokens include only the precision
// needed to keep the range unambiguous.
func rangeValue(token string, earliest, latest time.Time) string {
	switch token {
	case TokenYear:
		if sameYear(earliest, latest) {
			return fmt.Sprintf("%04d", earliest.Year())
		}
		return fmt.Sprintf("%04d-%04d", earliest.Year(), latest.Year())
	case TokenMonthOfYear:
		if sameYear(earliest, latest) {
			if sameMonth(earliest, latest) {
				return fmt.Sprintf("%02d", int(earliest.Month()))
			}
			return fmt.Sprintf("%02d-%02d", int(earliest.Month()), int(latest.Month()))
		}
		return fmt.Sprintf("%04d-%02d - %04d-%02d",
			earliest.Year(), int(earliest.Month()), latest.Year(), int(latest.Month()))
	case TokenMonth:
		if sameYear(earliest, latest) {
			if sameMonth(earliest, latest) {
				return earliest.Month().String()
			}
			return fmt.Sprintf("%s-%s", earliest.Month(), latest.Month())
		}
		return fmt.Sprintf("%s %04d - %s %04d",
			earliest.Month(), earliest.Year(), latest.Month(), latest.Year())
	case TokenMonthShort:
		if sameYear(earliest, latest) {
			if sameMonth(earliest, latest) {
				return shortMonth(earliest.Month())
			}
			return fmt.Sprintf("%s-%s", shortMonth(earliest.Month()), shortMonth(latest.Month()))
		}
		return fmt.Sprintf("%s %04d - %s %04d",
			shortMonth(earliest.Month()), earliest.Year(), shortMonth(latest.Month()), latest.Year())
	case TokenDayOfMonth:
		if sameMonth(earliest, latest) {
			return fmt.Sprintf("%02d-%02d", earliest.Day(), latest.Day())
		}
		return fmt.Sprintf("%s - %s", earliest.Format("2006-01-02"), latest.Format("2006-01-02"))
	case TokenDayOfWeek:
		return fmt.Sprintf("%s-%s", earliest.Weekday(), latest.Weekday())
	case TokenDayOfYear:
		if sameYear(earliest, latest) {
			return fmt.Sprintf("%03d-%03d", earliest.YearDay(), latest.YearDay())
		}
		return fmt.Sprintf("%s - %s", earliest.Format("2006-01-02"), latest.Format("2006-01-02"))
	case TokenDate:
		if sameDay(earliest, latest) {
			return earliest.Format("2006-01-02")
		}
		return fmt.Sprintf("%s - %s", earliest.Format("2006-01-02"), latest.Format("2006-01-02"))
	}
	return tokenValue(earliest, token)
}
