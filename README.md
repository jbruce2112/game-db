# Media Library

A self-hosted catalog for **physical** games, music and movies. A Go server is the source of truth and hosts the web UI. The iOS app works fully offline and syncs when the server is reachable.

Game metadata and poster art come from [IGDB](https://www.igdb.com/). Physical box fronts for each copy's region come from the [LaunchBox Games Database](https://gamesdb.launchbox-app.com/) (no key needed). Where that has no good scan, the server uses the shop pictures [UPCitemdb](https://www.upcitemdb.com/) lists for the copy's barcode, and [TheGamesDB](https://thegamesdb.net/) as an optional last source.

## Quick start (Docker)

```bash
cp .env.example .env
# set APP_PASSWORD
# set IGDB_CLIENT_ID and IGDB_CLIENT_SECRET (https://api-docs.igdb.com/#getting-started)
# optional: EBAY_CLIENT_ID + EBAY_CLIENT_SECRET for asking prices (https://developer.ebay.com)
# optional: THEGAMESDB_API_KEY for physical box fronts (https://thegamesdb.net/api.php)
# optional: TMDB_API_KEY to look up movies (see "Setting up movie lookups")
docker compose pull
docker compose up -d
```

Open http://localhost:8080 and sign in with `APP_PASSWORD`. To publish a different host port, set `HTTP_PORT` in `.env` (for example `HTTP_PORT=8078`) and recreate the container. Compose still uses port 8080 *inside* the container; `HTTP_ADDR` in `.env` is ignored by Compose.

### Updating

Every change to the server or web app on `main` is tested, built, and published to `ghcr.io/jbruce2112/media-library` for Intel/AMD and ARM. To update the server:

```bash
docker compose pull
docker compose up -d
```

The repo and image used to be called `game-db`. The same builds are still published under that name, so a server set up with it keeps updating.

`./data` and `.env` are kept. Run `git pull` too when `docker-compose.yml` or `.env.example` has changed. Each build is also tagged with its commit, such as `sha-e739c5c`; to go back to one, put that tag in place of `latest` in `docker-compose.yml`. To run your own changes, use `docker compose up --build`.

### Other machines on the LAN

This app is **not** on port 80. Other Docker apps on the same IP are often reverse-proxied at `http://192.168.1.50/` or HTTPS. Media Library is published as:

`http://192.168.1.50:8080` (or `http://192.168.1.50:8078` if `HTTP_PORT=8078`).

That host port is required. In the iOS app, the server address in Settings must be that full URL (no trailing path).

On the server, confirm the API answers locally first (use your `HTTP_PORT`):

```bash
curl -sS http://127.0.0.1:8080/health
# expect: {"status":"ok"}

ss -tlnp | grep -E '8080|8078'
# want: 0.0.0.0:<HTTP_PORT>  (not only 127.0.0.1)
```

If the port is only on `127.0.0.1`, Docker is publishing localhost-only (common with rootless Docker). The compose file binds `0.0.0.0:8080:8080`. Recreate:

```bash
docker compose down
docker compose up -d
```

If it still does not load from another device, open the port on the host firewall:

```bash
sudo ufw allow 8080/tcp
# or: sudo firewall-cmd --add-port=8080/tcp --permanent && sudo firewall-cmd --reload
```

mDNS names like `big-mama.local` often fail on iPhone; use the numeric IP.

Data (SQLite + covers) lives in `./data`. Create it first if you want:

```bash
mkdir -p data/covers
```

SQLite error 14 (`unable to open database file: out of memory`) almost always means the process cannot write that folder (permissions), not RAM. The Compose image writes as root so a normal `./data` bind mount works.

## Backups

The server backs up the library, its settings, and the covers in use once a day, into `./data/backups`. There is nothing to set up. The Statistics page shows when the last backup was made, or why it failed.

It keeps the newest backup from each of the last 7 days and 4 weeks that have one. A cover that doesn't change is stored once for all of them, so the folder takes about as much room as the covers plus a small file per backup. A backup is skipped if it would leave less than 512 MB free. The LaunchBox index isn't backed up, because the server downloads it again.

**These backups are on the same disk as the library.** To survive a lost disk, copy the folder to another machine now and then, for example from a nightly cron job there:

```bash
rsync -a --delete user@server:/path/to/media-library/data/backups/ ~/media-library-backups/
```

### Restoring one

Run these in the folder with `docker-compose.yml`. Backup names are dates and times in UTC.

```bash
docker compose run --rm app backups                     # list them
docker compose stop
docker compose run --rm app restore 2026-12-29-040512   # a name from the list
docker compose up -d
```

- The current library is saved first, as `before-restore-…`. Restore that name to undo. The last 3 of these are kept.
- The library goes back to that day on the server and, at its next sync, on the phone. Items added since then are removed, but edits the phone hasn't synced yet are kept.
- If the database is missing or damaged, the backup is put in its place and a damaged file is set aside. The phone then uploads the items it has that the backup doesn't.
- On a new machine, copy the backups into `./data/backups` and run the same commands. Then sign in again on each device, because sign-ins aren't kept in backups.

## Local development

You need Go 1.23+ and Node 20+.

```bash
# terminal 1 — API
cd server
cp .env.example .env   # edit APP_PASSWORD (and IGDB keys if you want search)
go run ./cmd/gamedb

# terminal 2 — Vite (proxies /v1 to :8080)
cd web
npm install
npm run dev
```

Web UI: http://localhost:5173

```bash
cd server && go test ./...
make test-stress           # concurrent CRUD, multi-device sync, CSV, barcodes
STRESS=1 make test-stress  # 10× volume
```

## Barcode

Scan a box UPC/EAN to add a game.

- **iOS:** the + button on the library, then Scan. The Simulator has no camera; type the digits.
- **Web:** Add game → Barcode. Camera works in Chromium-based browsers that support `BarcodeDetector`; otherwise type the code.

The server looks the code up in a product catalog (upcitemdb, then Open Products Facts), caches the result, then searches IGDB with a cleaned title. These catalogs often miss Japanese and other Asian releases, so add those by title. The barcode is stored on the copy and included in CSV export/import. There is no official IGDB barcode field, so a miss still lets you add the title by hand with the code attached.

**Albums** are looked up in [MusicBrainz](https://musicbrainz.org/), with covers from the [Cover Art Archive](https://coverartarchive.org/); neither needs a key. Under Music, choose Add album and scan or type the barcode, or search by catalog number. For records without a barcode, start typing the artist or title and pick the album from the suggestions; choosing Vinyl first leaves out the other formats. Pick your pressing from the list to add it, and the field is ready for the next one. The track list and cover arrive a few seconds later. MusicBrainz asks for a contact address with each lookup, which you can set as `MUSICBRAINZ_CONTACT` in `.env`.

**Movies and TV seasons** are looked up in [TMDB](https://www.themoviedb.org/), which needs a free key (see [Setting up movie lookups](#setting-up-movie-lookups)). Under Movies, choose Add movie and scan or type the barcode, or type the title. TMDB doesn't know barcodes, so the server looks up what shops call the disc, takes the format and edition from that, and searches TMDB for the rest. Check the film before picking it. For a box set or a TV show, tick the films or seasons in the box; "+ Box set", or the button beside a film on the iPhone, puts any films together. The details and a picture arrive a few seconds later: the shop's picture of the case where there is a good one, else the poster.

Movie barcodes share the free catalog's 100 lookups a day with games. When they are used up, type the title; the barcode is still saved.

**Barcode fixes** on the web library page does this for games you already have. Press Start and the server looks up about 80 barcodes a day (the free catalog's limit, with some left for scanning), then suggests editions and regions for you to approve and flags barcodes that seem to belong to another game. It also suggests a better title for games saved under a shop's name for them, and one spelling for platforms that are spelled two ways. Nothing changes until you approve it.

**Missing regions** lists the games that have no region. It guesses one from the barcode's number where it can, and you can set the rest by hand, many at once. On the web it is a button on the library page while any are missing; on the iPhone it is under Stats, in the Region section. Tapping a region in the statistics shows its games.

## Games, music and movies

The switcher at the top of the library changes between Games, Music and Movies. Each has its own shelf, statistics, and CSV export and import. On the iPhone, CSV files are under Settings, and Search looks through all three.

Albums and movies can also be typed in by hand: title, format (CD, Vinyl, Blu-ray…), edition, region, barcode, and notes. Matches are suggested while you type the title; for a movie, entering the year puts films from then first, and picking one adds its details and poster. Open one after adding it to upload a picture or enter a price (under Edit on the iPhone).

Update the server before the iPhone app. Until then the app hides Music and Movies.

## Setting up movie lookups

1. Make a free account at [themoviedb.org](https://www.themoviedb.org/signup).
2. Open [Settings > API](https://www.themoviedb.org/settings/api) there and request a "Developer" key for personal use.
3. In the folder with `docker-compose.yml` on the server, add the key to `.env` on a line of its own. The short "API Key" and the long "API Read Access Token" both work.

   ```bash
   TMDB_API_KEY=your-key-here
   ```

4. Apply it:

   ```bash
   docker compose pull && docker compose up -d
   ```

Add movie then no longer says that a key is missing. Keep the key out of git; `.env` is ignored already. For local development the key goes in `server/.env`.

The server fetches each movie's details and poster from TMDB again after five months. If it can't, for example because TMDB is down or the key was removed, it keeps what it has and tries again later.

This product uses the TMDB API but is not endorsed or certified by TMDB.

## Versions of a game

Each copy has a region and an edition; a blank edition means the standard release. When adding or editing a game, pick one of the editions IGDB lists (with its cover) or type any name, such as "Gold foil case". "Add another version" on a game's page starts a new copy with the title and platform filled in. A CSV `edition` column is read and written.

Update the server before the iOS app. An older server ignores the edition, and syncing with it clears the edition on the phone.

## iOS

Open `ios/GameDB.xcodeproj` in Xcode (iOS 17+). On Xcode 26, install the matching **iOS platform** from Settings → Components before the Simulator destination appears. Run on the Simulator for local-only use. To sync, set the server URL (e.g. `http://<lan-ip>:8080`) and the same password in Settings.

HTTP on the LAN is allowed (ATS `NSAllowsArbitraryLoads`) because v1 is LAN-first. Prefer Tailscale if you expose the server off-LAN.

A paid Apple Developer account is required to run on a physical iPhone.

The process still prefers real environment variables over the file. Docker Compose continues to use the repo-root `.env`.

## Environment

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `APP_PASSWORD` | yes | | Shared login password |
| `DATA_DIR` | no | `./data` | SQLite + cover files |
| `HTTP_ADDR` | no | `:8080` | Listen address |
| `COOKIE_SECURE` | no | `0` | Set `1` behind HTTPS |
| `IGDB_CLIENT_ID` | for search | | Twitch/IGDB client id |
| `IGDB_CLIENT_SECRET` | for search | | Twitch/IGDB secret |
| `EBAY_CLIENT_ID` | for values | | eBay App ID (free developer key) |
| `EBAY_CLIENT_SECRET` | for values | | eBay Cert ID |
| `EBAY_MARKETPLACE` | no | `EBAY_US` | eBay marketplace for asking prices |
| `PRICECHARTING_TOKEN` | optional | | Paid PriceCharting token (used if eBay is unset) |
| `LAUNCHBOX_ENABLED` | no | `1` | Box fronts by region. Downloads about 110 MB once a month and keeps a local index; `0` turns it off |
| `THEGAMESDB_API_KEY` | no | | Free TheGamesDB key, used for US copies that LaunchBox has no front for |
| `TMDB_API_KEY` | for movie lookups | | Free TMDB key. See [Setting up movie lookups](#setting-up-movie-lookups) |

### How eBay prices work

Prices come from current Buy It Now asking prices, not sold prices. Each is the lower quartile (a quarter of the way up from the cheapest), because the middle asking price runs well above PriceCharting. A listing counts only when its title matches the game, platform, edition, and region of your copy; lots, reproductions, graded, and broken copies are skipped. Listings that don't state a condition count as loose, and only when fewer than three say so themselves. Each seller counts once per condition. Outliers are dropped, and a condition with fewer than three remaining listings shows "not enough data".

To price a special edition or budget reprint, fill in Edition ("Collector's Edition", "Greatest Hits") or add the barcode. "My price" on a game overrides the market price.

## Layout

The Go module, the `gamedb` command, the Xcode project, the app's bundle ID, and the database files keep the old name. Changing the bundle ID or the database file names would cut the app and server off from their existing data.

See `plan.md` for the v1 design (sync, auth, data model, backlog).
