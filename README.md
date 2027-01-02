# Media Library

A self-hosted catalog for the **games, music and movies** on your shelves. Scan a barcode to add something, browse it from any browser, and keep the whole library on your iPhone, even offline.

![The games library in a browser](docs/screenshots/web-games.jpg)

<p>
  <img src="docs/screenshots/iphone-games.jpg" width="24%" alt="Games on the iPhone">
  <img src="docs/screenshots/iphone-music.jpg" width="24%" alt="Music on the iPhone">
  <img src="docs/screenshots/iphone-movies.jpg" width="24%" alt="Movies on the iPhone">
  <img src="docs/screenshots/iphone-stats.jpg" width="24%" alt="Statistics on the iPhone">
</p>

<sub>A demo library: the titles are real, the prices and dates are made up. Cover art belongs to its publishers.</sub>

## What it does

- **Add things quickly.** Scan a barcode or search by title. Covers, track lists and film details fill themselves in.
- **Keep track of versions.** Each copy has its own region, edition, completeness and notes.
- **See what games are worth.** Estimates come from current eBay listings, or enter your own price.
- **Use it offline.** The iPhone app holds the full library and syncs when it can reach your server.
- **Own your data.** One small server with one SQLite database, daily backups, and CSV import and export.

## Get started

You need a computer with [Docker](https://docs.docker.com/get-started/get-docker/) that stays on, such as a home server or NAS.

1. Download the project and make a settings file:

   ```bash
   git clone https://github.com/jbruce2112/media-library.git
   cd media-library
   cp .env.example .env
   ```

2. Open `.env` and set `APP_PASSWORD`. This is the password you will sign in with.

3. Start it:

   ```bash
   docker compose pull
   docker compose up -d
   ```

4. Open http://localhost:8080 and sign in. From another device, use the server's IP address, such as `http://192.168.1.50:8080`.

<a id="setting-up-movie-lookups"></a>

### Turn on lookups

Music works right away. Games and movies can be typed in by hand, and with these free keys in `.env` the server looks them up for you:

| To get | Add to `.env` |
|---|---|
| Game search and covers | [IGDB keys](docs/configuration.md#game-search-igdb) |
| Movie and TV search | [A TMDB key](docs/configuration.md#setting-up-movie-lookups) |
| Game prices | [eBay keys](docs/configuration.md#game-prices-ebay) |

Run `docker compose up -d` again after changing `.env`.

### Get the iPhone app

The app isn't in the App Store, so you build it yourself with a Mac and Xcode. See [iPhone app](docs/iphone.md).

## Learn more

- [Using the library](docs/using.md): adding games, albums and movies, versions, prices, and tidying up
- [Configuration](docs/configuration.md): every setting, and how to get each key
- [Running the server](docs/server.md): updates, backups, and what to do when a device can't connect
- [iPhone app](docs/iphone.md): building, installing and syncing
- [Development](docs/development.md): running from source and the tests
- [Design notes](plan.md): how sync, sign-in and lookups work

## Credits

Game data comes from [IGDB](https://www.igdb.com/), box art from the [LaunchBox Games Database](https://gamesdb.launchbox-app.com/) and [TheGamesDB](https://thegamesdb.net/), albums from [MusicBrainz](https://musicbrainz.org/) and the [Cover Art Archive](https://coverartarchive.org/), and barcodes from [UPCitemdb](https://www.upcitemdb.com/) and [Open Products Facts](https://world.openproductsfacts.org/).

Movie data comes from [TMDB](https://www.themoviedb.org/). This product uses the TMDB API but is not endorsed or certified by TMDB.

## License

The code is available under the [MIT License](LICENSE).
