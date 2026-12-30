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
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  sync_seq: number;
  value?: PriceValue | null;
};

export type Artwork = {
  options: {
    id: string;
    source: "launchbox" | "igdb";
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
