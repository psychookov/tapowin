package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Cliente ONVIF mínimo (somente o necessário para PTZ).
type Onvif struct {
	url, user, pass string
	mu              sync.Mutex
	offset          time.Duration // relógio da câmera - relógio do PC
	profile         string
}

var onvifHTTP = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

type Preset struct {
	Token string `json:"token"`
	Name  string `json:"name"`
}

type envelope struct {
	Body struct {
		Fault *struct {
			Reason  string `xml:"Reason>Text"`
			Subcode string `xml:"Code>Subcode>Value"`
		} `xml:"Fault"`
		Profiles []struct {
			Token string    `xml:"token,attr"`
			PTZ   *struct{} `xml:"PTZConfiguration"`
		} `xml:"GetProfilesResponse>Profiles"`
		Presets []struct {
			Token string `xml:"token,attr"`
			Name  string `xml:"Name"`
		} `xml:"GetPresetsResponse>Preset"`
		Date struct {
			Y  int `xml:"Date>Year"`
			Mo int `xml:"Date>Month"`
			D  int `xml:"Date>Day"`
			H  int `xml:"Time>Hour"`
			Mi int `xml:"Time>Minute"`
			S  int `xml:"Time>Second"`
		} `xml:"GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
	} `xml:"Body"`
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (o *Onvif) security() string {
	nonce := make([]byte, 16)
	rand.Read(nonce)
	created := time.Now().Add(o.offset).UTC().Format("2006-01-02T15:04:05.000Z")
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(o.pass))
	const wss = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-"
	return `<s:Header><Security s:mustUnderstand="1" xmlns="` + wss + `wssecurity-secext-1.0.xsd"><UsernameToken>` +
		`<Username>` + esc(o.user) + `</Username>` +
		`<Password Type="` + wss + `username-token-profile-1.0#PasswordDigest">` + base64.StdEncoding.EncodeToString(h.Sum(nil)) + `</Password>` +
		`<Nonce EncodingType="` + wss + `soap-message-security-1.0#Base64Binary">` + base64.StdEncoding.EncodeToString(nonce) + `</Nonce>` +
		`<Created xmlns="` + wss + `wssecurity-utility-1.0.xsd">` + created + `</Created>` +
		`</UsernameToken></Security></s:Header>`
}

func (o *Onvif) call(body string, auth bool) (*envelope, error) {
	head := ""
	if auth {
		head = o.security()
	}
	msg := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" ` +
		`xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" ` +
		`xmlns:tptz="http://www.onvif.org/ver20/ptz/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		head + `<s:Body>` + body + `</s:Body></s:Envelope>`
	res, err := onvifHTTP.Post(o.url, "application/soap+xml; charset=utf-8", strings.NewReader(msg))
	if err != nil {
		log.Println("onvif:", err)
		return nil, errors.New("sem resposta da câmera na porta ONVIF. Confira o IP, a porta e a rede")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var e envelope
	if err := xml.Unmarshal(data, &e); err != nil {
		return nil, fmt.Errorf("resposta ONVIF inválida (HTTP %d)", res.StatusCode)
	}
	if f := e.Body.Fault; f != nil {
		if strings.Contains(f.Subcode, "NotAuthorized") || res.StatusCode == 401 {
			return nil, errors.New("usuário ou senha da Conta da Câmera recusados")
		}
		return nil, fmt.Errorf("a câmera recusou o comando: %s %s", f.Reason, f.Subcode)
	}
	if res.StatusCode != 200 {
		if res.StatusCode == 401 {
			return nil, errors.New("usuário ou senha da Conta da Câmera recusados")
		}
		return nil, fmt.Errorf("erro ONVIF HTTP %d", res.StatusCode)
	}
	return &e, nil
}

// ready sincroniza o relógio e descobre o perfil com PTZ (uma única vez).
func (o *Onvif) ready() (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.profile != "" {
		return o.profile, nil
	}
	if e, err := o.call(`<tds:GetSystemDateAndTime/>`, false); err == nil && e.Body.Date.Y > 0 {
		d := e.Body.Date
		o.offset = time.Until(time.Date(d.Y, time.Month(d.Mo), d.D, d.H, d.Mi, d.S, 0, time.UTC))
	}
	e, err := o.call(`<trt:GetProfiles/>`, true)
	if err != nil {
		return "", err
	}
	for _, p := range e.Body.Profiles {
		if p.PTZ != nil {
			o.profile = p.Token
			return o.profile, nil
		}
	}
	if len(e.Body.Profiles) > 0 {
		o.profile = e.Body.Profiles[0].Token
		return o.profile, nil
	}
	return "", errors.New("a câmera não informou nenhum perfil de vídeo")
}

func (o *Onvif) ptz(op, inner string) (*envelope, error) {
	p, err := o.ready()
	if err != nil {
		return nil, err
	}
	return o.call(`<tptz:`+op+`><tptz:ProfileToken>`+esc(p)+`</tptz:ProfileToken>`+inner+`</tptz:`+op+`>`, true)
}

func (o *Onvif) Move(x, y float64) error {
	_, err := o.ptz("ContinuousMove", fmt.Sprintf(`<tptz:Velocity><tt:PanTilt x="%.2f" y="%.2f"/></tptz:Velocity>`, x, y))
	return err
}

func (o *Onvif) Step(x, y float64) error {
	_, err := o.ptz("RelativeMove", fmt.Sprintf(`<tptz:Translation><tt:PanTilt x="%.3f" y="%.3f"/></tptz:Translation>`, x, y))
	return err
}

func (o *Onvif) Stop() error {
	_, err := o.ptz("Stop", `<tptz:PanTilt>true</tptz:PanTilt><tptz:Zoom>true</tptz:Zoom>`)
	return err
}

func (o *Onvif) Presets() ([]Preset, error) {
	e, err := o.ptz("GetPresets", "")
	if err != nil {
		return nil, err
	}
	out := []Preset{}
	for _, p := range e.Body.Presets {
		out = append(out, Preset{p.Token, p.Name})
	}
	return out, nil
}

func (o *Onvif) SavePreset(name string) error {
	_, err := o.ptz("SetPreset", `<tptz:PresetName>`+esc(name)+`</tptz:PresetName>`)
	return err
}

func (o *Onvif) GotoPreset(token string) error {
	_, err := o.ptz("GotoPreset", `<tptz:PresetToken>`+esc(token)+`</tptz:PresetToken>`)
	return err
}

func (o *Onvif) RemovePreset(token string) error {
	_, err := o.ptz("RemovePreset", `<tptz:PresetToken>`+esc(token)+`</tptz:PresetToken>`)
	return err
}
