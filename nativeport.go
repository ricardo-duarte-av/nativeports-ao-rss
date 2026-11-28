package main

import (
	"context"
	"fmt"
	"html"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	xhtml "golang.org/x/net/html"
)

// Card is one game as listed on /explorar.php (newest first, same order as the
// homepage's "Recentemente Publicados").
type Card struct {
	Token     string
	Name      string
	Logo      string // absolute URL
	Category  string // display name, e.g. "Luta"
	Origin    string // console the game comes from, e.g. "PSvita"
	Downloads string
}

// Detail is what only the game page (/jogo.php?token=...) has.
type Detail struct {
	About       string
	Platforms   []string // target OS, e.g. "Android"
	Origins     []string // source consoles
	Downloads   []Download
	Video       string // YouTube embed URL
	Screenshots []string
	GitHub      string // the port's repo (from the download links or the description), if any
}

type Download struct {
	Label, URL, Size string
}

const pageSize = 15 // games per /explorar.php page

type NativePortSource struct {
	cfg     *Config
	fetcher *Fetcher

	mu        sync.Mutex
	details   map[string]*Detail   // token -> game page data, fetched once
	firstSeen map[string]time.Time // fallback date when the logo has no timestamp
	started   bool
}

func NewNativePortSource(cfg *Config, f *Fetcher) *NativePortSource {
	return &NativePortSource{cfg: cfg, fetcher: f, details: map[string]*Detail{}, firstSeen: map[string]time.Time{}}
}

func (s *NativePortSource) Fetch(ctx context.Context) ([]Item, error) {
	var cards []Card
	seen := map[string]bool{}
	for page := 1; len(cards) < s.cfg.MaxItems; page++ {
		u := s.cfg.BaseURL + "/explorar.php"
		if page > 1 {
			u += "?pagina=" + strconv.Itoa(page)
		}
		doc, err := s.fetcher.HTML(ctx, u)
		if err != nil {
			return nil, err
		}
		added := 0
		for _, c := range ParseCards(doc, s.cfg.BaseURL) {
			if !seen[c.Token] {
				seen[c.Token] = true
				cards = append(cards, c)
				added++
			}
		}
		if added == 0 || page >= (s.cfg.MaxItems+pageSize-1)/pageSize+1 {
			break // last page, or the site ignored ?pagina
		}
	}
	if len(cards) == 0 {
		return nil, fmt.Errorf("explorar.php: no games found (page layout changed?)")
	}
	cards = limit(cards, s.cfg.MaxItems)

	s.fetchDetails(ctx, cards)
	return s.build(cards, time.Now()), nil
}

// fetchDetails loads the game page of every card not seen before, a few at a time.
func (s *NativePortSource) fetchDetails(ctx context.Context, cards []Card) {
	var todo []string
	s.mu.Lock()
	for _, c := range cards {
		if s.details[c.Token] == nil {
			todo = append(todo, c.Token)
		}
	}
	s.mu.Unlock()

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, tok := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(tok string) {
			defer wg.Done()
			defer func() { <-sem }()
			doc, err := s.fetcher.HTML(ctx, s.gameURL(tok))
			if err != nil {
				// Not fatal: the item goes out with the listing data, and the page is retried next time.
				log.Printf("game %s: %v", tok, err)
				return
			}
			d := ParseDetail(doc, s.cfg.BaseURL)
			s.mu.Lock()
			s.details[tok] = d
			s.mu.Unlock()
		}(tok)
	}
	wg.Wait()
}

func (s *NativePortSource) gameURL(token string) string {
	return s.cfg.BaseURL + "/jogo.php?token=" + url.QueryEscape(token)
}

func (s *NativePortSource) build(cards []Card, now time.Time) []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := !s.started
	s.started = true

	keep := map[string]bool{}
	items := make([]Item, 0, len(cards))
	prev := now.Add(time.Minute) // date of the item above, for ordering undated ones
	for _, c := range cards {
		keep[c.Token] = true
		pd := UploadTime(c.Logo, s.cfg.Timezone)
		if pd.IsZero() || pd.After(now) {
			// No usable timestamp: use when we first saw it. On the first snapshot
			// that's "a minute older than the item above", so the site's order survives.
			fs, ok := s.firstSeen[c.Token]
			if !ok {
				fs = now
				if first {
					fs = minTime(now, prev.Add(-time.Minute))
				}
				s.firstSeen[c.Token] = fs
			}
			if pd.IsZero() || fs.Before(pd) {
				pd = fs
			}
		}
		prev = pd
		items = append(items, s.item(c, s.details[c.Token], pd))
	}
	// Forget games that dropped off the list.
	for tok := range s.details {
		if !keep[tok] {
			delete(s.details, tok)
		}
	}
	for tok := range s.firstSeen {
		if !keep[tok] {
			delete(s.firstSeen, tok)
		}
	}
	return items
}

