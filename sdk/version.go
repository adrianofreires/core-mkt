package sdk

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is the version of the contract between the Core and its modules (ADR-03).
const Version = "0.44.0"

// Supports reports why a module written for the SDK version wanted cannot run on this one. A module
// needs the same major version, or the same minor one before 1.0.0, and nothing newer than Version.
func Supports(wanted string) error {
	want, ok := parseVersion(wanted)
	if !ok {
		return fmt.Errorf("sdk: core_sdk_version %q is not a version such as %q", wanted, Version)
	}
	have, _ := parseVersion(Version)
	if want[0] != have[0] || want[0] == 0 && want[1] != have[1] || want[1] > have[1] || want[1] == have[1] && want[2] > have[2] {
		return fmt.Errorf("sdk: a module for SDK %s does not run on SDK %s", wanted, Version)
	}

	return nil
}

func parseVersion(version string) (parts [3]int, ok bool) {
	fields := strings.Split(version, ".")
	if len(fields) != len(parts) {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}

	return parts, true
}
