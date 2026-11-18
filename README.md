# decompbuddy-rss

[decompbuddy.com/new](https://decompbuddy.com/new) lists newly added recomps, decomps and ports. This service checks that page on a schedule and serves an RSS feed of it.

For each recomp, the feed includes:

- the recomp name
- the original game and the system it ran on
- the supported operating systems
- the latest version
- what it adds (60 FPS, Widescreen, HD, Mods and so on)
- the project repo URL
- the cover image (as an `<enclosure>` and a `<media:thumbnail>`)

**Every HTTP path returns the feed.** `http://host:8080/`, `/feed.xml` and `/anything/at/all` all give the same response.

## Run

```sh
docker compose up -d
curl http://localhost:8080/
```

Or without Docker: `go run .`

## How it works

1. Every `POLL_INTERVAL`, the service fetches `/new` and reads the game cards.
2. It fetches a game's page only when the game is new, or when its cached details are older than `DETAIL_REFRESH`.
3. It saves its state to `$DATA_DIR/state.json`, so a restart keeps each item's first-seen date and doesn't fetch every page again.
4. On the first run, items are dated by the "Week Of …" heading they appear under. After that, a new item is dated by when the service first saw it.

## Configuration

| Variable            | Default                       | Meaning                                 |
|---------------------|-------------------------------|-----------------------------------------|
| `PORT`              | `8080`                        | HTTP port                               |
| `POLL_INTERVAL`     | `1h`                          | How often to check `/new`               |
| `DETAIL_REFRESH`    | `24h`                         | How often to re-read each game page     |
| `MAX_ITEMS`         | `500`                         | Maximum number of items in the feed     |
| `FETCH_CONCURRENCY` | `4`                           | Number of game pages fetched in parallel |
| `DATA_DIR`          | `./data` (`/data` in Docker)  | Where `state.json` is stored            |
| `SOURCE_URL`        | `https://decompbuddy.com/new` | The page to scrape                      |

## CI

On every push, `.github/workflows/docker.yml` runs the tests. It then builds a multi-arch image (amd64 and arm64) and pushes it to `ghcr.io/<owner>/decompbuddy-rss`, with these tags:

- `latest`, on the default branch only
- the branch name
- `sha-<commit>`
