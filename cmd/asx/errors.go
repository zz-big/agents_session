package main

import (
	"errors"
	"strconv"
	"strings"

	"asx/internal/redact"
)

// redactUsageError recognizes credentials in the original arguments before
// flag/fmt quoting can turn their quotes into backslash escapes. Only exact
// quoted argument/value occurrences in the diagnostic are replaced; fail also
// applies ordinary text redaction. Invalid --raw requests keep this safe path.
func redactUsageError(err error, args []string) error {
	message := err.Error()
	replace := func(value string) {
		safe, matches := redact.Apply(value)
		if len(matches) > 0 {
			message = strings.ReplaceAll(message, strconv.Quote(value), strconv.Quote(safe))
		}
	}
	for _, arg := range args {
		replace(arg)
		if strings.HasPrefix(arg, "-") {
			if _, value, ok := strings.Cut(arg, "="); ok {
				replace(value)
			}
		}
	}
	return errors.New(message)
}
