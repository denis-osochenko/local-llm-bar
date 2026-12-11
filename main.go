package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/collector"
	"github.com/denis-osochenko/local-llm-bar/internal/demo"
	"github.com/denis-osochenko/local-llm-bar/internal/freeze"
	"github.com/denis-osochenko/local-llm-bar/internal/gpu"
	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/menubar"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
	"github.com/denis-osochenko/local-llm-bar/internal/server"
	"github.com/denis-osochenko/local-llm-bar/web"
)

// Test seams.
var (
	// openGPU builds the real GPU source (lazy, retries NVML).
	openGPU = func(index int) gpu.Source {
		return gpu.Retrying(func() (gpu.Source, error) { return gpu.OpenNVML(index) }, 10*time.Second, time.Now)
	}
	// onListen, if set, is called with the bound address once listening.
	onListen func(addr string)
)

type config struct {
	Listen       string
	LlamaURL     string
	KeyFile      string
	SlotsTimeout time.Duration
	GPU          int
	WarnTemp     int
	HotTemp      int
	History      time.Duration
	Demo         bool
}

func parseConfig(args []string) (config, error) { return parseConfigTo(args, io.Discard) }

// parseConfigTo writes flag errors and usage to out.
func parseConfigTo(args []string, out io.Writer) (config, error) {
	var c config
	fs := flag.NewFlagSet("local-llm-bar", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&c.Listen, "listen", ":8090", "address to listen on")
	fs.StringVar(&c.LlamaURL, "llama-url", "http://127.0.0.1:8080", "llama-server base URL")
	fs.StringVar(&c.KeyFile, "api-key-file", "", "file holding the llama-server API key (none = no auth header)")
	fs.DurationVar(&c.SlotsTimeout, "slots-timeout", time.Second, "timeout for llama-server requests")
	fs.IntVar(&c.GPU, "gpu", 0, "NVML GPU index")
	fs.IntVar(&c.WarnTemp, "warn-temp", 75, "GPU temperature (C) shown as warning")
	fs.IntVar(&c.HotTemp, "hot-temp", 83, "GPU temperature (C) shown as hot")
	fs.DurationVar(&c.History, "history", time.Hour, "history kept in memory (min 1m)")
	fs.BoolVar(&c.Demo, "demo", false, "synthetic data; no NVML, no llama-server")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if c.WarnTemp >= c.HotTemp {
		return config{}, fmt.Errorf("-warn-temp (%d) must be below -hot-temp (%d)", c.WarnTemp, c.HotTemp)
	}
	if c.History < time.Minute {
		return config{}, fmt.Errorf("-history must be at least 1m, got %s", c.History)
	}
	return c, nil
}

// readKey reads the API key file once. Errors name the path, never the key.
func readKey(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading API key file %s: %w", path, err)
	}
	k := strings.TrimSpace(string(b))
	if k == "" {
		return "", fmt.Errorf("API key file %s is empty", path)
	}
	return k, nil
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, err := parseConfigTo(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil // usage already printed
		}
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	var (
		g     gpu.Source
		l     llama.Source
		keyAt = "none"
	)
	if cfg.Demo {
		g, l = demo.NewGPU(time.Now), demo.NewLlama(time.Now)
	} else {
		key := ""
		if cfg.KeyFile != "" {
			if key, err = readKey(cfg.KeyFile); err != nil {
				return err
			}
			keyAt = cfg.KeyFile
		}
		g, l = openGPU(cfg.GPU), llama.NewClient(cfg.LlamaURL, key, cfg.SlotsTimeout)
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}

	his := history.New(int(cfg.History / time.Second))
	col := collector.New(collector.Config{
		SlotsEvery:  250 * time.Millisecond,
		SampleEvery: time.Second,
		ModelEvery:  30 * time.Second,
		FailAfter:   3,
	}, g, l, his, log)

	host, _ := os.Hostname()
	static, err := fs.Sub(web.Static, "static")
	if err != nil {
		return err
	}
	srv := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: server.New(server.Deps{
			History: his,
			Freezer: freeze.New(freeze.DefaultHold, time.Now),
			Menu:    menubar.Config{WarnTemp: cfg.WarnTemp, HotTemp: cfg.HotTemp},
			Info: func() sample.Info {
				return sample.Info{
					Hostname:       host,
					GPUName:        g.Name(),
					Model:          col.Model(),
					FanCount:       g.FanCount(),
					WarnTemp:       cfg.WarnTemp,
					HotTemp:        cfg.HotTemp,
					HistorySeconds: int(cfg.History / time.Second),
				}
			},
			Static: static,
		}),
	}

	llamaURL := cfg.LlamaURL
	if cfg.Demo {
		llamaURL = "demo"
	}
	log.Info("starting", "listen", ln.Addr().String(), "llama_url", llamaURL, "api_key_file", keyAt,
		"gpu", cfg.GPU, "history", cfg.History, "demo", cfg.Demo)
	if onListen != nil {
		onListen(ln.Addr().String())
	}

	ctx, stopCol := context.WithCancel(ctx)
	defer stopCol()
	colDone := make(chan struct{})
	go func() { col.Run(ctx); close(colDone) }()
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.Serve(ln) }()

	var result error
	select {
	case <-ctx.Done():
	case result = <-srvErr:
	}
	stopCol()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && result == nil {
		result = err
	}
	if errors.Is(result, http.ErrServerClosed) {
		result = nil
	}
	<-colDone
	return result
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		stop()
		os.Exit(1)
	}
}
