//go:build unix

package install

import "os"

func writeTestCommand(target, link string) error  { return os.Symlink(target, link) }
func readTestCommand(link string) (string, error) { return os.Readlink(link) }
