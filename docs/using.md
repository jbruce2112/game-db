# Using the library

- [Games, music and movies](#games-music-and-movies)
- [Adding games](#adding-games)
- [Adding albums](#adding-albums)
- [Adding movies and TV seasons](#adding-movies-and-tv-seasons)
- [Versions of a game](#versions-of-a-game)
- [Prices](#prices)
- [Tidying up](#tidying-up)

## Games, music and movies

The switcher at the top of the library changes between Games, Music and Movies. Each has its own shelf, statistics, and CSV export and import. CSV files are under Settings. On the iPhone, Search looks through all three libraries.

Settings also has the main color, and whether games show box fronts or posters. Each browser and phone keeps its own.

**Importing a CSV file replaces everything in the library it is for.** Export one first if you want to keep what is there.

Anything can also be typed in by hand. To add a picture later, open the item and choose Add a picture. To enter a price, choose Edit.

## Adding games

Search by title, or scan the barcode on the box:

- **iPhone:** the + button on the library, then Scan.
- **Web:** Add game, then Barcode. The camera works in Chromium-based browsers that support `BarcodeDetector`; otherwise type the digits.

The server finds the barcode in a product catalog (UPCitemdb, then Open Products Facts) and searches IGDB for the title. These catalogs often miss Japanese and other Asian releases, so add those by title. If nothing is found, you can still add the game by hand, and the barcode is kept with it.

UPCitemdb allows 100 free lookups a day, shared by games and movies.

## Adding albums

Under Music, choose Add album, then scan or type the barcode, or search by catalog number. Pick your pressing from the list to add it, and the field is ready for the next one. The track list and cover arrive a few seconds later.

For records without a barcode, start typing the artist or title and pick the album from the suggestions. Choosing Vinyl first leaves out the other formats.

## Adding movies and TV seasons

This needs a [free TMDB key](configuration.md#setting-up-movie-lookups).

Under Movies, choose Add movie, then scan or type the barcode, or type the title. TMDB doesn't know barcodes, so the server looks up what shops call the disc, takes the format and edition from that, and searches TMDB for the rest. Check the film before picking it.

For a box set or a TV show, tick the films or seasons in the box. "+ Box set", or the button beside a film on the iPhone, puts any films together.

The details and a picture arrive a few seconds later: the shop's picture of the case where there is a good one, else the poster. When the day's barcode lookups are used up, type the title; the barcode is still saved.

When you enter a movie by hand, films are suggested as you type the title. Entering the year puts films from then first, and picking one adds its details and poster.

## Versions of a game

Each copy has a region and an edition. A blank edition means the standard release. When adding or editing a game, pick one of the editions IGDB lists, or type any name, such as "Gold foil case". "Add another version" on a game's page starts a new copy with the title and platform filled in.

## Prices

Prices need [eBay keys](configuration.md#game-prices-ebay), and are for games only. "My price" on a game overrides the market price.

They come from current Buy It Now asking prices, not sold prices:

- Each is the lower quartile (a quarter of the way up from the cheapest), because the middle asking price runs well above what PriceCharting lists.
- A listing counts only when its title matches the game, platform, edition, and region of your copy. Lots, reproductions, graded, and broken copies are skipped.
- Listings that don't state a condition count as loose, and only when fewer than three say so themselves.
- Each seller counts once per condition, and outliers are dropped. With fewer than three listings left, it shows "not enough data".

To price a special edition or budget reprint, fill in Edition ("Collector's Edition", "Greatest Hits") or add the barcode.

## Tidying up

**Barcode fixes**, under Settings on the web, checks the barcodes of games you already have. Press Start, and the server looks up about 80 a day, leaving some of the free catalog's limit for scanning. It then suggests:

- editions and regions
- better titles for games saved under a shop's name for them
- one spelling for platforms that are spelled two ways

It also flags barcodes that seem to belong to another game. Nothing changes until you approve it.

**Missing regions** lists the games that have no region. It guesses one from the barcode's number where it can, and you can set the rest by hand, many at once. On the web it is under Settings. On the iPhone it is under Stats, in the Region section.
