// decompbuddy-rss scrapes https://decompbuddy.com/new for newly added recomps/ports
// and serves them as an RSS feed on every HTTP path.
package main

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Config struct {
	Addr          string
	SourceURL     string
	PollInterval  time.Duration
	DetailRefresh time.Duration
	Concurrency   int
	MaxItems      int
	DataFile      string
	UserAgent     string
}

func loadConfig() Config {
	return Config{
		Addr:          ":" + env("PORT", "8080"),
		SourceURL:     env("SOURCE_URL", "https://decompbuddy.com/new"),
		PollInterval:  envDuration("POLL_INTERVAL", time.Hour),
		DetailRefresh: envDuration("DETAIL_REFRESH", 24*time.Hour),
		Concurrency:   envInt("FETCH_CONCURRENCY", 4),
		MaxItems:      envInt("MAX_ITEMS", 500),
		DataFile:      filepath.Join(env("DATA_DIR", "./data"), "state.json"),
		UserAgent:     env("USER_AGENT", "decompbuddy-rss/1.0 (+https://github.com/ricardo-duarte-av/decompbuddy-rss)"),
	}
}

type feedSnapshot struct {
	body    []byte
	modTime time.Time
}

type App struct {
	cfg     Config
	scraper *Scraper
	store   *Store
	feed    atomic.Pointer[feedSnapshot]
}

func main() {
	cfg := loadConfig()
	store, err := LoadStore(cfg.DataFile)
	if err != nil {
		log.Fatalf("loading state %s: %v", cfg.DataFile, err)
	}
	app := &App{cfg: cfg, scraper: NewScraper(cfg.UserAgent), store: store}
	app.rebuildFeed() // serve whatever we have cached right away

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go app.pollLoop(ctx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           http.HandlerFunc(app.serveFeed),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	log.Printf("listening on %s, polling %s every %s", cfg.Addr, cfg.SourceURL, cfg.PollInterval)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// serveFeed answers every path and method with the RSS document.
func (a *App) serveFeed(w http.ResponseWriter, r *http.Request) {
	snap := a.feed.Load()
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeContent(w, r, "feed.xml", snap.modTime, bytes.NewReader(snap.body))
}

func (a *App) pollLoop(ctx context.Context) {
	t := time.NewTicker(a.cfg.PollInterval)
	defer t.Stop()
	for {
		if err := a.poll(ctx); err != nil && ctx.Err() == nil {
			log.Printf("poll failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) poll(ctx context.Context) error {
	start := time.Now()
	cards, err := a.scraper.FetchNew(ctx, a.cfg.SourceURL)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	a.store.mu.Lock()
	bootstrap := len(a.store.Entries) == 0
	var added int
	var toFetch []string
	for _, c := range cards {
		e, ok := a.store.Entries[c.URL]
		if !ok {
			first := now
			// On the very first run, date items by the week they were listed under
			// instead of flooding the feed with everything stamped "now".
			if bootstrap && !c.Week.IsZero() {
				first = c.Week.Add(12 * time.Hour)
			}
			e = &Entry{URL: c.URL, FirstSeen: first}
			a.store.Entries[c.URL] = e
			added++
		}
		e.Title, e.Cover, e.Console, e.LastSeen = c.Title, c.Cover, c.Console, now
		if e.Details == nil || now.Sub(e.FetchedAt) > a.cfg.DetailRefresh {
			toFetch = append(toFetch, c.URL)
		}
	}
	a.store.mu.Unlock()

	failed := a.fetchDetails(ctx, toFetch)
	a.prune()

	if err := a.store.Save(); err != nil {
		log.Printf("saving state: %v", err)
	}
	a.rebuildFeed()
	log.Printf("poll done in %s: %d listed, %d new, %d pages fetched (%d failed)",
		time.Since(start).Round(time.Millisecond), len(cards), added, len(toFetch)-failed, failed)
	return nil
}

func (a *App) fetchDetails(ctx context.Context, urls []string) (failed int) {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		jobs = make(chan string)
	)
	for i := 0; i < max(1, a.cfg.Concurrency); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range jobs {
				d, err := a.scraper.FetchDetails(ctx, u)
				if err != nil {
					log.Printf("details %s: %v", u, err)
					mu.Lock()
					failed++
					mu.Unlock()
					continue
				}
				a.store.mu.Lock()
				if e := a.store.Entries[u]; e != nil {
					e.Details, e.FetchedAt = &d, time.Now().UTC()
				}
				a.store.mu.Unlock()
			}
		}()
	}
	for _, u := range urls {
		select {
		case jobs <- u:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	return failed
}

// prune keeps the state file bounded: drop the oldest entries beyond 2x MaxItems.
func (a *App) prune() {
	limit := a.cfg.MaxItems * 2
	if a.cfg.MaxItems <= 0 {
		return
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if len(a.store.Entries) <= limit {
		return
	}
	type kv struct {
		url string
		t   time.Time
	}
	all := make([]kv, 0, len(a.store.Entries))
	for u, e := range a.store.Entries {
		all = append(all, kv{u, e.FirstSeen})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t.After(all[j].t) })
	for _, x := range all[limit:] {
		delete(a.store.Entries, x.url)
	}
}

func (a *App) rebuildFeed() {
	body, err := BuildFeed(a.store.Snapshot(), FeedOptions{
		Title:       "Decomp Buddy - New Recomps",
		Link:        a.cfg.SourceURL,
		Description: "New recomps, decomps and PC ports added to Decomp Buddy.",
		MaxItems:    a.cfg.MaxItems,
		TTLMinutes:  int(a.cfg.PollInterval.Minutes()),
	}, time.Now())
	if err != nil {
		log.Printf("building feed: %v", err)
		return
	}
	a.feed.Store(&feedSnapshot{body: body, modTime: time.Now().UTC().Truncate(time.Second)})
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("invalid %s=%q, using %d", k, v, def)
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if v := os.Getenv(k); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
		log.Printf("invalid %s=%q, using %s", k, v, def)
	}
	return def
}
