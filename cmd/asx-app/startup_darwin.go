package main

import "log"

func desktopWindowClass(string) string { return "" }
func reopenDesktop(string) bool        { return false }
func startupError(err error)           { log.Fatal(err) }
