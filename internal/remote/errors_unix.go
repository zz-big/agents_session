//go:build unix

package remote

func connectionRefused(error) bool { return false }
