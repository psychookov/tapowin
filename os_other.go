//go:build !windows

// Usado apenas para testes fora do Windows.
package main

import (
	"log"
	"os"
	"os/exec"
)

const engineName = "go2rtc"

func prepare(*exec.Cmd)       {}
func attach(*exec.Cmd)        {}
func openWindow(u, _ string)  { log.Println("abrir", u) }
func alert(msg string)        { log.Println(msg) }
func openFolder(string) error { return nil }

// Fora do Windows (apenas testes) não há DPAPI: o conteúdo é só ofuscado de forma reversível.
func protect(p []byte) ([]byte, error) {
	out := make([]byte, len(p))
	for i, b := range p {
		out[i] = b ^ 0x5a
	}
	return out, nil
}
func unprotect(p []byte) ([]byte, error) { return protect(p) }
func userFolders() (f folders, ok bool) {
	// Só para testes: TAPOWIN_HOME simula uma instalação.
	if h := os.Getenv("TAPOWIN_HOME"); h != "" {
		return folders{h + "/app", h + "/Videos", h + "/Pictures"}, true
	}
	return
}

type folders struct{ app, videos, pictures string }

func showExisting(u, d string)   { openWindow(u, d) }
func hasWebView() bool           { return false }
func runWindow(_, _ string) bool { return false }
func setFullscreen(bool)         {}
func keepAwake() func()          { return func() {} }
