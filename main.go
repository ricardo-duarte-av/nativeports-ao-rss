package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the distroless image has no zoneinfo

	xhtml "golang.org/x/net/html"
)

// ---- upstream HTTP ----

type Fetcher struct {
	client *http.Client
	ua     string
}

func (f *Fetcher) HTML(ctx context.Context, u string) (*xhtml.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.ua)
	req.Header.Set("Accept", "text/html")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	doc, err := xhtml.Parse(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("GET %s: parse: %w", u, err)
	}
	return doc, nil
}

// ---- feed kept in RAM ----

type Source interface {
	Fetch(ctx context.Context) ([]Item, error)
}

type rendered struct {
	rss, atom []byte
	built     time.Time
}

type Feed struct {
	Channel Channel
	Src     Source

	mu      sync.RWMutex
	cur     *rendered
	lastErr error
}

func (f *Feed) refresh(ctx context.Context, publicURL string) {
	items, err := f.Src.Fetch(ctx)
	if err == nil {
		now := time.Now()
		r := &rendered{built: now}
		ch := f.Channel
		if publicURL != "" {
			ch.SelfURL = publicURL + "/rss"
		}
		if r.rss, err = RenderRSS(ch, items, now); err == nil {
			if publicURL != "" {
				ch.SelfURL = publicURL + "/atom"
			}
			if r.atom, err = RenderAtom(ch, items, now); err == nil {
				f.mu.Lock()
				f.cur, f.lastErr = r, nil
				f.mu.Unlock()
				log.Printf("refreshed, %d items", len(items))
				return
			}
		}
	}
	// Keep serving the last good copy.
	f.mu.Lock()
	f.lastErr = err
	f.mu.Unlock()
	log.Printf("refresh failed: %v", err)
}

func (f *Feed) ready() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.cur != nil
}

func (f *Feed) handler(atom bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.RLock()
		cur, lastErr := f.cur, f.lastErr
		f.mu.RUnlock()
		if cur == nil {
			msg := "feed not ready yet"
			if lastErr != nil {
				msg += ": " + lastErr.Error()
			}
			w.Header().Set("Retry-After", "60")
			http.Error(w, msg, http.StatusServiceUnavailable)
			return
		}
		body, ctype := cur.rss, "application/rss+xml; charset=utf-8"
		if atom {
			body, ctype = cur.atom, "application/atom+xml; charset=utf-8"
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "public, max-age=300")
		// Handles HEAD, If-Modified-Since and Range for us.
		http.ServeContent(w, r, "", cur.built, bytes.NewReader(body))
	}
}

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config.yaml")
	flag.Parse()

	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	log.Printf("listen=%s interval=%s max_items=%d base_url=%s timezone=%s", cfg.Listen, cfg.Interval, cfg.MaxItems, cfg.BaseURL, cfg.Timezone)

	fetcher := &Fetcher{client: &http.Client{Timeout: cfg.Timeout}, ua: cfg.UserAgent}
	feed := &Feed{
		Src: NewNativePortSource(cfg, fetcher),
		Channel: Channel{
			Title:    "NativePort — Recentemente Publicados",
			Link:     cfg.BaseURL + "/",
			Desc:     "Recently published native ports on NativePort",
			Language: "pt",
			TTL:      cfg.Interval,
		},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	mux.Handle("GET /rss", feed.handler(false))
	mux.Handle("GET /atom", feed.handler(true))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if !feed.ready() {
			http.Error(w, "feed not ready", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>NativePort RSS</title>`+
			`<link rel="alternate" type="application/rss+xml" title="NativePort (RSS)" href="/rss">`+
			`<link rel="alternate" type="application/atom+xml" title="NativePort (Atom)" href="/atom">`+
			`<h1>NativePort RSS</h1><ul><li><a href="/rss">/rss</a> (RSS 2.0)</li><li><a href="/atom">/atom</a> (Atom 1.0)</li></ul>`)
	})

	go func() {
		feed.refresh(ctx, cfg.PublicURL)
		t := time.NewTicker(cfg.Interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				feed.refresh(ctx, cfg.PublicURL)
			}
		}
	}()

	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("serving on http://%s (/rss, /atom)", cfg.Listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
