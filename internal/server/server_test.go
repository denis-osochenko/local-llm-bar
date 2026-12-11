package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/freeze"
	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/menubar"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

const host = "192.168.100.15:8090"

type env struct {
	h   http.Handler
	buf *history.Buffer
	now time.Time
	cfg menubar.Config
}

func newEnv(t *testing.T, info func() sample.Info) *env {
	t.Helper()
	e := &env{buf: history.New(100), now: time.Unix(1000, 0), cfg: menubar.Config{WarnTemp: 70, HotTemp: 80}}
	fz := freeze.New(freeze.DefaultHold, func() time.Time { return e.now })
	static := fstest.MapFS{
		"index.html":     {Data: []byte("<!doctype html><title>x</title>")},
		"sub/foo.txt":    {Data: []byte("foo")},
		"emptydir/.keep": {Data: []byte("")},
	}
	e.h = New(Deps{History: e.buf, Freezer: fz, Menu: e.cfg, Info: info, Static: static})
	return e
}

func (e *env) do(method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func smp(t int64, gen float64, temp int) sample.Sample {
	return sample.Sample{T: t, GenTPS: sample.Ptr(gen), PPTPS: sample.Ptr(0.0), Phase: sample.Ptr(sample.PhaseWriting), TempC: sample.Ptr(temp), PowerW: sample.Ptr(300), FanPct: []int{50}}
}

func TestSwiftbarLine(t *testing.T) {
	e := newEnv(t, nil)
	s := smp(1000, 48.2, 61)
	e.buf.Add(s)
	w := e.do("GET", "/swiftbar")
	if w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	if want := menubar.Line(s, host, e.cfg); w.Body.String() != want {
		t.Errorf("got %q want %q", w.Body.String(), want)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("ct %q", ct)
	}
	if strings.HasSuffix(w.Body.String(), "\n") {
		t.Error("trailing newline")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("cache-control")
	}
}

func TestSwiftbarEmptyHistory(t *testing.T) {
	e := newEnv(t, nil)
	w := e.do("GET", "/swiftbar")
	if w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	if want := menubar.Line(sample.Sample{}, host, e.cfg); w.Body.String() != want {
		t.Errorf("got %q want %q", w.Body.String(), want)
	}
}

func TestHistorySince(t *testing.T) {
	e := newEnv(t, nil)
	for _, ts := range []int64{1000, 2000, 3000} {
		e.buf.Add(smp(ts, 1, 50))
	}
	get := func(path string) []sample.Sample {
		w := e.do("GET", path)
		if w.Code != 200 {
			t.Fatalf("%s: code %d", path, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("ct %q", ct)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Error("cache-control")
		}
		var out []sample.Sample
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if n := len(get("/api/history?since=2000")); n != 1 {
		t.Errorf("since=2000: %d", n)
	}
	if n := len(get("/api/history")); n != 3 {
		t.Errorf("no since: %d", n)
	}
	if w := e.do("GET", "/api/history?since=abc"); w.Code != 400 {
		t.Errorf("abc: %d", w.Code)
	}
}

func TestHistoryEmptyIsArray(t *testing.T) {
	e := newEnv(t, nil)
	if got := strings.TrimSpace(e.do("GET", "/api/history").Body.String()); got != "[]" {
		t.Errorf("got %q", got)
	}
}

func TestFreezeEndToEnd(t *testing.T) {
	e := newEnv(t, nil)
	e.buf.Add(smp(1000, 10, 50))
	a := e.do("GET", "/swiftbar").Body.String()
	e.do("GET", "/api/history?popover=1")
	e.buf.Add(smp(2000, 99, 75))
	if b := e.do("GET", "/swiftbar").Body.String(); b != a {
		t.Errorf("not frozen: %q vs %q", b, a)
	}
	e.now = e.now.Add(5 * time.Second)
	if c := e.do("GET", "/swiftbar").Body.String(); c == a {
		t.Errorf("still frozen: %q", c)
	}
}

func TestNoPopoverNoFreeze(t *testing.T) {
	e := newEnv(t, nil)
	e.buf.Add(smp(1000, 10, 50))
	a := e.do("GET", "/swiftbar").Body.String()
	e.do("GET", "/api/history")
	e.buf.Add(smp(2000, 99, 75))
	if b := e.do("GET", "/swiftbar").Body.String(); b == a {
		t.Errorf("unexpectedly frozen: %q", b)
	}
}

func TestInfo(t *testing.T) {
	info := sample.Info{Hostname: "box", GPUName: "RTX", FanCount: 2, WarnTemp: 70, HotTemp: 80, HistorySeconds: 600}
	e := newEnv(t, func() sample.Info { return info })
	w := e.do("GET", "/api/info")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("code %d hdr %v", w.Code, w.Header())
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if v, ok := m["model"]; !ok || v != nil {
		t.Errorf("model %v ok=%v", v, ok)
	}
	if m["hostname"] != "box" || m["gpu_name"] != "RTX" || m["fan_count"] != float64(2) || m["history_seconds"] != float64(600) {
		t.Errorf("fields %v", m)
	}
	info.Model = sample.Ptr("qwen")
	w = e.do("GET", "/api/info")
	m = nil
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if m["model"] != "qwen" {
		t.Errorf("model %v", m["model"])
	}
}

func TestIndexServed(t *testing.T) {
	e := newEnv(t, nil)
	w := e.do("GET", "/")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("code %d ct %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w := e.do("HEAD", "/"); w.Code != 200 {
		t.Errorf("HEAD %d", w.Code)
	}
}

func TestStaticFileAndNoDirListing(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.do("GET", "/sub/foo.txt"); w.Code != 200 || w.Body.String() != "foo" {
		t.Errorf("foo: %d %q", w.Code, w.Body.String())
	}
	for _, p := range []string{"/sub/", "/sub", "/emptydir/"} {
		if w := e.do("GET", p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	e := newEnv(t, nil)
	for _, p := range []string{"/swiftbar", "/api/history", "/api/info", "/"} {
		if w := e.do("POST", p); w.Code != 405 {
			t.Errorf("POST %s: %d", p, w.Code)
		}
	}
	if w := e.do("HEAD", "/swiftbar"); w.Code != 200 {
		t.Errorf("HEAD swiftbar: %d", w.Code)
	}
}

func TestNotFound(t *testing.T) {
	e := newEnv(t, nil)
	for _, p := range []string{"/metrics", "/nope/x"} {
		if w := e.do("GET", p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestFreezeIsPerHost(t *testing.T) {
	e := newEnv(t, nil)
	e.buf.Add(smp(1000, 10, 50))
	a := e.do("GET", "/swiftbar").Body.String()
	e.do("GET", "/api/history?popover=1")
	e.buf.Add(smp(2000, 99, 75))
	req := httptest.NewRequest("GET", "/swiftbar", nil)
	req.Host = "other.example:8080"
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, req)
	if w.Body.String() == a || !strings.Contains(w.Body.String(), "other.example:8080") {
		t.Errorf("other Host got %q (first host's line was %q)", w.Body.String(), a)
	}
	if b := e.do("GET", "/swiftbar").Body.String(); b != a {
		t.Errorf("same Host not frozen: %q vs %q", b, a)
	}
}
