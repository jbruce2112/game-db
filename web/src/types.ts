export type Completeness = "unknown" | "loose" | "cib" | "new";
export type Region = "us" | "eu" | "jp" | "au" | "other";

export type LibraryItem = {
  id: string;
  title: string;
  platform: string;
  igdb_platform_id: number | null;
  region: Region | null;
  completeness: Completeness;
  notes: string;
  igdb_game_id: number | null;
  cover_id: string | null;
  cover_url: string | null;
  box_cover_id: string | null;
  box_cover_url: string | null;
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
};

export type BarcodeSearch = {
  barcode: string;
  product_title: string;
  query: string;
  source: string;
  platform_hint?: string;
  platform?: string;
  lookup_error?: string;
  games: SearchGame[];
  owned: OwnedCopy[];
};
