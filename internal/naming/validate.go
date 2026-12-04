package naming

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// ValidateName checks that name is a safe directory name on the current
// platform. The checks are deliberately conservative so that renamed folders
// remain usable on the common file systems.
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("name is empty")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("name %q is reserved", name)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("name is not valid UTF-8")
	}
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("name contains a path separator")
	}
	for _, r := range name {
		if r < 32 || r == 127 {
			return fmt.Errorf("name contains a control character")
		}
	}
	if utf8.RuneCountInString(name) > 255 {
		return fmt.Errorf("name is longer than 255 characters")
	}

	if runtime.GOOS == "windows" {
		if strings.ContainsAny(name, `<>:"|?*`) {
			return fmt.Errorf("name contains a character Windows does not allow")
		}
		if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return fmt.Errorf("name ends with a dot or space")
		}
		base := name
		if i := strings.IndexByte(base, '.'); i >= 0 {
			base = base[:i]
		}
		upper := strings.ToUpper(base)
		switch upper {
		case "CON", "PRN", "AUX", "NUL":
			return fmt.Errorf("name is a reserved Windows device name")
		}
		if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) {
			if upper[3] >= '1' && upper[3] <= '9' {
				return fmt.Errorf("name is a reserved Windows device name")
			}
		}
	}
	return nil
}

// ValidatePath checks the full path length for the target name. Windows
// without long-path support is the limiting case.
func ValidatePath(parent, name string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	full := filepath.Join(parent, name)
	if len(full) > 259 {
		return fmt.Errorf("resulting path is %d characters (Windows limit is 259)", len(full))
	}
	return nil
}
