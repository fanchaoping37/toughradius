package common

import (
	"strings"
)

// NormalizeMACAddress returns a MAC address in upper-case colon notation.
// It accepts six-byte textual forms separated by colons or hyphens, compact
// twelve-digit hexadecimal values, and Cisco dotted notation. Invalid input
// returns an empty string.
func NormalizeMACAddress(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, ":", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, ".", "")
	if len(s) != 12 {
		return ""
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'A' && r <= 'F')) {
			return ""
		}
	}
	return s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" +
		s[6:8] + ":" + s[8:10] + ":" + s[10:12]
}
