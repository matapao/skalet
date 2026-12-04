//go:build !windows

package gateway

// The containing directory is 0700 and the atomic account file 0600 on POSIX systems.
func seal(data []byte) ([]byte, error)   { return data, nil }
func unseal(data []byte) ([]byte, error) { return data, nil }
