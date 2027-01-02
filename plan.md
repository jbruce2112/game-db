# Physical video game library (media-library, formerly game-db) — v1 plan

## Context

Build a self-hosted replacement for the core CLZ Games workflow: catalog a **physical** video game collection, browse it on the web, and manage it on iPhone even when the home server is unreachable. Data lives on hardware you control, not a paid cloud.

This is a greenfield repo. v1 is intentionally small. Barcode scan, pricing, wishlists, hardware, and custom fields come later.

## Locked decisions

| Topic | Choice |
|---|---|
| Who | One person, one library, multiple devices |
| Server | Optional. Source of truth **when present**. |
| Web | Server UI only — not a standalone PWA |
| iOS | Fully usable offline / with no server. Sync both ways when the server is reachable. |
| Add-game v1 | Search IGDB by title + platform, snapshot metadata onto the owned copy. Manual add as fallback. |
| iOS client | Native SwiftUI |
| Web client | TypeScript SPA (Vite + React), same origin as the API |
| Server | Go + SQLite, one Docker Compose service on a homelab/NAS |
| Auth | Single shared password. No user accounts in v1. |

## Architecture

```text
┌──────────────────────────────────┐
│  iOS (SwiftUI)                   │
│  local SQLite (GRDB)             │  ← library data; works with no server
│  Keychain: bearer token          │  ← login credential; see below
└────────────────┬─────────────────┘
                 │ HTTPS/HTTP when reachable
                 │ REST + /sync
                 │ Authorization: Bearer <token>
┌────────────────▼─────────────────┐         ┌─────────────┐
│  Media Library server (Go)       │────────▶│  IGDB API   │
│  SQLite + cover files            │ cache   │  (Twitch)   │
│  serves API + web dist           │         └─────────────┘
└────────────────▲─────────────────┘
                 │ same origin (cookie session)
┌────────────────┴─────────────────┐
│  Web (React + TS SPA)            │
└──────────────────────────────────┘
```

- **One container** publishes the API and the built SPA. Browser and iOS talk to the same REST API.
- **SQLite** is the database (WAL mode, one volume). A personal library of thousands of games does not need Postgres.
- **IGDB** is only contacted by the **server**. Covers and search results are cached locally so the library keeps working if IGDB is down.
- **Prices** are fetched by the **server** from eBay asking listings (free `EBAY_CLIENT_ID` / `EBAY_CLIENT_SECRET`) or optional PriceCharting. Quotes are cached and attached to library JSON as `value`; they are not part of LWW sync.
- **iOS without a server:** browse / edit / manually add. IGDB search appears once a server (with IGDB credentials) is configured. No Twitch keys in the app binary.

### What “Keychain token” means on iOS

The phone does **not** send the library password on every request, and it does **not** keep that password in the games database.

Flow:

1. In Settings you enter the server URL + the shared `APP_PASSWORD` once.
2. The app calls `POST /v1/auth/login`. The server checks the password and returns an **opaque bearer token** (a random string the server also stores). That token is the iOS equivalent of the web app’s session cookie.
3. The app writes the token into the **iOS Keychain** — Apple’s encrypted credential store for passwords, tokens, and certificates. It is not `UserDefaults`, not the GRDB/SQLite file, and not a plist in the sandbox. Other apps cannot read it; it survives app restarts.
4. Every later API/sync call sends `Authorization: Bearer <token>`. The password is discarded from memory after login and is **not** persisted.
5. Server URL (not a secret) can live in `UserDefaults`. “Forget server” deletes the Keychain item and the URL, and the app goes back to local-only mode.

Keychain attributes for v1: `kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly` so the token is available for background sync after first unlock, is **not** included in iCloud/iTunes backups, and does not roam to other devices. One token per install is enough.

If the server rejects the token (password rotated, token revoked), the app clears the Keychain item and prompts for the password again. Offline, the missing/expired token does not matter — GRDB is still the working copy; sync waits until login succeeds.

Remote access later should be Tailscale (or similar), not a forwarded port. v1 is LAN-first; HTTP on the LAN is acceptable.

## Data model

Separate **catalog cache** (IGDB) from **owned copies** (the library). After import, the owned copy is a snapshot the user can edit. IGDB going away must not blank the shelf.

### `library_items` (source of truth for the collection)

One row per physical copy. Duplicates allowed (two copies of the same title). A version of a game is its title, platform, region, and edition; there is no separate table of versions, so a release that no catalog knows can still be added.

