package runtimeid

import (
	"net/netip"
	"strings"
)

// Valid reports whether id is a lowercase DNS identity without wildcards or IP addresses.
func Valid(id string) bool {
	if id == "" || len(id) > 253 {
		return false
	}
	if _, parseErr := netip.ParseAddr(id); parseErr == nil {
		return false
	}
	for label := range strings.SplitSeq(id, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return false
			}
		}
	}
	return true
}
