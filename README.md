# nativeports-ao-rss

RSS and Atom feeds for [NativePort](https://nativeport.com.ao)'s **Recentemente Publicados** (recently published) list. NativePort is an aggregator of native ports of console games, for Android, iOS and PC.

| Endpoint   | Feed                                |
|------------|-------------------------------------|
| `/rss`     | RSS 2.0                             |
| `/atom`    | Atom 1.0                            |
| `/healthz` | `200 ok` once the feed is loaded    |

Both feeds come from the same snapshot, which is kept in RAM. It's built at startup and rebuilt every `interval`. If a refresh fails, the last good copy keeps being served.

## Configuration (`config.yaml`)

```yaml
listen: "0.0.0.0:8080"     # IP:PORT to listen on
interval: "30m"            # upstream check interval (Go duration, min 1m)
user_agent: "nativeports-ao-rss/1.0 (+https://github.com/ricardo-duarte-av/nativeports-ao-rss)"
max_items: 30              # newest games in the feed (15 per site page, max 300)
# public_url: "https://rss.example.com"   # optional, for the feeds' self links
base_url: "https://nativeport.com.ao"
timezone: "Africa/Luanda"  # timezone the site stamps upload file names in
timeout: "60s"
```

## Run

```sh
docker compose up -d        # pulls ghcr.io/ricardo-duarte-av/nativeports-ao-rss, mounts ./config.yaml
# or
go run . -config config.yaml
```

The GitHub Actions workflow (`.github/workflows/docker.yml`) runs the tests, then builds a multi-arch (amd64/arm64) image and pushes it to GHCR for `main` and `v*` tags. For pull requests it only builds.

## Data source

The site has no API, so the service reads its HTML:

- **List**: `/explorar.php` (and `?pagina=2`, …) lists games newest first, in the same order as the homepage's "Recentemente Publicados", 15 per page. Each card gives the name, logo, category, original console and download count.
- **Game page**: `/jogo.php?token=…` is fetched once per new game. It gives the description, target platforms (Android/iOS/PC), download links and sizes, the video tutorial and screenshots. If a game page fails to load, the item still goes out with the list data, and the page is tried again on the next refresh.

Titles read like `J-Stars Victory Vs (PSvita → Android)`. The GUID is the site's game token, so it stays the same across restarts.

The site has no field for the port's source code, but about half the games link to a GitHub repo, usually as the main download and sometimes in the description. That repo is trimmed to its root (no release path or tracking query) and shown as **Source**.

Atom entries also get a one-line plain-text `<summary>`, such as `Luta · 1.8 GB · 384 downloads · https://github.com/PotatoRecomp/JSTARSVICTORYVSPLUS-PSVITA-ANDROID`. Chat bots can post that line, while feed readers show the full HTML `<content>`.

### maubot rss

Subscribe to `/atom` and set the template:

```
!rss template <feed-id> 🎮 **[$title]($link)**
$summary
```

### Dates

The site doesn't show a publish date. It does put the upload time in its image file names (`logo_…_20261127_173716.jpg`), in Angola time (UTC+1). That time is used as the item date. A game with no such stamp is dated when the service first sees it. On the first snapshot, it is dated a minute before the item above it, so the site's order holds.
