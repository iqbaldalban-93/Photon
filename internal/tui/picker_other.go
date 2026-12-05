//go:build !windows

package tui

func listRoots() []string { return []string{"/"} }
