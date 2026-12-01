package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Gravação opcional: baixa o MP4 do motor de vídeo e grava em trechos no disco.

type RecOptions struct {
	Quality   string  `json:"quality"`
	Minutes   float64 `json:"minutes"`
	MaxGB     float64 `json:"maxGB"`
	DeleteOld bool    `json:"deleteOld"`
}

// session é a gravação em andamento (ou a última) de uma câmera.
type session struct {
	cancel  context.CancelFunc // nil quando parada
	done    chan struct{}
	since   time.Time
	lastOK  time.Time
	message string // motivo da última parada ou falha
}

type Recorder struct {
	mu       sync.Mutex
	sessions map[string]*session // por id de câmera
	active   map[string]bool     // arquivos sendo escritos
	dir      string
}

var rec = &Recorder{sessions: map[string]*session{}, active: map[string]bool{}}

const recPrefix = "tapo_"

// On indica se alguma câmera está gravando.
func (r *Recorder) On() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessions {
		if s.cancel != nil {
			return true
		}
	}
	return false
}

func (r *Recorder) Start(id string, o RecOptions) error {
	if o.Quality != "sd" {
		o.Quality = "hd"
	}
	if o.Minutes <= 0 || o.Minutes > 60 {
		o.Minutes = 10
	}
	if o.MaxGB <= 0 {
		o.MaxGB = 5
	}
	c, err := camera(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("não consegui criar a pasta de gravações: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.sessions[id]; s != nil && s.cancel != nil {
		return nil
	}
	if !o.DeleteOld && r.used() >= limit(o) {
		return errors.New("limite de espaço já atingido. Aumente o limite, apague gravações ou permita apagar as antigas")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{cancel: cancel, done: make(chan struct{}), since: time.Now()}
	r.sessions[id] = s
	go r.run(ctx, s, id, slug(c.Name), o)
	return nil
}

// Stop encerra a gravação de uma câmera e espera os arquivos serem fechados.
func (r *Recorder) Stop(id string) {
	r.mu.Lock()
	var cancel context.CancelFunc
	var done chan struct{}
	if s := r.sessions[id]; s != nil {
		cancel, done = s.cancel, s.done
	}
	r.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (r *Recorder) StopAll() {
	r.mu.Lock()
	var ids []string
	for id := range r.sessions {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	for _, id := range ids {
		r.Stop(id)
	}
}

func limit(o RecOptions) int64 { return int64(o.MaxGB * (1 << 30)) }

type recFile struct {
	path string
	size int64
	when time.Time
}

// files lista somente os arquivos criados pelo gravador, do mais antigo ao mais novo.
func (r *Recorder) files() []recFile {
	entries, _ := os.ReadDir(r.dir)
	var out []recFile
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, recPrefix) || !strings.HasSuffix(n, ".mp4") {
			continue
		}
		if i, err := e.Info(); err == nil {
			out = append(out, recFile{filepath.Join(r.dir, n), i.Size(), i.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].when.Before(out[j].when) })
	return out
}

func (r *Recorder) used() (total int64) {
	for _, f := range r.files() {
		total += f.size
	}
	return
}

// enforce aplica o limite de espaço. Retorna false se a gravação deve parar. Requer mu travado.
func (r *Recorder) enforce(o RecOptions) bool {
	list := r.files()
	var total int64
	for _, f := range list {
		total += f.size
	}
	for _, f := range list {
		if total < limit(o) {
			return true
		}
		if o.DeleteOld && !r.active[f.path] && os.Remove(f.path) == nil {
			total -= f.size
		}
	}
	return total < limit(o)
}

func (r *Recorder) run(ctx context.Context, sess *session, id, name string, o RecOptions) {
	cancel := sess.cancel
	var wg sync.WaitGroup
	release := keepAwake()
	defer func() {
		cancel()
		wg.Wait()
		release()
		r.mu.Lock()
		sess.cancel = nil
		r.mu.Unlock()
		close(sess.done)
	}()

	type segment struct {
		stop        context.CancelFunc
		ready, done chan struct{}
	}
	open := func() segment {
		c, stop := context.WithCancel(ctx)
		s := segment{stop, make(chan struct{}), make(chan struct{})}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(s.done)
			defer stop()
			if err := r.record(c, sess, id+"_"+o.Quality, name, s.ready); err != nil && c.Err() == nil {
				log.Println("gravação:", err)
				r.mu.Lock()
				sess.message = "Gravação interrompida, tentando de novo: " + err.Error()
				r.mu.Unlock()
			}
		}()
		return s
	}

	length := time.Duration(o.Minutes * float64(time.Minute))
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	cur := open()
	timer := time.NewTimer(length)
	var next *segment
	for {
		var nextReady, nextDone chan struct{}
		if next != nil {
			nextReady, nextDone = next.ready, next.done
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			r.mu.Lock()
			ok := r.enforce(o)
			if !ok {
				sess.message = "Gravação parada: limite de espaço atingido."
			}
			r.mu.Unlock()
			if !ok {
				return
			}
		case <-timer.C:
			// Abre o próximo trecho antes de fechar o atual, para não perder imagem.
			s := open()
			next = &s
		case <-nextReady:
			cur.stop()
			cur, next = *next, nil
			timer.Reset(length)
		case <-nextDone:
			next = nil
			timer.Reset(5 * time.Second)
		case <-cur.done:
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			if next != nil {
				cur, next = *next, nil
			} else {
				cur = open()
			}
			timer.Reset(length)
		}
	}
}

func (r *Recorder) create(camName string) (*os.File, error) {
	base := recPrefix + camName + "_" + time.Now().Format("2006-01-02_15-04-05")
	for i := 1; ; i++ {
		name := base + ".mp4"
		if i > 1 {
			name = fmt.Sprintf("%s_%d.mp4", base, i)
		}
		f, err := os.OpenFile(filepath.Join(r.dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
}

// record grava um trecho até o contexto ser cancelado. ready é fechado quando há imagem no arquivo.
func (r *Recorder) record(ctx context.Context, sess *session, stream, camName string, ready chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Sem dados por 15 s: desiste e deixa o laço principal reconectar.
	stall := time.AfterFunc(15*time.Second, cancel)
	defer stall.Stop()

	mu.Lock()
	addr, auth := engAddr, engAuth
	mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/api/stream.mp4?src="+stream+"&mp4=flac", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	res, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return errors.New("sem vídeo da câmera")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("sem vídeo da câmera")
	}

	var f *os.File
	var written int64
	defer func() {
		if f == nil {
			return
		}
		f.Close()
		r.mu.Lock()
		delete(r.active, f.Name())
		r.mu.Unlock()
		if written < 16<<10 {
			os.Remove(f.Name()) // só o cabeçalho, sem imagem
		}
	}()
	buf := make([]byte, 64<<10)
	signaled := false
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			stall.Reset(15 * time.Second)
			if f == nil {
				r.mu.Lock()
				f, err = r.create(camName)
				if err == nil {
					r.active[f.Name()] = true
				}
				r.mu.Unlock()
				if err != nil {
					f = nil
					return fmt.Errorf("não consegui criar o arquivo: %w", err)
				}
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return fmt.Errorf("falha ao gravar no disco: %w", werr)
			}
			written += int64(n)
			if written >= 64<<10 {
				r.mu.Lock()
				sess.lastOK, sess.message = time.Now(), ""
				r.mu.Unlock()
				if !signaled {
					signaled = true
					close(ready)
				}
			}
		}
		if err == io.EOF {
			return errors.New("a câmera encerrou o vídeo")
		}
		if err != nil {
			return errors.New("o vídeo parou de chegar")
		}
	}
}

// handleRecord consulta o estado (GET) ou liga e desliga a gravação das câmeras indicadas (POST).
func handleRecord(w http.ResponseWriter, q *http.Request) {
	if q.Method == http.MethodPost {
		var body struct {
			Cams []string
			On   bool
			RecOptions
		}
		if err := json.NewDecoder(io.LimitReader(q.Body, 4096)).Decode(&body); err != nil {
			reply(w, nil, err)
			return
		}
		for _, id := range body.Cams {
			if !body.On {
				rec.Stop(id)
			} else if err := rec.Start(id, body.RecOptions); err != nil {
				reply(w, nil, err)
				return
			}
		}
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	states := map[string]any{}
	for id, s := range rec.sessions {
		on := s.cancel != nil
		seconds := 0
		if on {
			seconds = int(time.Since(s.since).Seconds())
		}
		states[id] = map[string]any{"on": on, "seconds": seconds,
			"writing": on && time.Since(s.lastOK) < 10*time.Second, "message": s.message}
	}
	reply(w, map[string]any{"cameras": states, "usedMB": rec.used() >> 20, "dir": rec.dir}, nil)
}
