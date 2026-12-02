// TapoWin: visualizador portátil para Windows, com controle PTZ, para câmeras Tapo.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui
var uiFiles embed.FS

//go:embed bin
var binFiles embed.FS

const appAddr = "127.0.0.1:18484"

var (
	mu       sync.Mutex
	engine   *exec.Cmd
	engAddr  string
	engAuth  string
	dataDir  string
	photoDir string
	native   bool // janela própria (WebView2)
	clients  int
	idle     *time.Timer
)

func randomHex() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func extractEngine() (string, error) {
	data, err := binFiles.ReadFile("bin/" + engineName)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dataDir, engineName)
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(data)) {
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			return path, nil
		}
	}
	return path, os.WriteFile(path, data, 0o755)
}

func stopEngine() {
	if engine != nil && engine.Process != nil {
		engine.Process.Kill()
		engine.Wait()
		engine = nil
	}
	os.Remove(filepath.Join(dataDir, "go2rtc.yaml"))
}

// startEngine (re)inicia o go2rtc, que converte o RTSP da câmera para o navegador.
// Deve ser chamada com mu travado.
func startEngine() error {
	stopEngine()
	if len(cams) == 0 {
		return nil
	}
	bin, err := extractEngine()
	if err != nil {
		return fmt.Errorf("não foi possível gravar o motor de vídeo: %w", err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	engAddr = l.Addr().String()
	l.Close()
	user, pass := randomHex(), randomHex()
	engAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	// Cada câmera tem dois fluxos: <id>_hd e <id>_sd.
	streams := map[string]string{}
	for _, c := range cams {
		for quality, path := range map[string]string{"hd": "/stream1", "sd": "/stream2"} {
			u := url.URL{Scheme: "rtsp", User: url.UserPassword(c.User, c.Pass),
				Host: net.JoinHostPort(c.Host, fmt.Sprint(c.RTSPPort)), Path: path}
			streams[c.ID+"_"+quality] = u.String()
		}
	}
	// JSON também é YAML válido. Só os módulos necessários ficam ativos.
	conf, _ := json.Marshal(map[string]any{
		"app":     map[string]any{"modules": []string{"api", "ws", "rtsp", "mp4"}},
		"api":     map[string]any{"listen": engAddr, "username": user, "password": pass, "local_auth": true},
		"rtsp":    map[string]any{"listen": ""},
		"log":     map[string]any{"level": "warn"},
		"streams": streams,
	})
	confPath := filepath.Join(dataDir, "go2rtc.yaml")
	if err := os.WriteFile(confPath, conf, 0o600); err != nil {
		return err
	}
	cmd := exec.Command(bin, "-c", confPath)
	cmd.Dir = dataDir
	cmd.Stdout, cmd.Stderr = log.Writer(), log.Writer()
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("não foi possível iniciar o motor de vídeo (antivírus?): %w", err)
	}
	attach(cmd)
	engine = cmd
	for i := 0; i < 50; i++ {
		c, err := net.DialTimeout("tcp", engAddr, 100*time.Millisecond)
		if err == nil {
			c.Close()
			os.Remove(confPath) // já foi lido: não deixa senhas em arquivo
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("o motor de vídeo não respondeu")
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(502)
		v = map[string]string{"erro": err.Error()}
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}

func clamp(v float64) float64 { return max(-1, min(1, v)) }

func handlePTZ(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Cam, Action, Token, Name string
		X, Y, Seq                float64
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&q); err != nil {
		reply(w, nil, err)
		return
	}
	c, err := camera(q.Cam)
	if err != nil {
		reply(w, nil, err)
		return
	}
	o := c.onvif
	switch q.Action {
	case "move", "stop", "step":
		// Comandos de movimento são serializados; um "move" atrasado nunca passa por cima de um "stop".
		c.moveMu.Lock()
		defer c.moveMu.Unlock()
		if q.Action != "stop" && q.Seq <= c.lastSeq {
			reply(w, nil, nil)
			return
		}
		c.lastSeq = max(c.lastSeq, q.Seq)
		if c.watchdog != nil {
			c.watchdog.Stop()
		}
		switch q.Action {
		case "move":
			// Parada automática se a interface parar de renovar o comando.
			c.watchdog = time.AfterFunc(1500*time.Millisecond, func() {
				c.moveMu.Lock()
				defer c.moveMu.Unlock()
				if err := o.Stop(); err != nil {
					log.Println("parada automática:", err)
				}
			})
			err = o.Move(clamp(q.X), clamp(q.Y))
		case "step":
			err = o.Step(clamp(q.X), clamp(q.Y))
		default:
			err = o.Stop()
		}
		reply(w, nil, err)
	case "presets":
		p, err := o.Presets()
		reply(w, p, err)
	case "save":
		reply(w, nil, o.SavePreset(q.Name))
	case "goto":
		reply(w, nil, o.GotoPreset(q.Token))
	case "remove":
		reply(w, nil, o.RemovePreset(q.Token))
	default:
		reply(w, nil, errors.New("ação desconhecida"))
	}
}

func quit() {
	rec.StopAll()
	mu.Lock()
	stopEngine()
	os.Exit(0)
}

// handleAlive mantém uma conexão por janela aberta; sem janelas, o programa encerra.
func handleAlive(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	mu.Lock()
	clients++
	if idle != nil {
		idle.Stop()
	}
	mu.Unlock()
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		clients--
		if clients == 0 && !native {
			idle = time.AfterFunc(15*time.Second, quit)
		}
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
			return
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

func handlePhoto(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
	if err != nil || len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 {
		reply(w, nil, errors.New("imagem inválida"))
		return
	}
	if err := os.MkdirAll(photoDir, 0o700); err != nil {
		reply(w, nil, err)
		return
	}
	c, err := camera(r.URL.Query().Get("cam"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	path := filepath.Join(photoDir, "foto_"+slug(c.Name)+"_"+time.Now().Format("2006-01-02_15-04-05.000")+".jpg")
	reply(w, map[string]string{"file": path}, os.WriteFile(path, data, 0o600))
}

func routes() http.Handler {
	ui, _ := fs.Sub(uiFiles, "ui")
	static := http.FileServer(http.FS(ui))
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			mu.Lock()
			addr, auth := engAddr, engAuth
			mu.Unlock()
			p.SetURL(&url.URL{Scheme: "http", Host: addr})
			p.Out.Host = addr
			p.Out.Header.Del("Origin")
			p.Out.Header.Set("Authorization", auth)
		},
		Transport: &http.Transport{Proxy: nil},
	}
	m := http.NewServeMux()
	m.Handle("/", static)
	m.HandleFunc("/api/cameras", handleCameras)
	m.HandleFunc("POST /api/cameras/delete", handleDeleteCamera)
	m.HandleFunc("POST /api/ptz", handlePTZ)
	m.HandleFunc("/api/alive", handleAlive)
	m.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, nil)
		time.AfterFunc(300*time.Millisecond, quit)
	})
	m.HandleFunc("/api/record", handleRecord)
	m.HandleFunc("POST /api/photo", handlePhoto)
	m.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, openFolder(rec.dir))
	})
	m.HandleFunc("POST /api/fullscreen", func(w http.ResponseWriter, r *http.Request) {
		if !native {
			reply(w, map[string]bool{"native": false}, nil)
			return
		}
		on := r.URL.Query().Get("on") == "1"
		setFullscreen(on)
		reply(w, map[string]bool{"native": true, "full": on}, nil)
	})
	m.Handle("GET /video-stream.js", proxy)
	m.Handle("GET /video-rtc.js", proxy)
	m.HandleFunc("GET /api/ws", func(w http.ResponseWriter, r *http.Request) {
		id, quality, _ := strings.Cut(r.URL.Query().Get("src"), "_")
		_, err := camera(id)
		// Só fluxos cadastrados, sem parâmetros extras.
		if err != nil || (quality != "hd" && quality != "sd") || r.URL.RawQuery != "src="+id+"_"+quality {
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
	// Só aceita chamadas vindas da própria janela do programa.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if r.Host != appAddr || (o != "" && o != "http://"+appAddr) ||
			(r.Method == http.MethodPost && r.Header.Get("X-TapoWin") != "1") {
			http.Error(w, "acesso negado", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		m.ServeHTTP(w, r)
	})
}

// migrate renomeia as pastas da versão anterior (TapoCam), preservando configuração e arquivos.
func migrate(base string) {
	for _, n := range []string{"dados", "gravacoes", "fotos"} {
		old, cur := filepath.Join(base, "TapoCam-"+n), filepath.Join(base, "TapoWin-"+n)
		if _, err := os.Stat(cur); errors.Is(err, os.ErrNotExist) {
			if err := os.Rename(old, cur); err != nil && !errors.Is(err, os.ErrNotExist) {
				alert("Não consegui trazer a pasta " + old + ". Feche o TapoCam antigo e abra o TapoWin de novo.")
				os.Exit(1)
			}
		}
	}
}

// locations decide onde ficam os arquivos. Portátil (há pastas TapoWin-*, TapoCam-* ou o arquivo
// portable.txt ao lado do programa): tudo ao lado do .exe. Instalado: dados em %LOCALAPPDATA%,
// gravações em Vídeos e fotos em Imagens.
func locations(exeDir string) (base, data, recs, photos string) {
	portable := false
	for _, n := range []string{"portable.txt", "TapoWin-dados", "TapoCam-dados"} {
		if _, err := os.Stat(filepath.Join(exeDir, n)); err == nil {
			portable = true
		}
	}
	if home, ok := userFolders(); ok && !portable {
		return home.app, filepath.Join(home.app, "dados"), filepath.Join(home.videos, "TapoWin"), filepath.Join(home.pictures, "TapoWin")
	}
	return exeDir, filepath.Join(exeDir, "TapoWin-dados"), filepath.Join(exeDir, "TapoWin-gravacoes"), filepath.Join(exeDir, "TapoWin-fotos")
}

func init() { runtime.LockOSThread() } // a janela precisa da thread principal

func main() {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	base := filepath.Dir(exe)
	var recDir string
	base, dataDir, recDir, photoDir = locations(base)

	l, err := net.Listen("tcp", appAddr)
	if err != nil {
		showExisting("http://"+appAddr, dataDir) // já está aberto
		return
	}
	if dataDir == filepath.Join(base, "TapoWin-dados") {
		migrate(base)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		alert("Não consigo criar arquivos nesta pasta. Mova o TapoWin para outra (ex.: Documentos ou um pendrive).")
		return
	}
	rec.dir = recDir
	if f, err := os.Create(filepath.Join(dataDir, "tapowin.log")); err == nil {
		log.SetOutput(f)
	}
	mu.Lock()
	if err := load(); err != nil {
		log.Println(err)
		alert("Não consegui ler o cadastro de câmeras: " + err.Error())
		os.Exit(1) // não sobrescreve um cadastro que não pôde ser lido
	}
	if err := startEngine(); err != nil {
		log.Println(err)
		alert(err.Error())
	}
	mu.Unlock()
	native = hasWebView()
	handler := routes()
	if native {
		go func() { log.Println(http.Serve(l, handler)) }()
		if runWindow("http://"+appAddr, dataDir) {
			quit()
		}
		mu.Lock()
		native = false
		mu.Unlock()
		l.Close()
		if l, err = net.Listen("tcp", appAddr); err != nil {
			alert("Não foi possível abrir a janela do TapoWin.")
			quit()
		}
	}
	// Sem o componente WebView2: usa o navegador, como na versão anterior.
	idle = time.AfterFunc(90*time.Second, quit) // ninguém abriu a janela
	go openWindow("http://"+appAddr, dataDir)
	log.Println(http.Serve(l, handler))
}
