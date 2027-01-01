# Configuration

Settings go in `.env`, next to `docker-compose.yml`. Only `APP_PASSWORD` is required. After a change, apply it with:

```bash
docker compose up -d
```

Keep your keys out of git. `.env` is ignored already.

## Game search (IGDB)

Without these, games are typed in by hand.

1. Follow [IGDB's guide](https://api-docs.igdb.com/#getting-started) to register an app with a free Twitch account.
2. Add its id and secret to `.env`:

   ```bash
   IGDB_CLIENT_ID=your-client-id
   IGDB_CLIENT_SECRET=your-client-secret
   ```

## Setting up movie lookups

1. Make a free account at [themoviedb.org](https://www.themoviedb.org/signup).
2. Open [Settings > API](https://www.themoviedb.org/settings/api) there and request a "Developer" key for personal use.
3. Add the key to `.env` on a line of its own. The short "API Key" and the long "API Read Access Token" both work.

   ```bash
   TMDB_API_KEY=your-key-here
   ```

Once it is applied, Add movie no longer says that a key is missing.

The server fetches each movie's details and poster from TMDB again after five months. If it can't, for example because TMDB is down or the key was removed, it keeps what it has and tries again later.

## Game prices (eBay)

1. Make a free account at [developer.ebay.com](https://developer.ebay.com) and create a Production keyset.
2. Add its App ID and Cert ID to `.env`:

   ```bash
   EBAY_CLIENT_ID=your-app-id
   EBAY_CLIENT_SECRET=your-cert-id
   ```

See [how prices are worked out](using.md#prices).

## Music and box art

Neither needs a key. MusicBrainz asks for a contact address with each album lookup, which you can set as `MUSICBRAINZ_CONTACT`.

Box fronts for each copy's region come from the LaunchBox Games Database. Where it has no good scan, the server uses the shop pictures UPCitemdb lists for the copy's barcode, and then TheGamesDB if you have added a [free key](https://thegamesdb.net/api.php).

## All settings

| Variable | Default | Purpose |
|---|---|---|
| `APP_PASSWORD` | (required) | The password for the web and iPhone apps |
| `HTTP_PORT` | `8080` | The port to open in a browser. Docker only |
| `COOKIE_SECURE` | `0` | Set to `1` when the site is served over HTTPS |
| `IGDB_CLIENT_ID`, `IGDB_CLIENT_SECRET` | | [Game search](#game-search-igdb) |
| `TMDB_API_KEY` | | [Movie lookups](#setting-up-movie-lookups) |
| `EBAY_CLIENT_ID`, `EBAY_CLIENT_SECRET` | | [Game prices](#game-prices-ebay) |
| `EBAY_MARKETPLACE` | `EBAY_US` | Which eBay site to take prices from |
| `PRICECHARTING_TOKEN` | | Paid PriceCharting token, used only when eBay isn't set up |
| `LAUNCHBOX_ENABLED` | `1` | Box fronts by region. Downloads about 110 MB once a month; `0` turns it off |
| `THEGAMESDB_API_KEY` | | Extra source of box fronts for US copies |
| `MUSICBRAINZ_CONTACT` | | Web or mail address sent with album lookups |
| `DATA_DIR` | `./data` | Where the database and covers are kept. Not used with Docker |
| `HTTP_ADDR` | `:8080` | The address to listen on. Not used with Docker |
