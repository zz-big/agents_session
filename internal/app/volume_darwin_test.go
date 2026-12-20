package app

import "testing"

func volumeTestPaths(t *testing.T) map[string]bool {
	return map[string]bool{"/bin/ls": true, t.TempDir(): false}
}
