package llama

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const secret = "SECRET-KEY-123"

func bg() context.Context { return context.Background() }

func TestSlotsParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":0,"is_processing":true,"n_prompt_tokens_processed":2048,"extra":1},
{"id":1,"is_processing":false,"next_token":[{"n_decoded":37,"has_next_token":true}]}]`))
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, "", time.Second).Slots(bg())
	if err != nil {
		t.Fatal(err)
	}
	want := []Slot{{0, true, 2048, 0}, {1, false, 0, 37}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestSendsBearer(t *testing.T) {
	var h string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h = r.Header.Get("Authorization")
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "abc", time.Second).Slots(bg()); err != nil {
		t.Fatal(err)
	}
	if h != "Bearer abc" {
		t.Fatalf("header %q", h)
	}
}

func TestNoKeyNoHeader(t *testing.T) {
	var present bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, present = r.Header["Authorization"]
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "", time.Second).Slots(bg()); err != nil {
		t.Fatal(err)
	}
	if present {
		t.Fatal("Authorization header sent without key")
	}
}

func TestUnauthorized(t *testing.T) {
	for _, code := range []int{401, 403} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		c := NewClient(srv.URL, "k", time.Second)
		if _, err := c.Slots(bg()); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("slots %d: %v", code, err)
		}
		if _, err := c.Model(bg()); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("model %d: %v", code, err)
		}
		srv.Close()
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL, "", 50*time.Millisecond).Slots(bg())
	if err == nil || !IsTimeout(err) {
		t.Fatalf("want timeout, got %v", err)
	}
}

func TestContextDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(bg(), 30*time.Millisecond)
	defer cancel()
	_, err := NewClient(srv.URL, "", time.Second).Slots(ctx)
	if !IsTimeout(err) {
		t.Fatalf("want timeout, got %v", err)
	}
}

func TestServerDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := NewClient(url, "", time.Second).Slots(bg())
	if err == nil || IsTimeout(err) {
		t.Fatalf("want non-timeout error, got %v", err)
	}
}

func TestModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Write([]byte(`{"object":"list","data":[{"id":"qwen4-35b-a3b"}]}`))
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, "", time.Second).Model(bg())
	if err != nil || got != "qwen4-35b-a3b" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestModelEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "", time.Second).Model(bg()); err == nil {
		t.Fatal("want error")
	}
}

func TestNon200StatusOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("body-should-not-leak"))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL, "", time.Second).Slots(bg())
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "body-should-not-leak") {
		t.Fatalf("got %v", err)
	}
}

func TestKeyNeverInErrors(t *testing.T) {
	check := func(name string, c *Client) {
		for _, f := range []func() error{
			func() error { _, e := c.Slots(bg()); return e },
			func() error { _, e := c.Model(bg()); return e },
		} {
			err := f()
			if err == nil {
				t.Errorf("%s: want error", name)
				continue
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: key leaked: %v", name, err)
			}
		}
	}
	s401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer s401.Close()
	check("401", NewClient(s401.URL, secret, time.Second))
	s500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer s500.Close()
	check("500", NewClient(s500.URL, secret, time.Second))
	sbad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{not json" + secret)) }))
	defer sbad.Close()
	check("badjson", NewClient(sbad.URL, secret, time.Second))
	sslow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(200 * time.Millisecond) }))
	defer sslow.Close()
	check("timeout", NewClient(sslow.URL, secret, 30*time.Millisecond))
	sdown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := sdown.URL
	sdown.Close()
	check("refused", NewClient(url, secret, time.Second))
	check("badurl", NewClient("://"+secret, secret, time.Second))
}

func TestNeverCallsMetrics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "metrics") {
			t.Errorf("requested %s", r.URL.Path)
		}
		if r.URL.Path == "/slots" {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"m"}]}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "", time.Second)
	c.Slots(bg())
	c.Model(bg())
}
