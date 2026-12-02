//go:build !android

package main

func initLocalTimezone() (string, error) { return "", nil }
