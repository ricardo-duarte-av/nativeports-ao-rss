package main

import (
	"bytes"
	"encoding/xml"
	"sort"
	"strings"
	"time"
)

// Item is one feed entry.
type Item struct {
	GUID        string
	Title       string
	Link        string
	Summary     string // one line of plain text (Atom <summary>)
	Description string // HTML
	Image       string
	Categories  []string
	PubDate     time.Time
}

// Channel describes the feed as a whole.
type Channel struct {
	Title, Link, Desc, Language string
	SelfURL                     string // where this feed is served from, if known
	TTL                         time.Duration
}

func sortedItems(items []Item) []Item {
	s := append([]Item(nil), items...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].PubDate.After(s[j].PubDate) })
	return s
}

func cdata(s string) string { return strings.ReplaceAll(s, "]]>", "]]&gt;") }

// ---- RSS 2.0 ----

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Media   string     `xml:"xmlns:media,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate"`
	TTL           int       `xml:"ttl"`
	AtomLink      *atomLink `xml:"atom:link,omitempty"`
	Items         []rssItem `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type xmlCDATA struct {
	Value string `xml:",cdata"`
}

type mediaThumb struct {
	URL string `xml:"url,attr"`
}

type rssItem struct {
	Title       string      `xml:"title"`
	Link        string      `xml:"link"`
	GUID        rssGUID     `xml:"guid"`
	PubDate     string      `xml:"pubDate"`
	Categories  []string    `xml:"category"`
	Description xmlCDATA    `xml:"description"`
	Thumbnail   *mediaThumb `xml:"media:thumbnail,omitempty"`
}

// RenderRSS builds an RSS 2.0 document, newest item first.
func RenderRSS(ch Channel, items []Item, built time.Time) ([]byte, error) {
	doc := rssDoc{
		Version: "2.0",
		Atom:    "http://www.w3.org/2005/Atom",
		Media:   "http://search.yahoo.com/mrss/",
		Channel: rssChannel{
			Title:         ch.Title,
			Link:          ch.Link,
			Description:   ch.Desc,
			Language:      ch.Language,
			LastBuildDate: built.UTC().Format(time.RFC1123Z),
			TTL:           int(ch.TTL.Minutes()),
		},
	}
	if ch.SelfURL != "" {
		doc.Channel.AtomLink = &atomLink{Href: ch.SelfURL, Rel: "self", Type: "application/rss+xml"}
	}
	for _, it := range sortedItems(items) {
		ri := rssItem{
			Title:       it.Title,
			Link:        it.Link,
			GUID:        rssGUID{IsPermaLink: "false", Value: it.GUID},
			PubDate:     it.PubDate.UTC().Format(time.RFC1123Z),
			Categories:  it.Categories,
			Description: xmlCDATA{Value: cdata(it.Description)},
		}
		if it.Image != "" {
			ri.Thumbnail = &mediaThumb{URL: it.Image}
		}
		doc.Channel.Items = append(doc.Channel.Items, ri)
	}
	return encodeXML(doc)
}

// ---- Atom 1.0 ----

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	NS      string      `xml:"xmlns,attr"`
	Media   string      `xml:"xmlns:media,attr"`
	Lang    string      `xml:"xml:lang,attr,omitempty"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Sub     string      `xml:"subtitle"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomPerson  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomPerson struct {
	Name string `xml:"name"`
}

type atomCategory struct {
	Term string `xml:"term,attr"`
}

type atomContent struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",cdata"`
}

type atomText struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type atomEntry struct {
	ID         string         `xml:"id"`
	Title      string         `xml:"title"`
	Link       atomLink       `xml:"link"`
	Published  string         `xml:"published"`
	Updated    string         `xml:"updated"`
	Categories []atomCategory `xml:"category"`
	Summary    *atomText      `xml:"summary,omitempty"`
	Content    atomContent    `xml:"content"`
	Thumbnail  *mediaThumb    `xml:"media:thumbnail,omitempty"`
}

// RenderAtom builds an Atom 1.0 document, newest entry first.
func RenderAtom(ch Channel, items []Item, built time.Time) ([]byte, error) {
	sorted := sortedItems(items)
	updated := built
	if len(sorted) > 0 {
		updated = sorted[0].PubDate
	}
	id := ch.SelfURL
	if id == "" {
		id = ch.Link
	}
	f := atomFeed{
		NS:      "http://www.w3.org/2005/Atom",
		Media:   "http://search.yahoo.com/mrss/",
		Lang:    ch.Language,
		ID:      id,
		Title:   ch.Title,
		Sub:     ch.Desc,
		Updated: updated.UTC().Format(time.RFC3339),
		Links:   []atomLink{{Href: ch.Link, Rel: "alternate", Type: "text/html"}},
		Author:  atomPerson{Name: ch.Title},
	}
	if ch.SelfURL != "" {
		f.Links = append(f.Links, atomLink{Href: ch.SelfURL, Rel: "self", Type: "application/atom+xml"})
	}
	for _, it := range sorted {
		ts := it.PubDate.UTC().Format(time.RFC3339)
		e := atomEntry{
			ID:        "urn:" + it.GUID,
			Title:     it.Title,
			Link:      atomLink{Href: it.Link, Rel: "alternate", Type: "text/html"},
			Published: ts,
			Updated:   ts,
			Content:   atomContent{Type: "html", Value: cdata(it.Description)},
		}
		if it.Summary != "" {
			e.Summary = &atomText{Type: "text", Value: it.Summary}
		}
		for _, c := range it.Categories {
			e.Categories = append(e.Categories, atomCategory{Term: c})
		}
		if it.Image != "" {
			e.Thumbnail = &mediaThumb{URL: it.Image}
		}
		f.Entries = append(f.Entries, e)
	}
	return encodeXML(f)
}

func encodeXML(v any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}