| Column | Notes |
|---|---|
| `id` | UUID, **client-generated** so offline inserts don't collide |
| `title` | Editable snapshot |
| `platform` | Display name + `igdb_platform_id`. For music and movies it holds the format, such as `CD` or `Blu-ray` |
| `region` | `us` / `eu` / `jp` / `au` / `other` / null |
| `edition` | Nullable free text naming a release that isn't the standard one, such as `Collector's Edition` or `Gold foil case` |
| `completeness` | `unknown` / `loose` / `cib` / `new`. Games only; the others are saved as `unknown` |
| `notes` | Free text |
| `igdb_game_id` | Nullable, for later re-fetch — not unique. Points at the edition's own IGDB entry when it has one with a cover, else at the game |
| `cover_id` | Nullable, file on the server volume |
| `barcode` | Nullable UPC/EAN on this copy |
| `manual_price_cents` | Nullable price entered by hand; replaces the market price |
| `kind` | Which library the item is in: `game` / `music` / `movie`. Fixed when the item is added |
| `catalog` / `catalog_id` | Where an item other than a game was looked up, and its id there. Games use the `igdb_*` columns |
| `details` | JSON object of what only one kind has, such as tracks |
| `created_at` / `updated_at` | UTC RFC3339 |
| `deleted_at` | Tombstone; rows are hidden, not hard-deleted |
| `dirty` | Client-only: needs push |

v1 does **not** include location, purchase price/store/date, condition grade, genres on the row, or quantity>1 as a field (two copies = two rows).

### `igdb_games` / `igdb_platforms` / `covers`

Server-side cache. iOS does not need the full catalog cache; it stores cover images it has downloaded.

Shared SQL lives in `schema/schema.sql` and is the contract for Go (`sqlc`) and a matching GRDB schema on iOS.

### Box art

IGDB has one poster per game, so it can't show which release a copy is. Box fronts come from the LaunchBox Games Database, which lists scans per region. The server downloads its archive once a month and keeps an index of names and fronts in `launchbox.sqlite`.

- A copy with an edition only gets a front listed under that edition's name, never the standard one; without a match it shows the IGDB poster until art is picked or uploaded. Budget lines such as Greatest Hits are the exception: they are listed with the standard boxes and told apart by their colored strip, frame or seal, so a copy only gets one when its edition says so.
- The copy's region decides which front is used; without one, its barcode does. Fronts from another region are never used.
- The search order is: a LaunchBox scan, the shop pictures UPCitemdb lists for the barcode, LaunchBox's other pictures (mostly from shops, few of them checked), then TheGamesDB for US copies with exactly the same title (optional key), and then the IGDB poster.
- Every picture is checked before use (`artwork.CheckFront`): white margins are cut off, the shape has to fit the platform's boxes, and PS4, PS5, Switch, Switch 2 and Xbox One pictures need the platform's logo strip. That turns away posters, whole wraparound covers, and most photos taken at an angle.
- In box view the web app labels a poster that stands in for missing box art, and says whether the server is still looking (`box_art_waiting`).
- Copies without a good scan get their barcode looked up in the background, at the pace described under "Barcode fixes" and whether or not that page's lookups are on. `barcode_checks.images` keeps the picture links.
- Among several scans of one region, regular boxes come before budget ones and older uploads before newer ones. The archive's own order changes with every release, so it means nothing.
- `box_cover_matches` records how each copy got its art. Changing the title, edition, platform, region, or barcode searches again. Copies with no art are retried after 30 days.
- Art picked or uploaded by hand, on the web or iPhone, is stored as both `cover_id` and `box_cover_id`. Searches, sync, CSV import, and clearing the cache leave it alone.
- New art always gets a new cover id, because devices cache covers by id.

### Libraries

The apps are called Media Library and have a switcher for Games, Music and Movies. All share one table, sync, and backup.

- Each has its own shelf, format sidebar, search, statistics, and CSV export and import. Import replaces only the library on screen.
- Albums are looked up in a catalog (see "Albums"). Movies are looked up too (see "Movies"). IGDB, box art, eBay prices, price check, and barcode fixes are for games only.
- The check for copies already owned looks only within a library, so a soundtrack is never taken for its game.
- The iPhone app hides Music and Movies while its server doesn't know them, unless something is already in them.
- The main color is picked from a short list under Settings and kept per device (`web/src/accent.ts`). Every color has to work with dark text on it and as text on the dark background.
- What differs between libraries is in `web/src/libraries.ts` and `ios/GameDB/Models/MediaLibrary.swift`.

### Albums

An album is added by its barcode, its catalog number, or words from the artist and title. MusicBrainz lists the pressings that match, US ones first for a barcode, and picking one adds it.

- While the title or artist is typed, `/v1/suggest/albums` offers matching albums, those with the most pressings first. Picking one lists its pressings in the chosen format, for records without a barcode. The clients ask after a short pause and cancel when the text changes, and the server keeps answers for a day, because MusicBrainz allows one request a second.
- A pressing that isn't listed is entered by hand with the title and artist filled in. A barcode that MusicBrainz lacks is kept for the album that is then picked by name.
- `catalog` is `musicbrainz` and `catalog_id` is the pressing's release id there. `details` holds the artist, release dates, country, label, catalog number, what is in the package, and the discs with their tracks (`model.AlbumDetails`).
- The album is saved at once with what the search returned. The server then gets the tracks and the cover in the background, so many can be added in a row. The cover is the pressing's own from the Cover Art Archive, else the one for the album in general.
- What was typed by hand is never replaced: a lookup only fills in empty details, and a picked or uploaded cover stays.
- `catalog_lookups` records finished lookups. An album whose tracks or cover are missing there is asked for again after 30 days.
- MusicBrainz allows one request a second and is often busy, so requests share one queue and are repeated for up to 16 seconds. `MUSICBRAINZ_CONTACT` is the address it asks for.
- Its data is public domain (CC0), so it can be stored. Discogs isn't used: its API terms forbid showing anything more than six hours old, which a library that works offline can't follow. Its monthly downloads are a possible later source for pressings that MusicBrainz lacks.
- The iPhone looks albums up through the server, keeps `details` as JSON text so that fields it doesn't know survive an edit, and syncs again 6 and 26 seconds after adding one to get its tracks and cover. Without a server that has `album_search`, albums are typed in.
- Two pressings of an album count as different things to own. Without a pressing, albums are the same when title, artist, format, edition, and region are.

### Movies

A movie is added by the barcode of its disc or by title, from TMDB (free key, `TMDB_API_KEY`). TMDB lists films, not discs, so a barcode is first turned into the name shops give it (UPCitemdb), and `barcode.ParseDisc` takes the format, edition, year, and seasons out of that. The film search then tries the title and shorter forms of it until something fits.

- `catalog` is `tmdb` and `catalog_id` says what is in the box: `movie/603`, `movie/603,604,605` for a set, or `tv/1396/1,2` for seasons. A TMDB collection only helps to pick the films, because a box often has just some of them.
- `details.films` holds the films or seasons with date, length, director, and summary. The server fills it in the background, with `films_at`. `released`, `director`, and `disc_region` are typed by hand and never touched.
- The picture is the shop's one for the barcode when it has the shape of the case and is large enough, else the first film's poster. Any poster or shop picture can be picked instead.
- Films and posters are fetched again after 150 days. If that fails, the old ones stay and it is tried again later; a failed request never removes data. TMDB's terms are reported to limit stored data to six months, so the CSV export leaves films out.
- Typing searches as you go. A barcode is only looked up on request, because games, movies, and "Barcode fixes" share UPCitemdb's 100 lookups a day.
- "Enter by hand" offers the same films while the title is typed, and the search takes its year as `year` to put those films first. Picking a film links the copy to it and leaves the rest of the form as typed; a set or show goes on to the list of its films or seasons, with what was typed kept.
- With TMDB down or no key, a barcode still gives the name, format, and edition to add the movie by hand.
- Two copies are the same when they have the same `catalog_id`, format, edition, and region, so both films called Dune can be added.
- The iPhone looks movies up through the server like albums. Without a server that has `movie_search`, movies are typed in.

### Barcode fixes

The web page "Barcode fixes" compares games already in the library with what product catalogs call their barcodes.

- It suggests an edition or region only where that field is blank, and nothing changes until a suggestion is approved. A barcode that seems to belong to another title or console is flagged, never fixed automatically.
- It also suggests a title where the current one came from a shop's listing (a publisher in front, or the longer form of the IGDB game it was matched to), and one name for a platform that copies spell in different ways.
- New copies and changed platforms are saved under the library's name for that console, so "PS5" joins "PlayStation 5". Copies already saved keep theirs until approved, but the web sidebar groups names that differ only in capitals, spacing, or punctuation.
- The lookups for the whole library are off until started on that page. They run at 4 a minute and 80 a day, because UPCitemdb allows 6 and 100 without a key and scanning shares that. Go-UPC isn't used here or for scans, because its terms don't allow automated tools.
- `barcode_checks` keeps the answers, also when the cache is cleared. Codes no catalog lists are tried again after 90 days. `barcode_dismissals` keeps what was turned down.

### Missing regions

Games without a region can be filled in many at once, on the web page "Missing regions" and on the iPhone under Stats > Region.

- A region is guessed from the barcode's number, or on the web from a shop listing that is already saved. Nothing is looked up for it, and nothing changes until it is saved. The other games get one picked by hand, for a whole platform at a time if wanted.
- A region that is already set is never replaced. Regions of any kind can be listed with the library's region filter.
- Box art and prices already use the region that the barcode points to, so accepting that guess fetches neither again. Another region does, in the background.

## Sync protocol

Single-user, few devices, rare concurrent edits → **state-based last-write-wins**, not CRDTs.

1. Every record has a client-generated UUID and `updated_at`.
2. Deletes are tombstones (`deleted_at` set, `updated_at` bumped).
3. Clients keep a `cursor` (server monotonic `sync_seq`, integer).
4. `POST /v1/sync`:
   - Body: `{ cursor, changes: [LibraryItem...], kinds: ["game"] }` — local dirty rows (including tombstones), and the libraries the app can show.
   - The server sends back only those kinds. Without `kinds` it sends games, because an older app would show an album as a game.
   - `GET /v1/auth/me` lists the server's `kinds`. The app syncs only kinds that both know: an older server would save an album as a game. Albums added before the server is updated wait on the phone.
   - When that set grows, because the app or the server was updated, the app starts over from cursor 0, since earlier replies left those items out.
   - Server applies each change: insert if unknown; if known, **LWW on `updated_at`** (tie-break: larger UUID wins).
   - Server assigns/increments `sync_seq` on every accepted write.
   - Response: `{ cursor, changes: [...] }` — all rows with `sync_seq >` the request cursor, minus the ones the client just sent if unchanged.
5. Client upserts the returned rows, clears `dirty` on acknowledged ids, stores the new cursor.
   - A local row that the server neither lists nor sends as a tombstone is unknown to it (new server, restored backup), so the client uploads it if it is of a synced kind. Only a tombstone deletes a game on another device; CSV import writes tombstones for the games it leaves out, and never touches the other kinds.
   - `edition`, `manual_price_cents`, `catalog` and `details` missing from a row (not null) mean the app is too old to know them, so the server keeps its own.
   - A row edited while a sync is running keeps the edit and stays `dirty`.
   - A restore on the server (`gamedb restore`) dates every row that changed since the backup just after the version it replaces, and turns games added since into tombstones, so devices take the restored library instead of undoing it.
6. Covers are not in the sync payload. The server downloads missing covers from IGDB (`GET /v1/library/{id}/cover` on demand, plus a background backfill). iOS only GETs `/v1/covers/{id}` for its local cache.

**Known v1 limitation:** LWW is **record-level**. Editing notes on the phone and title on the web at the same time keeps one whole row. Fine for one person; field-level merge is a later upgrade.

**Clocks:** clients write UTC `updated_at` at edit time. Server rejects timestamps unreasonably in the future (e.g. > 5 minutes) and clamps them to now so a wrong phone clock cannot shadow every other device.

**iOS triggers:** app foreground, pull-to-refresh, after a local edit (debounced), and a simple background URLSession if it stays cheap. Failures stay queued via `dirty`.

**First pairing:** empty local DB + cursor 0 → full pull. **First use with no server:** local-only, cursor unset; pairing later is a full push of local rows then pull.

## Auth (v1)

Env on the server: `APP_PASSWORD`, `SESSION_SECRET`. Optional `IGDB_CLIENT_ID` / `IGDB_CLIENT_SECRET` (search disabled until set).

- **Web:** `POST /v1/auth/login` → httpOnly session cookie. SPA has a login screen.
- **iOS:** same login with server URL + password → opaque bearer token stored in the iOS Keychain (see architecture). Subsequent calls use `Authorization: Bearer …`. The password is not saved.
- Tokens are long-lived (personal LAN app). Logout / “forget server” deletes the server-side token row and the Keychain item.
- No signup, OAuth, or per-device management UI in v1. One password in Compose env / `.env`.

## HTTP API (sketch)

All JSON, prefix `/v1`. OpenAPI file at repo root is the contract (`openapi.yaml`). Go implements it; web and iOS are hand-written clients from that spec (no heavy codegen required in v1).

| Method | Path | Purpose |
|---|---|---|
| GET | `/health` | Liveness |
| POST | `/v1/auth/login` | Password → cookie or token |
| POST | `/v1/auth/logout` | |
| GET | `/v1/library` | List one library (`kind`, games when missing; filters: `platform`, `region`, `q`) |
| GET | `/v1/library/missing-regions` | Games without a region, with a guess |
| POST | `/v1/library/missing-regions` | Set the region of many games |
| GET | `/v1/library/{id}` | Detail |
| POST | `/v1/library` | Create |
| PATCH | `/v1/library/{id}` | Update |
| DELETE | `/v1/library/{id}` | Tombstone |
| POST | `/v1/sync` | Bidirectional sync |
| GET | `/v1/platforms` | Curated IGDB consoles/handhelds (+ PC) |
| GET | `/v1/search/games?q=&platform=` | Proxied IGDB search |
| GET | `/v1/games/{igdb_id}/versions?platform=` | Editions IGDB lists for a game, and the copies already owned |
| GET | `/v1/search/albums?q=&format=` | Pressings of an album by barcode, catalog number, or artist and title |
| GET | `/v1/search/movies?q=&year=` | Films, sets, and TV shows by a disc's barcode or by title; `year` is optional |
| GET | `/v1/movies/parts?id=` | The films of a set or the seasons of a show |
| GET | `/v1/search/barcode?q=` | UPC/EAN → product title + IGDB search |
| GET | `/v1/barcode-review` | Suggested fixes from barcodes, and lookup progress |
| PUT | `/v1/barcode-review` | Start or pause the background lookup |
| POST | `/v1/barcode-review/{id}` | Accept or dismiss suggestions for a copy |
| GET | `/v1/prices/check?title=&platform=&barcode=` | Loose / CIB / New quotes without adding a copy |
| GET | `/v1/covers/{id}` | Cached image bytes |
| GET | `/v1/library/{id}/cover` | Cached cover, or re-download from IGDB |
| GET | `/v1/library/{id}/box-cover` | Cached box front for the copy's region, or find one |
| GET | `/v1/library/{id}/artwork?q=` | Pictures to choose from for a copy |
| PUT | `/v1/library/{id}/artwork` | Use one of them, or an uploaded picture |
| DELETE | `/v1/library/{id}/artwork` | Go back to automatic art |

Web CRUD uses the resource routes. iOS prefers `/sync` after first load but may use GET for a one-shot refresh.

## v1 product surface

**Both clients**

- Cover grid + list, sort by title / date added
- Filter by platform; search the local library by title
- Game detail: cover, title, platform, region, completeness, notes, dates
- Edit those fields; delete (with confirm)
- Versions: pick an edition by cover or type one, and add another version from a game's page
- Add: search IGDB, scan/type a box barcode, or enter manually → pick platform → optional region/completeness → save
- Manual add when IGDB misses (or iOS has no server)
- Empty states and a visible sync/offline indicator on iOS
- Statistics: totals plus breakdowns by platform, region, and completeness (cover and barcode coverage)
- Asking prices from eBay (optional PriceCharting fallback); quotes are cached on the server
- Price check: scan or search a game and show Loose, CIB, and New without adding a copy

**Web-only**

- Login, served at the server origin
- Settings readout: IGDB configured yes/no (no full settings app in v1)
- Platform sidebar on the library: filter by console with per-platform counts

**iOS-only**

- Settings: server URL, password (login only, not stored), connection status, last sync time, “forget server” (drops the Keychain token)
- Local SQLite as the working copy at all times
- Platform sidebar: filter the library by console with per-platform counts

**Explicitly not v1** (backlog)
- Wishlist, multiple collections, hardware, amiibo
- Custom fields
- Back-of-box photos
- Bonjour/NAS discovery, push notifications
- Android, public App Store listing
- A great new app icon

CSV export/import, barcode scan, bulk add, IGDB cover backfill, the web + iOS platform sidebars, statistics, game editions, eBay asking prices (sorted by condition, edition, platform, and region, with outliers removed), and manual prices are implemented.

## Repo layout (monorepo)

```text
schema/schema.sql          # SQLite schema (source of truth)
openapi.yaml
docker-compose.yml
Dockerfile                 # multi-stage: web build → Go binary
.env.example
server/                    # Go module: api, sqlite, igdb, auth, sync
web/                       # Vite + React + TS + Tailwind
ios/                       # Xcode project, SwiftUI
```

Docker Compose: one `app` service, port `8080`, volume `./data` for SQLite + covers. Multi-stage image:

1. `npm ci && npm run build` in `web/`
2. `go build` with `go:embed` of `web/dist` (and/or copy into the image)
3. Distroless/debian-slim runtime. Prefer **pure-Go SQLite** (`modernc.org/sqlite`) so CGO is not required.

Go stack: `net/http` (Go 1.22+ mux), `sqlc`, `golang-migrate` (or goose), structured JSON logs. Web: Vite, React 19, React Router, TanStack Query, Tailwind. iOS: iOS 17+, SwiftUI, GRDB.swift, Keychain, URLSession.

## Implementation order

Each phase should be mergeable and demoable.

### Phase 0 — Skeleton

Compose, Dockerfile, `.env.example`, `schema/schema.sql`, `openapi.yaml`, README (run instructions, IGDB/Twitch key setup). Empty Go `GET /health`.

### Phase 1 — Library API

SQLite, migrations, password auth, CRUD + tombstones for `library_items`. Manual JSON create (no IGDB yet). Seed a couple of rows for demos.

### Phase 2 — IGDB proxy + covers

Platforms list, search, game detail fetch, download cover to `data/covers`. Rate-limit (≤4 req/s) and cache. `POST /v1/library` can accept `{ igdb_game_id, igdb_platform_id, region, completeness }` and snapshot title/cover.

### Phase 3 — Web app

Login, grid/list, filters, search, add-from-IGDB flow, detail/edit/delete. This is the first “it feels like CLZ” milestone: `docker compose up` → catalog a game in the browser.

### Phase 4 — Sync endpoint

`POST /v1/sync` + LWW + cursor. Go unit tests for: insert, update win/lose, tombstone, cursor pagination, clock clamp. This is the riskiest logic; test it **before** the iOS client exists.

### Phase 5 — iOS local app

SwiftUI shell, GRDB mirroring `library_items`, grid/list/detail/edit/manual add. Fully usable with no network.

### Phase 6 — iOS pairing + sync

Settings (URL + password), Keychain, sync service, cover download, online/offline banner, pull-to-refresh. Verify: add on phone offline → appear on web after reconnect; delete on web → disappear on phone; conflict fixture uses LWW.

## Verification

No browser-tooling is assumed for the Go/iOS work; use Compose + curl/HTTP and the iOS Simulator.

**Server / web**

- `docker compose up -d` serves the SPA at `:8080` and `/health` returns ok
- Wrong password is rejected; right password sets a session
- IGDB search returns covers; adding a game writes SQLite + a cover file on the volume
- Restart container: library still there (volume)
- CRUD + filter + local search in the web UI (Safari or Chrome), including empty and error states
- Sync tests as above, including two sequential “devices” simulated with curl

**iOS**

- Simulator: add/edit/delete with **server off** — data survives process kill
- Point at Compose on the LAN/host, login, full pull
- Offline mutation then reconnect: web shows the change
- Web mutation then iOS foreground: phone shows the change
- Delete both directions with tombstones (row does not resurrect on next sync)

**Cannot verify in this environment:** a physical iPhone, camera, or App Store / TestFlight. Running on a device needs a paid Apple Developer account and signing in Xcode.

## Prerequisites you will need

1. **Docker** on the NAS/homelab
2. **Twitch developer credentials** for IGDB (free): [IGDB API getting started](https://api-docs.igdb.com/#getting-started)
3. **Xcode** + (for a real iPhone) **Apple Developer** membership
4. LAN hostname or IP the phone can reach (`http://nas.local:8080` or similar)

## What “done” means for v1

You can `compose up` on the NAS, log into the web UI, search IGDB, and fill a shelf of physical games with covers. The iPhone app shows the same shelf, works on a plane, and converges automatically when you get home. Nothing else is required to call v1 shipped.
