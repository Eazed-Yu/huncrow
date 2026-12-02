//go:build !darwin

package lspinstall

func removeQuarantine(string) error { return nil }
