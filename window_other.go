//go:build !windows

package main

func focusExisting() bool       { return false }
func killOthers()               {}
func runNative(url string) bool { return false }
