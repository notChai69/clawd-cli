//go:build !windows

package main

func sysProxy() (string, string) { return "", "" }
