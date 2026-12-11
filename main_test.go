package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/gpu"
)

func TestParseDefaults(t *testing.T) {
	c, err := parseConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8090" || c.LlamaURL != "http://127.0.0.1:8080" || c.KeyFile != "" ||
		c.SlotsTimeout != time.Second || c.GPU != 0 || c.WarnTemp != 75 || c.HotTemp != 83 ||
		c.History != time.Hour || c.Demo {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestParseFlags(t *testing.T) {
	c, err := parseConfig([]string{"-listen", "127.0.0.1:1", "-llama-url", "http://x:1", "-api-key-file", "/k",
		"-slots-timeout", "2s", "-gpu", "1", "-warn-temp", "60", "-hot-temp", "70", "-history", "30m", "-demo"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:1" || c.LlamaURL != "http://x:1" || c.KeyFile != "/k" ||
		c.SlotsTimeout != 2*time.Second || c.GPU != 1 || c.WarnTemp != 60 || c.HotTemp != 70 ||
		c.History != 30*time.Minute || !c.Demo {
		t.Fatalf("flags: %+v", c)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := parseConfig([]string{"-bogus"}); err == nil {
		t.Fatal("unknown flag accepted")
	}
}

func TestWarnMustBeBelowHot(t *testing.T) {
	if _, err := parseConfig([]string{"-warn-temp", "80", "-hot-temp", "80"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestHistoryTooShort(t *testing.T) {
	if _, err := parseConfig([]string{"-history", "30s"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestKeyFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "key")
	os.WriteFile(p, []byte("  SECRET-KEY-123\n"), 0o600)
	k, err := readKey(p)
	if err != nil || k != "SECRET-KEY-123" {
		t.Fatalf("got %q %v", k, err)
	}

	_, err = readKey(filepath.Join(dir, "missing"))
	if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "missing")) {
		t.Fatalf("missing: %v", err)
	}

	e := filepath.Join(dir, "empty")
	os.WriteFile(e, []byte(" \n"), 0o600)
	_, err = readKey(e)
	if err == nil || !strings.Contains(err.Error(), "is empty") || !strings.Contains(err.Error(), e) {
		t.Fatalf("empty: %v", err)
	}
}

// syncBuf is a goroutine-safe log sink.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// start runs the service and returns its address, log and a stop func that
// cancels and waits for run to return.
func start(t *testing.T, args ...string) (addr string, log *syncBuf, stop func()) {
	t.Helper()
	log = &syncBuf{}
	ch := make(chan string, 1)
	onListen = func(a string) { ch <- a }
	t.Cleanup(func() { onListen = nil })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, args, log) }()
	select {
	case addr = <-ch:
	case err := <-done:
		t.Fatalf("run exited: %v\n%s", err, log)
	case <-time.After(3 * time.Second):
		t.Fatal("no listen")
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("run: %v", err)
				}
			case <-time.After(8 * time.Second):
				t.Error("run did not return")
			}
		})
	}
	t.Cleanup(stop)
	return addr, log, stop
}

func get(t *testing.T, url string) string {
	t.Helper()
	r, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func TestEndToEndNoKeyLeak(t *testing.T) {
	const key = "SECRET-KEY-123"
	var mu sync.Mutex
	var n int
	var sawBearer bool
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		odd := n%2 == 1
		if r.Header.Get("Authorization") == "Bearer "+key {
			sawBearer = true
		}
		mu.Unlock()
		if odd {
			http.Error(w, "nope", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/slots":
			io.WriteString(w, `[{"id":0,"is_processing":false}]`)
		default:
			io.WriteString(w, `{"data":[{"id":"m"}]}`)
		}
	}))
	defer llm.Close()

	old := openGPU
	openGPU = func(int) gpu.Source { return &gpu.Fake{GPUName: "Fake", Fans: 1} }
	defer func() { openGPU = old }()

	kf := filepath.Join(t.TempDir(), "key")
	os.WriteFile(kf, []byte(key+"\n"), 0o600)
	addr, log, stop := start(t, "-listen", "127.0.0.1:0", "-llama-url", llm.URL, "-api-key-file", kf)
	time.Sleep(2 * time.Second)

	base := "http://" + addr
	for _, p := range []string{"/", "/api/info", "/api/history", "/swiftbar", "/no/such/path"} {
		if strings.Contains(get(t, base+p), key) {
			t.Errorf("%s leaks key", p)
		}
	}
	stop()
	mu.Lock()
	saw := sawBearer
	mu.Unlock()
	if !saw {
		t.Error("fake server never saw the bearer key")
	}
	out := log.String()
	if strings.Contains(out, key) {
		t.Errorf("log leaks key:\n%s", out)
	}
	if !strings.Contains(out, "api_key_file="+kf) {
		t.Errorf("startup line missing key file path:\n%s", out)
	}
}

func TestDemoServes(t *testing.T) {
	addr, _, _ := start(t, "-demo", "-listen", "127.0.0.1:0", "-llama-url", "http://127.0.0.1:1", "-api-key-file", "/nonexistent")
	deadline := time.Now().Add(3 * time.Second)
	for {
		sb := get(t, "http://"+addr+"/swiftbar")
		h := get(t, "http://"+addr+"/api/history")
		if strings.TrimSpace(sb) != "" && strings.TrimSpace(h) != "[]" && h != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("not serving: swiftbar=%q history=%q", sb, h)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestRunBadFlags(t *testing.T) {
	if err := run(context.Background(), []string{"-history", "1s"}, io.Discard); err == nil {
		t.Fatal("expected error")
	}
}

var allFlags = []string{"-listen", "-llama-url", "-api-key-file", "-slots-timeout", "-gpu", "-warn-temp", "-hot-temp", "-history", "-demo"}

func TestHelpPrintsUsage(t *testing.T) {
	var buf bytes.Buffer
	if err := run(context.Background(), []string{"-h"}, &buf); err != nil {
		t.Fatalf("-h returned %v", err)
	}
	for _, f := range allFlags {
		if !strings.Contains(buf.String(), f) {
			t.Errorf("usage missing %s:\n%s", f, buf.String())
		}
	}
}

func TestBadFlagPrintsUsage(t *testing.T) {
	var buf bytes.Buffer
	if err := run(context.Background(), []string{"-bogus"}, &buf); err == nil {
		t.Fatal("expected error")
	}
	out := buf.String()
	if !strings.Contains(out, "-bogus") || !strings.Contains(out, "-listen") {
		t.Errorf("want error line and usage:\n%s", out)
	}
}

func TestRunMissingKeyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nokey")
	err := run(context.Background(), []string{"-api-key-file", p, "-listen", "127.0.0.1:0"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("got %v", err)
	}
}
