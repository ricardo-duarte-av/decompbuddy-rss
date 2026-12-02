package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Card is one entry of the /new listing.
type Card struct {
	URL     string
	Title   string
	Cover   string
	Console string
	Week    time.Time // start of the "Week Of ..." group the card is listed under
}

// Details is what we read from a game's own page.
type Details struct {
	RecompName  string     `json:"recomp_name"`
	GameName    string     `json:"game_name"`
	System      string     `json:"system"`
	OSes        string     `json:"oses"`
	Version     string     `json:"version"`
	Adds        string     `json:"adds"`
	RepoURL     string     `json:"repo_url"`
	Cover       string     `json:"cover"`
	ExtraFields []KeyValue `json:"extra_fields,omitempty"` // any other rows (Completeness, AI Use, ...)
	PageTitle   string     `json:"page_title"`
}

type KeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Scraper struct {
	client    *http.Client
	userAgent string
}

func NewScraper(userAgent string) *Scraper {
	return &Scraper{client: &http.Client{Timeout: 30 * time.Second}, userAgent: userAgent}
}

func (s *Scraper) get(ctx context.Context, u string) (*goquery.Document, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return goquery.NewDocumentFromReader(resp.Body)
}

// FetchNew downloads and parses the /new listing.
func (s *Scraper) FetchNew(ctx context.Context, pageURL string) ([]Card, error) {
	doc, err := s.get(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	return ParseNew(doc, pageURL)
}

var weekRe = regexp.MustCompile(`(?i)week of\s+([A-Za-z]{3,9}\.? \d{1,2}, \d{4})`)

func parseSiteDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(s, "."))
	for _, layout := range []string{"Jan 2, 2006", "January 2, 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func ParseNew(doc *goquery.Document, pageURL string) ([]Card, error) {
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}
	var cards []Card
	var week time.Time
	// Walk headings and card grids in document order so each card knows its week.
	doc.Find("main h2, main a.gcard").Each(func(_ int, sel *goquery.Selection) {
		if goquery.NodeName(sel) == "h2" {
			if m := weekRe.FindStringSubmatch(sel.Text()); m != nil {
				if t, ok := parseSiteDate(m[1]); ok {
					week = t
				}
			}
			return
		}
		href, ok := sel.Attr("href")
		if !ok || href == "" {
			return
		}
		ref, err := base.Parse(href)
		if err != nil {
			return
		}
		cover, _ := sel.Find("img").First().Attr("src")
		console, _ := sel.Attr("data-c")
		cards = append(cards, Card{
			URL:     ref.String(),
			Title:   clean(sel.Find("b").First().Text()),
			Cover:   cover,
			Console: console,
			Week:    week,
		})
	})
	if len(cards) == 0 {
		return nil, fmt.Errorf("no game cards found on %s (page layout changed?)", pageURL)
	}
	return cards, nil
}

// FetchDetails downloads and parses one game page.
func (s *Scraper) FetchDetails(ctx context.Context, pageURL string) (Details, error) {
	doc, err := s.get(ctx, pageURL)
	if err != nil {
		return Details{}, err
	}
	return ParseDetails(doc), nil
}

var trailingParen = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

func ParseDetails(doc *goquery.Document) Details {
	var d Details
	d.PageTitle = clean(doc.Find("main h1").First().Text())
	// "Ace Combat 6: Fires of Liberation (GracemeriaRecomp)" -> "Ace Combat 6: Fires of Liberation"
	d.GameName = trailingParen.ReplaceAllString(d.PageTitle, "")
	if d.GameName == "" {
		d.GameName = d.PageTitle
	}

	// The first <dl class="f"> holds the game facts; later ones are the safety report.
	dl := doc.Find("main .gpage dl.f").First()
	dl.Find("dt").Each(func(_ int, dt *goquery.Selection) {
		key := clean(dt.Text())
		val := clean(dt.NextFilteredUntil("dd", "dt").First().Text())
		switch strings.ToLower(key) {
		case "console":
			d.System = val
		case "project":
			d.RecompName = val
		case "runs on":
			d.OSes = val
		case "version":
			d.Version = val
		case "what it adds":
			d.Adds = val
		default:
			d.ExtraFields = append(d.ExtraFields, KeyValue{key, val})
		}
	})

	d.Cover, _ = doc.Find("main .gpage img").First().Attr("src")
	if d.Cover == "" {
		d.Cover, _ = doc.Find(`meta[property="og:image"]`).Attr("content")
	}

	d.RepoURL = findRepoURL(doc)
	return d
}

// findRepoURL picks the project's source link. Current pages show it as a
// "Source On GitHub" button (a.srclink) in the header; .plinks can then hold
// unrelated links such as a Discord invite, so it is only a last resort.
func findRepoURL(doc *goquery.Document) string {
	if href, ok := doc.Find("main a.srclink").First().Attr("href"); ok && strings.HasPrefix(href, "http") {
		return href
	}
	// The app install link: decompbuddy://add?repo=Owner%2FName
	if href, ok := doc.Find(`a[href^="decompbuddy://add"]`).First().Attr("href"); ok {
		if u, err := url.Parse(href); err == nil {
			if repo := u.Query().Get("repo"); repo != "" {
				return "https://github.com/" + repo
			}
		}
	}
	var first, gh string
	doc.Find("main .plinks a").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		href, ok := a.Attr("href")
		if !ok || !strings.HasPrefix(href, "http") {
			return true
		}
		if first == "" {
			first = href
		}
		if strings.Contains(href, "://github.com/") {
			gh = href
			return false
		}
		return true
	})
	if gh != "" {
		return gh
	}
	return first
}

func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
