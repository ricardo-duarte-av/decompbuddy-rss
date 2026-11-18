package main

import (
	"bytes"
	"encoding/xml"
	"html"
	"mime"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	MediaNS string   `xml:"xmlns:media,attr"`
	Channel channel  `xml:"channel"`
}

type channel struct {
	Title         string `xml:"title"`
	Link          string `xml:"link"`
	Description   string `xml:"description"`
	Language      string `xml:"language"`
	LastBuildDate string `xml:"lastBuildDate"`
	TTL           int    `xml:"ttl,omitempty"`
	Items         []item `xml:"item"`
}

type item struct {
	Title       string     `xml:"title"`
	Link        string     `xml:"link"`
	GUID        guid       `xml:"guid"`
	PubDate     string     `xml:"pubDate"`
	Categories  []string   `xml:"category"`
	Description cdata      `xml:"description"`
	Enclosure   *enclosure `xml:"enclosure,omitempty"`
	Thumbnail   *thumbnail `xml:"media:thumbnail,omitempty"`
}

type guid struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type cdata struct {
	Value string `xml:",cdata"`
}

type enclosure struct {
	URL    string `xml:"url,attr"`
	Length int    `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type thumbnail struct {
	URL string `xml:"url,attr"`
}

type FeedOptions struct {
	Title       string
	Link        string
	Description string
	MaxItems    int
	TTLMinutes  int
}

func BuildFeed(entries []Entry, opt FeedOptions, now time.Time) ([]byte, error) {
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].FirstSeen.Equal(entries[j].FirstSeen) {
			return entries[i].FirstSeen.After(entries[j].FirstSeen)
		}
		return entries[i].Title < entries[j].Title
	})
	if opt.MaxItems > 0 && len(entries) > opt.MaxItems {
		entries = entries[:opt.MaxItems]
	}

	ch := channel{
		Title:         opt.Title,
		Link:          opt.Link,
		Description:   opt.Description,
		Language:      "en-us",
		LastBuildDate: now.UTC().Format(time.RFC1123Z),
		TTL:           opt.TTLMinutes,
	}
	for _, e := range entries {
		ch.Items = append(ch.Items, toItem(e))
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	err := enc.Encode(rss{
		Version: "2.0",
		MediaNS: "http://search.yahoo.com/mrss/",
		Channel: ch,
	})
	return buf.Bytes(), err
}

func toItem(e Entry) item {
	d := Details{}
	if e.Details != nil {
		d = *e.Details
	}
	cover := firstNonEmpty(d.Cover, e.Cover)
	system := firstNonEmpty(d.System, e.Console)
	game := firstNonEmpty(d.GameName, e.Title)

	title := game
	if d.RecompName != "" {
		title = d.RecompName + " - " + game
	}
	if system != "" {
		title += " (" + system + ")"
	}

	var b strings.Builder
	if cover != "" {
		b.WriteString(`<p><img src="` + html.EscapeString(cover) + `" alt="` + html.EscapeString(game) + ` cover" style="max-width:256px"></p>`)
	}
	b.WriteString("<ul>")
	row := func(k, v string) {
		if v != "" {
			b.WriteString("<li><b>" + html.EscapeString(k) + ":</b> " + html.EscapeString(v) + "</li>")
		}
	}
	row("Recomp", d.RecompName)
	row("Original Game", game)
	row("Original System", system)
	row("Supported OSes", d.OSes)
	row("Latest Version", d.Version)
	if d.Adds != "" {
		b.WriteString("<li><b>What It Adds:</b><ul>")
		for _, a := range strings.Split(d.Adds, " · ") {
			b.WriteString("<li>" + html.EscapeString(strings.TrimSpace(a)) + "</li>")
		}
		b.WriteString("</ul></li>")
	}
	for _, kv := range d.ExtraFields {
		row(kv.Key, kv.Value)
	}
	if d.RepoURL != "" {
		u := html.EscapeString(d.RepoURL)
		b.WriteString(`<li><b>Project Repo:</b> <a href="` + u + `">` + u + `</a></li>`)
	}
	if cover != "" {
		u := html.EscapeString(cover)
		b.WriteString(`<li><b>Cover:</b> <a href="` + u + `">` + u + `</a></li>`)
	}
	b.WriteString("</ul>")
	b.WriteString(`<p><a href="` + html.EscapeString(e.URL) + `">View on Decomp Buddy</a></p>`)

	it := item{
		Title:       title,
		Link:        e.URL,
		GUID:        guid{IsPermaLink: true, Value: e.URL},
		PubDate:     e.FirstSeen.UTC().Format(time.RFC1123Z),
		Description: cdata{b.String()},
	}
	if system != "" {
		it.Categories = append(it.Categories, system)
	}
	for _, os := range strings.Split(d.OSes, " · ") {
		if os = strings.TrimSpace(os); os != "" {
			it.Categories = append(it.Categories, os)
		}
	}
	if cover != "" {
		it.Enclosure = &enclosure{URL: cover, Type: imageType(cover)}
		it.Thumbnail = &thumbnail{URL: cover}
	}
	return it
}

func imageType(u string) string {
	p := u
	if parsed, err := url.Parse(u); err == nil {
		p = parsed.Path
	}
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(p))); strings.HasPrefix(t, "image/") {
		return t
	}
	return "image/png"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
