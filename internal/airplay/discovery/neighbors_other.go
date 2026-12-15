// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

//go:build !windows

package discovery

// neighborHosts has no neighbor table to read off Windows.
func neighborHosts() ([]string, error) { return nil, nil }
