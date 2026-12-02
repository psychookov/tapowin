package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const engineName = "go2rtc.exe"

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	job      uintptr
)

func prepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// attach coloca o motor num Job Object: se o TapoWin morrer, o Windows encerra o motor junto.
func attach(c *exec.Cmd) {
	if job == 0 {
		job, _, _ = kernel32.NewProc("CreateJobObjectW").Call(0, 0)
		// JOBOBJECT_EXTENDED_LIMIT_INFORMATION (144 bytes em 64 bits)
		var info struct {
			a, b       int64
			LimitFlags uint32
			rest       [124]byte
		}
		info.LimitFlags = 0x2000 // KILL_ON_JOB_CLOSE
		kernel32.NewProc("SetInformationJobObject").Call(job, 9, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	}
	h, err := syscall.OpenProcess(0x0101, false, uint32(c.Process.Pid)) // TERMINATE | SET_QUOTA
	if err == nil {
		kernel32.NewProc("AssignProcessToJobObject").Call(job, uintptr(h))
		syscall.CloseHandle(h)
	}
}

// openWindow abre o Edge/Chrome em modo aplicativo (janela própria); senão, o navegador padrão.
func openWindow(url, dataDir string) {
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		for _, rel := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			p := filepath.Join(root, rel)
			if _, err := os.Stat(p); root != "" && err == nil {
				if exec.Command(p, "--app="+url, "--window-size=1280,800").Start() == nil {
					return
				}
			}
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

type dataBlob struct {
	size uint32
	data *byte
}

func blobOf(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{uint32(len(b)), &b[0]}
}

var entropy = []byte("TapoWin cameras v1")

// protect cifra com a conta do Windows (DPAPI): só este usuário, neste PC, consegue abrir.
func protect(plain []byte) ([]byte, error) { return dpapi("CryptProtectData", plain) }
func unprotect(enc []byte) ([]byte, error) { return dpapi("CryptUnprotectData", enc) }

func dpapi(fn string, in []byte) ([]byte, error) {
	var out dataBlob
	ent, src := blobOf(entropy), blobOf(in)
	const uiForbidden = 0x1
	r, _, _ := syscall.NewLazyDLL("crypt32.dll").NewProc(fn).Call(uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&ent)), 0, 0, uiForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("falha na criptografia do Windows")
	}
	defer kernel32.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
}

type folders struct{ app, videos, pictures string }

func userFolders() (folders, bool) {
	local, profile := os.Getenv("LocalAppData"), os.Getenv("USERPROFILE")
	if local == "" || profile == "" {
		return folders{}, false
	}
	return folders{filepath.Join(local, "TapoWin"), filepath.Join(profile, "Videos"), filepath.Join(profile, "Pictures")}, true
}

func openFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return exec.Command("explorer.exe", dir).Start()
}

func alert(msg string) {
	t, _ := syscall.UTF16PtrFromString("TapoWin")
	m, _ := syscall.UTF16PtrFromString(msg)
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x30)
}
