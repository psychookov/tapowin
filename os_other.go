//go:build !windows

// Usado apenas para testes fora do Windows.
package main

import (
	"log"
	"os/exec"
)

const engineName = "go2rtc"

func prepare(*exec.Cmd)          {}
func attach(*exec.Cmd)           {}
func openWindow(u, _ string)     { log.Println("abrir", u) }
func alert(msg string)           { log.Println(msg) }
func openFolder(string) error    { return nil }
func showExisting(u, d string)   { openWindow(u, d) }
func hasWebView() bool           { return false }
func runWindow(_, _ string) bool { return false }
func setFullscreen(bool)         {}
func keepAwake() func()          { return func() {} }
