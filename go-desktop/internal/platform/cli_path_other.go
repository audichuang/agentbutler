//go:build !windows

package platform

func setUserPath(string, bool) error { return nil }
