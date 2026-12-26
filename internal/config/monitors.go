package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Monitors are the local monitors a session uses, by the numbers the
// profile's FreeRDP client lists with /list:monitor. The first is the remote
// machine's main one, so the order counts. Empty means every monitor when
// Profile.Multimon is on.
//
// The numbers mean nothing beyond that client and the screens as they are
// connected now: the same two are 0 and 1 to xfreerdp3, and may be 3 and 4 to
// sdl-freerdp3.
type Monitors []int

const (
	// maxMonitors is how many FreeRDP takes; it drops any more unsaid.
	maxMonitors = 16
	// maxMonitor is the highest number FreeRDP reads.
	maxMonitor = 65535
)

// String is the list as FreeRDP takes it, such as "3,4".
func (m Monitors) String() string {
	parts := make([]string, len(m))
	for i, n := range m {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

// ParseMonitors reads monitor numbers separated by commas or spaces, and
// refuses a list a profile could not hold. No numbers give no list.
func ParseMonitors(s string) (Monitors, error) {
	var out Monitors
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil, &FieldError{Field: keyMonitors, Msg: fmt.Sprintf("%q is not a monitor number", f)}
		}
		out = append(out, n)
	}
	if err := validateMonitors(out); err != nil {
		return nil, err
	}
	return out, nil
}

func assignMonitors(m map[string]any, dst *Monitors) error {
	v, ok := m[keyMonitors]
	if !ok {
		return nil
	}
	notList := &FieldError{Field: keyMonitors, Msg: "must be a list of monitor numbers, such as [0, 1]"}
	var out Monitors
	// A list Wicket set is []int until the file is read again.
	items, ok := decodedList(v).([]any)
	if !ok {
		return notList
	}
	for _, item := range items {
		n, ok := item.(int64)
		if !ok {
			return notList
		}
		if n < 0 || n > maxMonitor {
			return monitorRangeError(n)
		}
		out = append(out, int(n))
	}
	*dst = out
	return nil
}

func monitorRangeError(n int64) error {
	return &FieldError{Field: keyMonitors, Msg: fmt.Sprintf("%d is not between 0 and %d", n, maxMonitor)}
}

// validateMonitors refuses what FreeRDP would misread or refuse whatever the
// screens are. Whether a monitor exists is only known when connecting.
func validateMonitors(m Monitors) error {
	if len(m) > maxMonitors {
		return &FieldError{Field: keyMonitors, Msg: fmt.Sprintf("must be at most %d", maxMonitors)}
	}
	for i, n := range m {
		if n < 0 || n > maxMonitor {
			return monitorRangeError(int64(n))
		}
		if slices.Contains(m[:i], n) {
			return &FieldError{Field: keyMonitors, Msg: fmt.Sprintf("%d is there twice", n)}
		}
	}
	return nil
}
