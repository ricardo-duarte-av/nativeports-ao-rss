package main

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	xhtml "golang.org/x/net/html"
)

// Trimmed copies of the site's markup.
const listHTML = `<html><body>
<a href="/jogo.php?token=aaa" class="group bg-white">
  <div><div class="relative">
    <img src="/upload/logos/logo_f51c78a28f70325a_20261128_144504.jpg" alt="Game A" loading="lazy">
  </div>
  <h3 class="font-bold">Game A</h3>
  <p class="text-xs"><span data-cat="luta">Luta</span></p>
  <p class="text-[11px]" title="PSvita"><img src="/dist/console_logotipo/psvita.jpg" alt=""><span>PSvita</span></p>
  </div>
  <div><span class="text-gray-400"><i class="fa-solid fa-download mr-1"></i>375</span></div>
</a>
<a href="/jogo.php?token=bbb" class="group"><img src="/upload/logos/nostamp.png" alt="Game B"><h3>Game  B</h3></a>
<a href="/explorar.php?pagina=2">2</a>
</body></html>`

const detailHTML = `<html><body>
<section>
<div class="bg-white rounded-3xl border shadow-xl overflow-hidden">
  <span class="px-3"><span data-cat="luta">Luta</span></span>
  <span class="px-3"><i class="fa-brands fa-android"></i> <span data-i18n="plat_android">Android</span></span>
  <span class="px-3"><i class="fa-brands fa-windows"></i> <span data-i18n="plat_pc">PC</span></span>
  <span title="PSvita"><img src="/dist/console_logotipo/psvita.jpg" alt="PSvita"></span>
  <h1>Game A</h1>
  <a href="https://github.com/x/y" data-download-link data-id="1"><i></i> <span data-i18n="download_game_btn">Baixar Jogo</span></a>
  <a href="https://example.com/iso" data-download-link data-id="1"><span><span data-i18n="external_iso">Baixar ISO</span></span><span class="text-[11px] whitespace-nowrap">1.8 GB</span></a>
  <iframe src="https://www.youtube.com/embed/UUTQpARAOvk"></iframe>
  <p class="text-gray-700 whitespace-pre-line">First paragraph &amp; more.

Second paragraph.</p>
  <img src="/upload/screenshot/screen_0_x_20261127_173716.jpg">
  <img src="/upload/screenshot/screen_1_x_20261127_173717.jpg">
</div>
<h3>Similar</h3>
<a href="/jogo.php?token=zzz"><span data-i18n="plat_ios">iOS</span><img src="/dist/console_logotipo/ps2.jpg" alt="PS2"><h3>Other</h3></a>
</section></body></html>`

