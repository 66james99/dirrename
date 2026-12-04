package naming

import (
	"fmt"
	"regexp"
	"strings"
)

// StripPrefix removes a prefix matching pattern from name. The pattern is a Go
// regular expression implicitly anchored at the start of the name. It returns
// the original name and false if the pattern is empty, does not match, or
// would consume the whole name.
func StripPrefix(name, pattern string) (string, bool, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return name, false, nil
	}
	re, err := regexp.Compile("^(?:" + pattern + ")")
	if err != nil {
		return name, false, fmt.Errorf("invalid stripPrefix regexp: %w", err)
	}
	loc := re.FindStringIndex(name)
	if loc == nil || loc[1] <= loc[0] {
		return name, false, nil
	}
	rest := name[loc[1]:]
	if strings.TrimSpace(rest) == "" {
		return name, false, nil
	}
	return rest, true, nil
}

// ValidateStripPrefix compiles a stripPrefix expression.
func ValidateStripPrefix(pattern string) error {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil
	}
	_, err := regexp.Compile("^(?:" + pattern + ")")
	if err != nil {
		return fmt.Errorf("invalid stripPrefix regexp: %w", err)
	}
	return nil
}
