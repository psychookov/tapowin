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

type Recorder struct {
	mu      sync.Mutex
	opt     RecOptions
	cancel  context.CancelFunc
	done    chan struct{}
	since   time.Time
	active  map[string]bool // arquivos sendo escritos
	lastOK  time.Time
	message string // motivo da última parada ou falha
	dir     string
}

var rec = &Recorder{opt: RecOptions{"hd", 10, 5, false}, active: map[string]bool{}}

const recPrefix = "tapo_"

func (r *Recorder) On() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cancel != nil
}

func (r *Recorder) Start(o RecOptions) error {
	if o.Quality != "sd" {
		o.Quality = "hd"
	}
	if o.Minutes <= 0 || o.Minutes > 60 {
		o.Minutes = 10
	}
	if o.MaxGB <= 0 {
		o.MaxGB = 5
	}
	if _, err := camera(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("não consegui criar a pasta de gravações: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return nil
	}
	if !o.DeleteOld && r.used() >= limit(o) {
		return errors.New("limite de espaço já atingido. Aumente o limite, apague gravações ou permita apagar as antigas")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.opt, r.cancel, r.done = o, cancel, make(chan struct{})
	r.since, r.lastOK, r.message = time.Now(), time.Time{}, ""
	go r.run(ctx, cancel, o, r.done)
	return nil
}

// Stop encerra a gravação e espera os arquivos serem fechados.
func (r *Recorder) Stop() {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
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

func (r *Recorder) run(ctx context.Context, cancel context.CancelFunc, o RecOptions, done chan struct{}) {
	var wg sync.WaitGroup
	release := keepAwake()
	defer func() {
		cancel()
		wg.Wait()
		release()
		r.mu.Lock()
		r.cancel = nil
		r.mu.Unlock()
		close(done)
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
			if err := r.record(c, o.Quality, s.ready); err != nil && c.Err() == nil {
				log.Println("gravação:", err)
				r.mu.Lock()
				r.message = "Gravação interrompida, tentando de novo: " + err.Error()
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
				r.message = "Gravação parada: limite de espaço atingido."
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

func (r *Recorder) create() (*os.File, error) {
	base := recPrefix + time.Now().Format("2006-01-02_15-04-05")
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
func (r *Recorder) record(ctx context.Context, quality string, ready chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Sem dados por 15 s: desiste e deixa o laço principal reconectar.
	stall := time.AfterFunc(15*time.Second, cancel)
	defer stall.Stop()

	mu.Lock()
	addr, auth := engAddr, engAuth
	mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/api/stream.mp4?src="+quality+"&mp4=flac", nil)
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
				f, err = r.create()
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
				r.lastOK, r.message = time.Now(), ""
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

func handleRecord(w http.ResponseWriter, q *http.Request) {
	if q.Method == http.MethodPost {
		var body struct {
			On bool
			RecOptions
		}
		if err := json.NewDecoder(io.LimitReader(q.Body, 4096)).Decode(&body); err != nil {
			reply(w, nil, err)
			return
		}
		if !body.On {
			rec.Stop()
		} else if err := rec.Start(body.RecOptions); err != nil {
			reply(w, nil, err)
			return
		}
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	on := rec.cancel != nil
	seconds := 0
	if on {
		seconds = int(time.Since(rec.since).Seconds())
	}
	reply(w, map[string]any{"on": on, "seconds": seconds, "writing": on && time.Since(rec.lastOK) < 10*time.Second,
		"usedMB": rec.used() >> 20, "message": rec.message, "dir": rec.dir}, nil)
}