func (s *NativePortSource) item(c Card, d *Detail, pd time.Time) Item {
	if d == nil {
		d = &Detail{}
	}
	link := s.gameURL(c.Token)
	origins := d.Origins
	if len(origins) == 0 && c.Origin != "" {
		origins = []string{c.Origin}
	}
	from, to := strings.Join(origins, ", "), strings.Join(d.Platforms, ", ")

	title := c.Name
	switch {
	case from != "" && to != "":
		title += " (" + from + " → " + to + ")"
	case to != "":
		title += " (" + to + ")"
	case from != "":
		title += " (" + from + ")"
	}

	var b strings.Builder
	if len(d.Screenshots) > 0 {
		fmt.Fprintf(&b, `<p><img src="%s" alt="" style="max-width:100%%"></p>`, html.EscapeString(d.Screenshots[0]))
	} else if c.Logo != "" {
		fmt.Fprintf(&b, `<p><img src="%s" alt=""></p>`, html.EscapeString(c.Logo))
	}
	for _, para := range strings.Split(d.About, "\n") {
		if para = strings.TrimSpace(para); para != "" {
			fmt.Fprintf(&b, "<p>%s</p>", html.EscapeString(para))
		}
	}
	b.WriteString("<ul>")
	li(&b, "Original platform", from)
	li(&b, "Runs on", to)
	li(&b, "Category", c.Category)
	li(&b, "Downloads", c.Downloads)
	if d.GitHub != "" {
		fmt.Fprintf(&b, `<li><b>Source:</b> <a href="%s">%s</a></li>`, html.EscapeString(d.GitHub), html.EscapeString(strings.TrimPrefix(d.GitHub, "https://")))
	}
	for _, dl := range d.Downloads {
		label := dl.Label
		if dl.Size != "" {
			label += " (" + dl.Size + ")"
		}
		fmt.Fprintf(&b, `<li><b>%s:</b> <a href="%s">%s</a></li>`,
			html.EscapeString(label), html.EscapeString(dl.URL), html.EscapeString(hostOf(dl.URL)))
	}
	if d.Video != "" {
		fmt.Fprintf(&b, `<li><b>Video tutorial:</b> <a href="%s">%s</a></li>`, html.EscapeString(d.Video), html.EscapeString(d.Video))
	}
	b.WriteString("</ul>")
	for _, sc := range d.Screenshots[min(1, len(d.Screenshots)):] {
		fmt.Fprintf(&b, `<img src="%s" alt="" style="max-width:48%%"> `, html.EscapeString(sc))
	}
	fmt.Fprintf(&b, `<p><a href="%s">View on NativePort</a></p>`, html.EscapeString(link))

	var cats []string
	for _, v := range append(append([]string{c.Category}, d.Platforms...), origins...) {
		if v != "" && !contains(cats, v) {
			cats = append(cats, v)
		}
	}
	// One plain-text line for chat bots and the like: category · size · downloads · repo.
	var sum []string
	if c.Category != "" {
		sum = append(sum, c.Category)
	}
	for _, dl := range d.Downloads {
		if dl.Size != "" && !contains(sum, dl.Size) {
			sum = append(sum, dl.Size)
		}
	}
	if c.Downloads != "" {
		sum = append(sum, c.Downloads+" downloads")
	}
	if d.GitHub != "" {
		sum = append(sum, d.GitHub)
	}

	return Item{
		GUID:        "nativeport:" + c.Token,
		Title:       title,
		Link:        link,
		Summary:     strings.Join(sum, " · "),
		Description: b.String(),
		Image:       c.Logo,
		Categories:  cats,
		PubDate:     pd,
	}
}

// ---- parsing ----

var uploadStamp = regexp.MustCompile(`_(\d{8}_\d{6})\.[A-Za-z0-9]+$`)

