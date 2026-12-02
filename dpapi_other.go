//go:build !windows

package main

// Вне Windows ключ лежит файлом с правами 0600.
func protect(b []byte) ([]byte, error)   { return b, nil }
func unprotect(b []byte) ([]byte, error) { return b, nil }
