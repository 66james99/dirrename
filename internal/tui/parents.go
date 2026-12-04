package tui

import "errors"

// errDeleteBaseLevel marks the base level as undeletable.
var errDeleteBaseLevel = errors.New("the base level cannot be removed")

// AddParentLevel appends a new parent pattern level at the highest position.
// The first entry is always the base level; appended entries are parents.
func AddParentLevel(levels []string) []string {
	out := make([]string, len(levels)+1)
	copy(out, levels)
	out[len(levels)] = ""
	return out
}

// DeleteParentLevel removes the highest parent pattern level, which is the
// last entry after the base level. The base level cannot be removed.
func DeleteParentLevel(levels []string) ([]string, error) {
	if len(levels) <= 1 {
		return nil, errDeleteBaseLevel
	}
	out := make([]string, len(levels)-1)
	copy(out, levels[:len(levels)-1])
	return out, nil
}
