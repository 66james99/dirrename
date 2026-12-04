// Package model contains the data structures shared by scanning, planning,
// renaming and the terminal UI.
package model

import "time"

// Marker codes shown at the end of proposed directory names.
const (
	MarkerOvernight = "ON"  // overnight offset changed this level's name
	MarkerMultiDate = "MD"  // leaf contains media from more than one date
	MarkerSpan      = "SP"  // a used token spans multiple values
	MarkerNoDate    = "ND"  // media exists but no usable capture dates
	MarkerAlready   = "ALR" // name already looks like the active pattern
	MarkerConflict  = "CON" // sibling collision or existing target
	MarkerInvalid   = "INV" // invalid directory name
)

// Severity separates informational warnings from blocking errors.
type Severity int

const (
	SeverityWarning Severity = iota
	SeverityError
)

// Marker is a short diagnostic attached to a directory.
type Marker struct {
	Code     string
	Severity Severity
	Detail   string
}

// DirNode is a directory discovered during the scan together with the
// metadata and plan information derived from it.
type DirNode struct {
	Path     string
	Name     string
	Depth    int
	Parent   *DirNode
	Children []*DirNode

	// Values read directly from the directory during the scan.
	MediaCount   int
	UndatedCount int
	Captures     []time.Time // raw capture times of media directly in this directory

	// Aggregated values (own media plus all descendants), computed by the planner.
	AllCaptures    []time.Time // effective capture times, sorted ascending
	AllRawCaptures []time.Time // capture times before the overnight offset, sorted ascending
	AllMediaCount  int
	AllUndated     int
	HasMedia       bool
	IsLeaf         bool // no sub-directories
	MediaLeaf      bool // has media and no descendant with media

	// Plan information.
	Level        int // 0 = base (deepest media leaves), -1 = not applicable
	PatternIndex int
	Pattern      string
	NewName      string
	WillRename   bool
	Excluded     bool
	Markers      []Marker
	Status       string

	// Populated by phase 2.
	RenameError string
}

// AddMarker adds a marker, replacing any existing marker with the same code.
func (n *DirNode) AddMarker(code string, severity Severity, detail string) {
	for i := range n.Markers {
		if n.Markers[i].Code == code {
			n.Markers[i].Severity = severity
			n.Markers[i].Detail = detail
			return
		}
	}
	n.Markers = append(n.Markers, Marker{Code: code, Severity: severity, Detail: detail})
}

// RemoveMarker removes a marker by code.
func (n *DirNode) RemoveMarker(code string) {
	for i := len(n.Markers) - 1; i >= 0; i-- {
		if n.Markers[i].Code == code {
			n.Markers = append(n.Markers[:i], n.Markers[i+1:]...)
		}
	}
}

// ClearMarkers removes every marker from the node.
func (n *DirNode) ClearMarkers() {
	n.Markers = nil
}

// HasError reports whether the node has any blocking marker.
func (n *DirNode) HasError() bool {
	for _, m := range n.Markers {
		if m.Severity == SeverityError {
			return true
		}
	}
	return false
}

// HasWarning reports whether the node has any warning marker.
func (n *DirNode) HasWarning() bool {
	for _, m := range n.Markers {
		if m.Severity == SeverityWarning {
			return true
		}
	}
	return false
}

// MarkerCodes returns the marker codes in insertion order.
func (n *DirNode) MarkerCodes() []string {
	codes := make([]string, 0, len(n.Markers))
	for _, m := range n.Markers {
		codes = append(codes, m.Code)
	}
	return codes
}

// MarkerDetails returns the human-readable details for the node's markers.
func (n *DirNode) MarkerDetails() []string {
	details := make([]string, 0, len(n.Markers))
	for _, m := range n.Markers {
		if m.Detail != "" {
			details = append(details, m.Detail)
		}
	}
	return details
}

// Tree is the result of a scan.
type Tree struct {
	Root     *DirNode
	Nodes    []*DirNode // pre-order
	MaxDepth int
}
