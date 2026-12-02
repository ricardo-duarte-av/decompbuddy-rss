package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
)

func loadDoc(t *testing.T, path string) *goquery.Document {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := goquery.NewDocumentFromReader(f)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestParseDetails(t *testing.T) {
	d := ParseDetails(loadDoc(t, "testdata/game.html"))
	want := map[string][2]string{
		"RecompName": {d.RecompName, "GracemeriaRecomp"},
		"GameName":   {d.GameName, "Ace Combat 6: Fires of Liberation"},
		"System":     {d.System, "Xbox 360"},
		"OSes":       {d.OSes, "Linux · Windows"},
		"Version":    {d.Version, "v1.0.0, Nov 18, 2026"},
		"RepoURL":    {d.RepoURL, "https://github.com/Dipshet/GracemeriaRecomp"},
		"Cover":      {d.Cover, "https://cdn2.steamgriddb.com/grid/dddf3c81432b66702eb9aa3404e99fc5.png"},
	}
	for k, v := range want {
		if v[0] != v[1] {
			t.Errorf("%s = %q, want %q", k, v[0], v[1])
		}
	}
	if !strings.HasPrefix(d.Adds, "60 FPS - “| High frame rates") || !strings.Contains(d.Adds, "Mods - “| Mod support") {
		t.Errorf("Adds = %q", d.Adds)
	}
}

func TestParseNew(t *testing.T) {
	cards, err := ParseNew(loadDoc(t, "testdata/new.html"), "https://decompbuddy.com/new")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) < 100 {
		t.Fatalf("got %d cards", len(cards))
	}
	c := cards[0]
	if c.URL != "https://decompbuddy.com/games/ace-combat-6-fires-of-liberation-gracemeriarecomp-xbox-360" ||
		c.Console != "Xbox 360" || !c.Week.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("first card = %+v", c)
	}
}

func TestBuildFeed(t *testing.T) {
	d := ParseDetails(loadDoc(t, "testdata/game.html"))
	body, err := BuildFeed([]Entry{{URL: "https://decompbuddy.com/games/x", FirstSeen: time.Now(), Details: &d}},
		FeedOptions{Title: "t", Link: "l"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"<title>GracemeriaRecomp - Ace Combat 6: Fires of Liberation (Xbox 360)</title>",
		`<enclosure url="https://cdn2.steamgriddb.com/grid/dddf3c81432b66702eb9aa3404e99fc5.png" length="0" type="image/png">`,
		"https://github.com/Dipshet/GracemeriaRecomp",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("feed missing %q", want)
		}
	}
}

// Newer layout: the source is a "Source On GitHub" button and .plinks holds a Discord invite.
func TestParseDetailsSrcLink(t *testing.T) {
	d := ParseDetails(loadDoc(t, "testdata/game_srclink.html"))
	if d.RepoURL != "https://github.com/jaenster/libd2" {
		t.Errorf("RepoURL = %q", d.RepoURL)
	}
	if d.RecompName != "libd2" || d.System != "PC (Windows)" {
		t.Errorf("details = %+v", d)
	}
}
