package safety

import (
	"regexp"
	"slices"
	"strings"
)

var dSeries = regexp.MustCompile(`^Standard_D[0-9]+(a?d?s_v[0-9]+)$`)

// SmallSize returns the 2-vCPU size of the same D series, or the size itself when
// the series is unknown. The scenarios' IaC derives it in the same way.
func SmallSize(size string) string {
	if m := dSeries.FindStringSubmatch(size); m != nil {
		return "Standard_D2" + m[1]
	}
	return size
}

// SizeApproved reports whether a size may be deployed. Approving a size also
// approves the 2-vCPU size of its series, which is never more expensive.
func SizeApproved(approved []string, size string) bool {
	return slices.ContainsFunc(approved, func(a string) bool {
		return strings.EqualFold(a, size) || strings.EqualFold(SmallSize(a), size)
	})
}
