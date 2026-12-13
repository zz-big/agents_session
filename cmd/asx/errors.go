package main

import (
	"errors"
	"strconv"
	"strings"

	"asx/internal/redact"
)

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
