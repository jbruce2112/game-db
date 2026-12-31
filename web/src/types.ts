export type Completeness = "unknown" | "loose" | "cib" | "new";
export type Kind = "game" | "music" | "movie";
export type Region = "us" | "eu" | "jp" | "au" | "other";

export type LibraryItem = {
  id: string;
  /** Which library it is in. */
  kind: Kind;
  title: string;
  /** The format, such as "CD", for music and movies. */
  platform: string;
  igdb_platform_id: number | null;
  region: Region | null;
  /** Names the release when it isn't the standard one. */
  edition: string | null;
  completeness: Completeness;
  notes: string;
  igdb_game_id: number | null;
  cover_id: string | null;
  cover_url: string | null;
  box_cover_id: string | null;
  box_cover_url: string | null;
  /** The server is still looking for box art. */
  box_art_waiting?: boolean;
  barcode: string | null;
  /** Entered by hand; replaces the market price. */
  manual_price_cents: number | null;
  /** Its id in the catalog it was picked from, for music and movies. */
  catalog_id?: string | null;
  /** What only its kind has. */
  details?: (AlbumDetails & MovieDetails) | null;
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  sync_seq: number;
  value?: PriceValue | null;
};

export type AlbumDetails = {
  artist?: string;
  /** To sort under, such as "Bowie, David". */
  artist_sort?: string;
  /** A year, a month, or a day, such as "1977-02-04". */
  released?: string;
  first_released?: string;
  country?: string;
  label?: string;
  catalog_number?: string;
  /** What is in the package, such as `2 × 12" Vinyl`. */
  media?: string;
  /** Tells this pressing from others like it. */
  pressing?: string;
  discs?: { format?: string; title?: string; tracks: { number: string; title: string; seconds?: number; artist?: string }[] }[];
};

export type MovieDetails = {
  /** Typed by hand; what TMDB says is in films. */
  released?: string;
  director?: string;
  /** Where the disc plays, such as "1" or "B". */
  disc_region?: string;
  /** The films or TV seasons in the box. */
  films?: Film[];
};

export type Film = {
  id: number;
  title: string;
  released?: string;
  minutes?: number;
  director?: string;
  /** Set for a season of a show; 0 is the specials. */
  season?: number;
  episodes?: number;
  creator?: string;
  overview?: string;
};

/** A film, a set of films, or a TV show that a search found. */
export type MovieMatch = {
  /** "movie/603", "collection/2344" or "tv/1396". Only the first can be saved as it is. */
  id: string;
  kind: "movie" | "set" | "tv";
  title: string;
  released: string;
  overview: string;
  poster_url: string;
};

export type MovieSearch = {
  /** Set when the search was for a barcode, with what its shop listing says below. */
  barcode: string;
  product_title: string;
  title: string;
  format: string;
  edition: string;
  region: Region | "";
  seasons: number[];
  all_seasons: boolean;
  lookup_error?: string;
  matches: MovieMatch[];
  owned: OwnedCopy[];
};

/** A film of a set or a season of a show. */
export type MoviePart = {
  number: number;
  title: string;
  released: string;
  episodes?: number;
  poster_url: string;
};

export type MovieParts = {
  /** With the numbers of the parts, separated by commas, this makes the id to save. */
  prefix: string;
  title: string;
  parts: MoviePart[];
};

/** One pressing of an album in the catalog. */
export type AlbumRelease = {
  id: string;
  title: string;
  artist: string;
  artist_sort: string;
  date: string;
  country: string;
  label: string;
  catalog_number: string;
  barcode: string;
  /** The library's name for it, such as "Vinyl". */
  format: string;
  media: string;
  note: string;
  tracks: number;
  edition: string;
  region: Region | "";
  cover_url: string;
  album_cover_url: string;
};

/** An album in general, whatever its pressings. */
export type SuggestedAlbum = {
  id: string;
  title: string;
  artist: string;
  released: string;
  type: string;
  cover_url: string;
};

export type AlbumSearch = {
  /** Set when the search was for a barcode. */
  barcode: string;
  releases: AlbumRelease[];
  owned: OwnedCopy[];
};

export type Artwork = {
  options: {
    id: string;
    source: "launchbox" | "igdb" | "barcode" | "tmdb";
    title: string;
    region: string;
    preview_url: string;
  }[];
  /** Picked or uploaded by hand, so automatic searches leave it alone. */
  chosen: boolean;
  /** The server is still downloading its list of box art. */
  building: boolean;
};

export type PriceValue = {
  pc_id: string;
  product_name: string;
  console_name: string;
  url: string;
  source?: string;
  listings?: number;
  /** Missing when too few listings matched to give a price. */
  loose_cents?: number | null;
  cib_cents?: number | null;
  new_cents?: number | null;
};

export type PriceCheck = {
  title: string;
  platform: string;
  barcode?: string;
  status: "ok" | "insufficient" | "not_found";
  value: PriceValue | null;
};

export type Platform = {
  id: number;
  name: string;
  slug?: string | null;
  abbreviation?: string | null;
};

export type SearchGame = {
  igdb_id: number;
  name: string;
  summary: string;
  cover_url: string | null;
  first_release_date: string | null;
  platforms: Platform[];
};

export type OwnedCopy = {
  id: string;
  title: string;
  platform: string;
  region?: Region;
  edition?: string;
  artist?: string;
  catalog_id?: string;
};

export type GameVersion = {
  igdb_id: number;
  /** Empty for the standard release. */
  edition: string;
  cover_url: string | null;
};

export type GameVersions = {
  title: string;
  /** The edition that the requested IGDB id stands for. */
  selected: string;
  versions: GameVersion[];
  owned: OwnedCopy[];
};

export type BarcodeSearch = {
  barcode: string;
  product_title: string;
  query: string;
  source: string;
  platform_hint?: string;
  platform?: string;
  edition?: string;
  region?: Region;
  lookup_error?: string;
  games: SearchGame[];
  owned: OwnedCopy[];
};

export type BarcodeSuggestion = {
  kind: "title" | "platform" | "edition" | "region" | "mismatch";
  /** What to put in that field, or the product a mismatched barcode belongs to. */
  value: string;
  reason?: "listing" | "barcode" | "title" | "platform";
};

export type ReviewGame = Pick<LibraryItem, "id" | "title" | "platform" | "region" | "edition" | "barcode" | "cover_url">;

export type MissingRegion = {
  game: ReviewGame;
  /** Empty when nothing points to a region. */
  suggestion: Region | "";
  reason?: "listing" | "barcode";
};

export type BarcodeReview = {
  progress: {
    enabled: boolean;
    total: number;
    checked: number;
    wait_until: string | null;
    error?: string;
  };
  entries: { game: ReviewGame; product_title: string; suggestions: BarcodeSuggestion[] }[];
  no_barcode: ReviewGame[];
  not_found: ReviewGame[];
};
