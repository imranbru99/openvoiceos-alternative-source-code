package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/agent"
	"github.com/imranbru99/openvoiceos-alternative-source-code/internal/platform"
)

func (s *service) skills(ws int64) []Row {
	rs, _ := s.a.DB.All("SELECT * FROM skills WHERE workspace_id=? AND status='active' ORDER BY id LIMIT 1000", ws)
	return rs
}

func fill(t string, in map[string]string, esc func(string) string) string {
	return slotRe.ReplaceAllStringFunc(t, func(m string) string { return esc(in[m[1:len(m)-1]]) })
}

func plain(s string) string { return s }

func (s *service) model(ws Row) agent.Model {
	if ws.S("llm_base") != "" && ws.S("llm_model") != "" {
		return agent.Model{Base: ws.S("llm_base"), Name: ws.S("llm_model"), Key: s.a.Open(ws.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true}
}

func getJSON(c context.Context, private bool, rq *http.Request) (any, []byte, error) {
	c, cancel := context.WithTimeout(c, 15*time.Second)
	defer cancel()
	rs, err := agent.Client(private, 15*time.Second).Do(rq.WithContext(c))
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address may contain private details
		}
		return nil, nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 1<<20))
	if err != nil {
		return nil, nil, err
	}
	if rs.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("the service answered with status %d", rs.StatusCode)
	}
	var v any
	_ = json.Unmarshal(b, &v)
	return v, b, nil
}

func (s *service) fetch(c context.Context, k Row, in map[string]string) (string, error) {
	var body io.Reader
	if k.S("method") == "POST" {
		body = strings.NewReader(fill(k.S("body"), in, func(v string) string { b, _ := json.Marshal(v); return string(b[1 : len(b)-1]) }))
	}
	head, query, hasQuery := strings.Cut(k.S("url"), "?")
	u := fill(head, in, url.PathEscape)
	if hasQuery {
		u += "?" + fill(query, in, url.QueryEscape)
	}
	rq, err := http.NewRequestWithContext(c, map[bool]string{true: "POST", false: "GET"}[k.S("method") == "POST"], u, body)
	if err != nil {
		return "", errors.New("the web address is not valid")
	}
	if body != nil {
		rq.Header.Set("Content-Type", "application/json")
	}
	if a := s.a.Open(k.S("auth")); a != "" {
		rq.Header.Set("Authorization", a)
	}
	v, raw, err := getJSON(c, s.a.Cfg.AllowPrivateNet, rq)
	if err != nil {
		return "", err
	}
	if p := k.S("path"); p != "" {
		x, ok := Dig(v, p)
		if !ok {
			return "", errors.New("the answer has no value at " + p)
		}
		return platform.Trunc(1000, x), nil
	}
	if v == nil {
		return platform.Trunc(300, strings.TrimSpace(string(raw))), nil
	}
	return "", nil
}

var sky = map[int]string{0: "clear", 1: "mostly clear", 2: "partly cloudy", 3: "cloudy", 45: "foggy", 48: "foggy", 51: "light drizzle", 53: "drizzle", 55: "heavy drizzle", 61: "light rain", 63: "rain", 65: "heavy rain", 71: "light snow", 73: "snow", 75: "heavy snow", 80: "light showers", 81: "showers", 82: "heavy showers", 95: "thunderstorms", 96: "thunderstorms with hail", 99: "thunderstorms with hail"}

// weather reads the current weather from Open-Meteo.
func (s *service) weather(c context.Context, city string) (string, error) {
	get := func(u string) (any, error) {
		rq, err := http.NewRequestWithContext(c, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		v, _, err := getJSON(c, false, rq)
		return v, err
	}
	g, err := get("https://geocoding-api.open-meteo.com/v1/search?count=1&name=" + url.QueryEscape(platform.Trunc(100, city)))
	if err != nil {
		return "", err
	}
	lat, ok := Dig(g, "results.0.latitude")
	if !ok {
		return "I do not know a place called " + city + ".", nil
	}
	lon, _ := Dig(g, "results.0.longitude")
	name, _ := Dig(g, "results.0.name")
	w, err := get("https://api.open-meteo.com/v1/forecast?current=temperature_2m,weather_code&daily=temperature_2m_max,temperature_2m_min&forecast_days=1&timezone=auto&latitude=" + lat + "&longitude=" + lon)
	if err != nil {
		return "", err
	}
	t, ok := Dig(w, "current.temperature_2m")
	if !ok {
		return "", errors.New("the weather service gave no temperature")
	}
	code, _ := Dig(w, "current.weather_code")
	hi, _ := Dig(w, "daily.temperature_2m_max.0")
	lo, _ := Dig(w, "daily.temperature_2m_min.0")
	n, _ := strconv.Atoi(code)
	kind := sky[n]
	if kind == "" {
		kind = "changeable"
	}
	return fmt.Sprintf("In %s it is %s degrees and %s. Today goes from %s to %s.", name, t, kind, lo, hi), nil
}
