package main

import (
	"errors"
	"fmt"
)

func moveToTrash(path string) error {
	return fmt.Errorf("move running application to the recycle bin: %w", errors.ErrUnsupported)
}