func mustParse(t *testing.T, s string) *xhtml.Node {
	t.Helper()
	doc, err := xhtml.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestParseCards(t *testing.T) {
	cards := ParseCards(mustParse(t, listHTML), "https://np.test")
	if len(cards) != 2 {
		t.Fatalf("got %d cards, want 2: %+v", len(cards), cards)
	}
	want := Card{Token: "aaa", Name: "Game A", Logo: "https://np.test/upload/logos/logo_f51c78a28f70325a_20261128_144504.jpg",
		Category: "Luta", Origin: "PSvita", Downloads: "375"}
	if cards[0] != want {
		t.Errorf("card 0 = %+v\nwant     %+v", cards[0], want)
	}
	if cards[1].Token != "bbb" || cards[1].Name != "Game B" {
		t.Errorf("card 1 = %+v", cards[1])
	}
}

func TestParseDetail(t *testing.T) {
	d := ParseDetail(mustParse(t, detailHTML), "https://np.test")
	if got := strings.Join(d.Platforms, ","); got != "Android,PC" {
		t.Errorf("platforms = %q (similar games must be ignored)", got)
	}
	if got := strings.Join(d.Origins, ","); got != "PSvita" {
		t.Errorf("origins = %q", got)
	}
	if len(d.Downloads) != 2 || d.Downloads[0].Label != "Baixar Jogo" || d.Downloads[1].Size != "1.8 GB" || d.Downloads[1].URL != "https://example.com/iso" {
		t.Errorf("downloads = %+v", d.Downloads)
	}
	if d.Video != "https://www.youtube.com/watch?v=UUTQpARAOvk" {
		t.Errorf("video = %q", d.Video)
	}
	if d.About != "First paragraph & more.\n\nSecond paragraph." {
		t.Errorf("about = %q", d.About)
	}
	if len(d.Screenshots) != 2 || d.Screenshots[0] != "https://np.test/upload/screenshot/screen_0_x_20261127_173716.jpg" {
		t.Errorf("screenshots = %v", d.Screenshots)
	}
	if d.GitHub != "https://github.com/x/y" {
		t.Errorf("github = %q", d.GitHub)
	}
}

func TestGitHubRepo(t *testing.T) {
	for _, tc := range []struct {
		d    Detail
		want string
	}{
		{Detail{Downloads: []Download{{URL: "https://github.com/DeZer04/sb3utage-indo/releases/tag/v1.0.5?fbclid=abc"}}}, "https://github.com/DeZer04/sb3utage-indo"},
		{Detail{Downloads: []Download{{URL: "https://www.mediafire.com/x"}}, About: "Fonte: https://github.com/a/b.git e mais"}, "https://github.com/a/b"},
		{Detail{Downloads: []Download{{URL: "https://shrinkme.click/x"}}, About: "nada"}, ""},
	} {
		if got := githubRepo(&tc.d); got != tc.want {
			t.Errorf("githubRepo(%+v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestUploadTime(t *testing.T) {
	loc, _ := time.LoadLocation("Africa/Luanda")
	got := UploadTime("https://np.test/upload/logos/logo_f51c78a28f70325a_20261128_144504.jpg", loc)
	if want := time.Date(2026, 11, 28, 13, 45, 4, 0, time.UTC); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !UploadTime("/upload/logos/nostamp.png", loc).IsZero() {
		t.Error("expected zero time without a stamp")
	}
}

func TestBuildAndRender(t *testing.T) {
	loc, _ := time.LoadLocation("Africa/Luanda")
	cfg := &Config{BaseURL: "https://np.test", MaxItems: 30, Timezone: loc}
	s := NewNativePortSource(cfg, nil)
	s.details["aaa"] = ParseDetail(mustParse(t, detailHTML), cfg.BaseURL)
	cards := ParseCards(mustParse(t, listHTML), cfg.BaseURL)
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)

	items := s.build(cards, now)
	if len(items) != 2 {
		t.Fatalf("got %d items", len(items))
	}
	a, b := items[0], items[1]
	if a.Title != "Game A (PSvita → Android, PC)" || a.GUID != "nativeport:aaa" || a.Link != "https://np.test/jogo.php?token=aaa" {
		t.Errorf("item a = %+v", a)
	}
	if a.Summary != "Luta · 1.8 GB · 375 downloads · https://github.com/x/y" {
		t.Errorf("summary = %q", a.Summary)
	}
	if !strings.Contains(a.Description, "<p>First paragraph &amp; more.</p><p>Second paragraph.</p>") {
		t.Errorf("description = %s", a.Description)
	}
	// No stamp and no game page: on the first snapshot it's dated a minute before the item above.
	if b.Title != "Game B" || !b.PubDate.Equal(a.PubDate.Add(-time.Minute)) {
		t.Errorf("item b = %+v", b)
	}
	// That date stays put on later refreshes.
	if again := s.build(cards, now.Add(time.Hour)); !again[1].PubDate.Equal(b.PubDate) {
		t.Errorf("first-seen date moved: %v", again[1].PubDate)
	}

	ch := Channel{Title: "T", Link: "https://np.test/", Desc: "D", Language: "pt", SelfURL: "https://rss.test/rss", TTL: 30 * time.Minute}
	for name, render := range map[string]func(Channel, []Item, time.Time) ([]byte, error){"rss": RenderRSS, "atom": RenderAtom} {
		out, err := render(ch, items, now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var v struct{}
		if err := xml.Unmarshal(out, &v); err != nil {
			t.Errorf("%s: not well-formed: %v", name, err)
		}
		if i, j := strings.Index(string(out), "Game A"), strings.Index(string(out), "Game B"); i < 0 || j < 0 || i > j {
			t.Errorf("%s: newest item should come first", name)
		}
	}
}
