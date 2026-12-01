package main

// Cadastro das câmeras.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const maxCameras = 9

type Config struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	User      string `json:"user"`
	Pass      string `json:"pass"`
	RTSPPort  int    `json:"rtspPort"`
	ONVIFPort int    `json:"onvifPort"`
	InvertX   bool   `json:"invertX"`
	InvertY   bool   `json:"invertY"`
}

// Camera junta a configuração ao estado de movimento, que é independente por câmera.
type Camera struct {
	Config
	onvif    *Onvif
	moveMu   sync.Mutex
	lastSeq  float64
	watchdog *time.Timer
}

var cams []*Camera // protegido por mu

func newCamera(c Config) *Camera {
	return &Camera{Config: c, onvif: &Onvif{
		url:  "http://" + net.JoinHostPort(c.Host, fmt.Sprint(c.ONVIFPort)) + "/onvif/device_service",
		user: c.User, pass: c.Pass}}
}

// find requer mu travado.
func find(id string) (int, *Camera) {
	for i, c := range cams {
		if c.ID == id {
			return i, c
		}
	}
	return -1, nil
}

func camera(id string) (*Camera, error) {
	mu.Lock()
	defer mu.Unlock()
	if _, c := find(id); c != nil {
		return c, nil
	}
	return nil, errors.New("câmera não encontrada")
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return "c" + hex.EncodeToString(b)
}

// slug transforma o nome da câmera em um trecho seguro para nomes de arquivo.
func slug(name string) string {
	var b strings.Builder
	n := 0
	for _, r := range name {
		if n == 24 {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		n++
	}
	if s := strings.Trim(b.String(), "-"); s != "" {
		return s
	}
	return "camera"
}

func save(list []*Camera) error {
	configs := []Config{}
	for _, c := range list {
		configs = append(configs, c.Config)
	}
	data, err := json.MarshalIndent(configs, "", "  ")
	if err != nil {
		return err
	}
	// Grava em arquivo temporário e renomeia, para não corromper a configuração.
	path := filepath.Join(dataDir, "cameras.json")
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// load lê o cadastro; na primeira vez converte o camera.json das versões com uma câmera só.
func load() error {
	data, err := os.ReadFile(filepath.Join(dataDir, "cameras.json"))
	if err == nil {
		var configs []Config
		if err := json.Unmarshal(data, &configs); err != nil {
			return fmt.Errorf("o arquivo cameras.json está danificado: %w", err)
		}
		for _, c := range configs {
			cams = append(cams, newCamera(c))
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	old := filepath.Join(dataDir, "camera.json")
	data, err = os.ReadFile(old)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil || c.Host == "" {
		log.Println("camera.json antigo ignorado:", err)
		return nil
	}
	c.ID, c.Name = newID(), "Câmera 1"
	cams = []*Camera{newCamera(c)}
	if err := save(cams); err != nil {
		return err
	}
	return os.Remove(old) // evita deixar uma segunda cópia da senha
}

// sameConnection indica que o vídeo não precisa ser reiniciado.
func sameConnection(a, b Config) bool {
	return a.Host == b.Host && a.User == b.User && a.Pass == b.Pass && a.RTSPPort == b.RTSPPort
}

func public(c *Camera) map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "host": c.Host, "user": c.User, "hasPass": c.Pass != "",
		"rtspPort": c.RTSPPort, "onvifPort": c.ONVIFPort, "invertX": c.InvertX, "invertY": c.InvertY}
}

func handleCameras(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		mu.Lock()
		defer mu.Unlock()
		list := []any{}
		for _, c := range cams {
			list = append(list, public(c))
		}
		reply(w, list, nil)
		return
	}
	var c Config
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&c); err != nil {
		reply(w, nil, err)
		return
	}
	c.Name, c.Host, c.User = strings.TrimSpace(c.Name), strings.TrimSpace(c.Host), strings.TrimSpace(c.User)
	if c.RTSPPort == 0 {
		c.RTSPPort = 554
	}
	if c.ONVIFPort == 0 {
		c.ONVIFPort = 2020
	}
	mu.Lock()
	defer mu.Unlock()
	i, old := find(c.ID)
	switch {
	case c.ID != "" && old == nil:
		reply(w, nil, errors.New("câmera não encontrada"))
		return
	case old == nil && len(cams) >= maxCameras:
		reply(w, nil, fmt.Errorf("o limite é de %d câmeras", maxCameras))
		return
	}
	if old != nil && c.Pass == "" && c.Host == old.Host && c.User == old.User {
		c.Pass = old.Pass // campo vazio mantém a senha salva
	}
	if c.Host == "" || c.User == "" || c.Pass == "" || strings.ContainsAny(c.Host, "/\\@?# ") {
		reply(w, nil, errors.New("informe o IP (somente números ou nome), o usuário e a senha"))
		return
	}
	if c.Name == "" {
		c.Name = fmt.Sprintf("Câmera %d", len(cams)+1)
		if old != nil {
			c.Name = old.Name
		}
	}
	if r := []rune(c.Name); len(r) > 30 {
		c.Name = string(r[:30])
	}
	list := append([]*Camera{}, cams...)
	if old == nil {
		c.ID = newID()
		list = append(list, newCamera(c))
	} else {
		list[i] = newCamera(c)
	}
	if err := save(list); err != nil {
		reply(w, nil, fmt.Errorf("não consegui salvar. Coloque o programa numa pasta com permissão de escrita: %w", err))
		return
	}
	cams = list
	restart := old == nil || !sameConnection(old.Config, c)
	result := map[string]any{"id": c.ID, "restarted": restart}
	if restart {
		// A câmera já foi salva: uma falha aqui é só um aviso, para o formulário não cadastrá-la de novo.
		if err := startEngine(); err != nil {
			log.Println(err)
			result["warning"] = err.Error()
		}
	}
	reply(w, result, nil)
}

func handleDeleteCamera(w http.ResponseWriter, r *http.Request) {
	var q struct{ ID string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&q); err != nil {
		reply(w, nil, err)
		return
	}
	rec.Stop(q.ID) // antes de travar mu: o gravador também o usa
	mu.Lock()
	defer mu.Unlock()
	i, old := find(q.ID)
	if old == nil {
		reply(w, nil, errors.New("câmera não encontrada"))
		return
	}
	list := append(append([]*Camera{}, cams[:i]...), cams[i+1:]...)
	if err := save(list); err != nil {
		reply(w, nil, err)
		return
	}
	cams = list
	if err := startEngine(); err != nil {
		log.Println(err) // a remoção já foi salva
	}
	reply(w, nil, nil)
}