// UploadTime reads the time the site stamps into upload file names
// (e.g. logo_5cf0aef0dab90f78_20261127_173716.jpg), in the site's local time.
func UploadTime(u string, loc *time.Location) time.Time {
	m := uploadStamp.FindStringSubmatch(u)
	if m == nil {
		return time.Time{}
	}
	t, err := time.ParseInLocation("20060102_150405", m[1], loc)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ParseCards extracts the game cards from an /explorar.php page, in order.
func ParseCards(doc *xhtml.Node, base string) []Card {
	var out []Card
	walk(doc, func(n *xhtml.Node) bool {
		if !isElem(n, "a") {
			return true
		}
		tok := tokenFromHref(attr(n, "href"))
		if tok == "" || find(n, func(m *xhtml.Node) bool { return isElem(m, "h3") }) == nil {
			return true
		}
		c := Card{Token: tok}
		if h3 := find(n, func(m *xhtml.Node) bool { return isElem(m, "h3") }); h3 != nil {
			c.Name = text(h3)
		}
		if img := find(n, func(m *xhtml.Node) bool {
			return isElem(m, "img") && strings.Contains(attr(m, "src"), "/upload/")
		}); img != nil {
			c.Logo = absURL(base, attr(img, "src"))
			if c.Name == "" {
				c.Name = attr(img, "alt")
			}
		}
		if cat := find(n, func(m *xhtml.Node) bool { return hasAttr(m, "data-cat") }); cat != nil {
			c.Category = text(cat)
		}
		if p := find(n, func(m *xhtml.Node) bool { return isElem(m, "p") && attr(m, "title") != "" }); p != nil {
			c.Origin = attr(p, "title")
		}
		if i := find(n, func(m *xhtml.Node) bool { return isElem(m, "i") && hasClass(m, "fa-download") }); i != nil && i.Parent != nil {
			c.Downloads = text(i.Parent)
		}
		if c.Name != "" {
			out = append(out, c)
		}
		return false
	})
	return out
}

// ParseDetail extracts the extra data from a game page.
func ParseDetail(doc *xhtml.Node, base string) *Detail {
	d := &Detail{}
	// The main card; everything after it ("similar games") is ignored.
	main := find(doc, func(n *xhtml.Node) bool {
		return isElem(n, "div") && hasClass(n, "rounded-3xl") && hasClass(n, "shadow-xl")
	})
	if main == nil {
		main = doc
	}
	if p := find(main, func(n *xhtml.Node) bool { return isElem(n, "p") && hasClass(n, "whitespace-pre-line") }); p != nil {
		d.About = strings.TrimSpace(rawText(p))
	}
	walk(main, func(n *xhtml.Node) bool {
		switch {
		case isElem(n, "span") && strings.HasPrefix(attr(n, "data-i18n"), "plat_") && attr(n, "data-i18n") != "plat_abbr":
			if t := text(n); t != "" && !contains(d.Platforms, t) {
				d.Platforms = append(d.Platforms, t)
			}
		case isElem(n, "img") && strings.Contains(attr(n, "src"), "/console_logotipo/"):
			if t := attr(n, "alt"); t != "" && !contains(d.Origins, t) {
				d.Origins = append(d.Origins, t)
			}
		case isElem(n, "img") && strings.Contains(attr(n, "src"), "/upload/screenshot/"):
			d.Screenshots = append(d.Screenshots, absURL(base, attr(n, "src")))
		case isElem(n, "iframe") && strings.Contains(attr(n, "src"), "youtube"):
			d.Video = strings.Replace(attr(n, "src"), "/embed/", "/watch?v=", 1)
		case isElem(n, "a") && hasAttr(n, "data-download-link"):
			dl := Download{URL: absURL(base, attr(n, "href"))}
			if lbl := find(n, func(m *xhtml.Node) bool { return hasAttr(m, "data-i18n") }); lbl != nil {
				dl.Label = text(lbl)
			}
			if sz := find(n, func(m *xhtml.Node) bool { return isElem(m, "span") && hasClass(m, "whitespace-nowrap") }); sz != nil {
				dl.Size = text(sz)
			}
			if dl.Label == "" {
				dl.Label = "Download"
			}
			if dl.URL != "" {
				d.Downloads = append(d.Downloads, dl)
			}
			return false
		}
		return true
	})
	d.GitHub = githubRepo(d)
	return d
}

var githubURL = regexp.MustCompile(`https?://(?:www\.)?github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)`)

// githubRepo finds the port's GitHub repo, preferring the download links over the
// description, and trims it to the repo root (no release path or tracking query).
func githubRepo(d *Detail) string {
	var texts []string
	for _, dl := range d.Downloads {
		texts = append(texts, dl.URL)
	}
	for _, t := range append(texts, d.About) {
		if m := githubURL.FindStringSubmatch(t); m != nil {
			return "https://github.com/" + m[1] + "/" + strings.TrimSuffix(m[2], ".git")
		}
	}
	return ""
}

func tokenFromHref(href string) string {
	u, err := url.Parse(href)
	if err != nil || !strings.HasSuffix(u.Path, "/jogo.php") {
		return ""
	}
	return u.Query().Get("token")
}

// ---- tiny DOM helpers ----

// walk visits n and its descendants depth-first; fn returns false to skip a node's children.
func walk(n *xhtml.Node, fn func(*xhtml.Node) bool) {
	if !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func find(n *xhtml.Node, pred func(*xhtml.Node) bool) *xhtml.Node {
	var found *xhtml.Node
	walk(n, func(m *xhtml.Node) bool {
		if found != nil {
			return false
		}
		if pred(m) {
			found = m
			return false
		}
		return true
	})
	return found
}

func isElem(n *xhtml.Node, tag string) bool { return n.Type == xhtml.ElementNode && n.Data == tag }

func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func hasClass(n *xhtml.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

// rawText is the node's text with line breaks kept.
func rawText(n *xhtml.Node) string {
	var b strings.Builder
	walk(n, func(m *xhtml.Node) bool {
		if m.Type == xhtml.TextNode {
			b.WriteString(m.Data)
		}
		return true
	})
	return b.String()
}

// text is the node's text with whitespace collapsed.
func text(n *xhtml.Node) string { return strings.Join(strings.Fields(rawText(n)), " ") }

// ---- small shared helpers ----

func li(b *strings.Builder, k, v string) {
	if v != "" {
		fmt.Fprintf(b, "<li><b>%s:</b> %s</li>", k, html.EscapeString(v))
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func limit[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return strings.TrimPrefix(p.Host, "www.")
	}
	return u
}

func absURL(base, u string) string {
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return base + u
}
