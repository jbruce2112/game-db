import type { AlbumSearch, MovieParts, MovieSearch, SuggestedAlbum, Artwork, BarcodeReview, BarcodeSearch, BarcodeSuggestion, GameVersions, Kind, LibraryItem, MissingRegion, Platform, PriceCheck, SearchGame } from "./types";

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: "include",
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) {
    const err = new Error(data?.error || res.statusText);
    Object.assign(err, { status: res.status, owned: data?.owned });
    throw err;
  }
  return data as T;
}

export const api = {
  me: () =>
    req<{
      igdb_configured: boolean;
      pricecharting_configured?: boolean;
      ebay_configured?: boolean;
      prices_configured?: boolean;
      tgdb_configured?: boolean;
      box_art_configured?: boolean;
      tmdb_configured?: boolean;
    }>("/v1/auth/me"),
  login: (password: string) =>
    req<{ token: string }>("/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ password }),
    }),
  logout: () => req<void>("/v1/auth/logout", { method: "POST" }),
  library: (params: { kind: Kind; sort: string }) => {
    const s = new URLSearchParams(params).toString();
    return req<{ items: LibraryItem[]; covers_pending?: number; boxes_pending?: number; prices_pending?: number }>(`/v1/library?${s}`);
  },
  get: (id: string) => req<LibraryItem>(`/v1/library/${id}`),
  /** With check_owned, fails with `owned` when the library already has such a copy. */
  create: (body: Record<string, unknown>) =>
    req<LibraryItem>("/v1/library", { method: "POST", body: JSON.stringify(body) }),
  patch: (id: string, body: Record<string, unknown>) =>
    req<LibraryItem>(`/v1/library/${id}`, { method: "PATCH", body: JSON.stringify(body) }),
  remove: (id: string) =>
    req<LibraryItem>(`/v1/library/${id}`, { method: "DELETE" }),
  artwork: (id: string, q?: string) =>
    req<Artwork>(`/v1/library/${id}/artwork${q ? `?${new URLSearchParams({ q })}` : ""}`),
  chooseArtwork: (id: string, option: string) =>
    req<LibraryItem>(`/v1/library/${id}/artwork`, { method: "PUT", body: JSON.stringify({ option }) }),
  uploadArtwork: (id: string, picture: Blob) =>
    req<LibraryItem>(`/v1/library/${id}/artwork`, {
      method: "PUT",
      headers: { "Content-Type": "image/jpeg" },
      body: picture,
    }),
  resetArtwork: (id: string) => req<LibraryItem>(`/v1/library/${id}/artwork`, { method: "DELETE" }),
  platforms: () => req<{ platforms: Platform[] }>("/v1/platforms"),
  importCSV: async (kind: Kind, file: File) => {
    const res = await fetch(`/v1/library/import?kind=${kind}`, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "text/csv" },
      body: await file.text(),
    });
    const text = await res.text();
    const data = text ? JSON.parse(text) : null;
    if (!res.ok) {
      throw new Error(data?.error || "Import failed");
    }
    return data as { imported: number };
  },
  exportCSV: async (params: { kind: Kind; q?: string; platform?: string; region?: string; sort?: string }) => {
    const qs = new URLSearchParams({ kind: params.kind });
    if (params.q) qs.set("q", params.q);
    if (params.platform) qs.set("platform", params.platform);
    if (params.region) qs.set("region", params.region);
    if (params.sort) qs.set("sort", params.sort);
    const res = await fetch(`/v1/library.csv?${qs}`, { credentials: "include" });
    if (!res.ok) {
      throw new Error("Export failed");
    }
    const blob = await res.blob();
    const disp = res.headers.get("Content-Disposition") || "";
    const match = /filename="([^"]+)"/.exec(disp);
    const name = match?.[1] || "games.csv";
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
  },
  search: (q: string, platform?: number) => {
    const qs = new URLSearchParams({ q });
    if (platform) qs.set("platform", String(platform));
    return req<{ games: SearchGame[] }>(`/v1/search/games?${qs}`);
  },
  searchAlbums: (q: string, format: string) =>
    req<AlbumSearch>(`/v1/search/albums?${new URLSearchParams({ q, format })}`),
  /** The pressings of an album that suggestAlbums gave. */
  albumPressings: (album: string, format: string) =>
    req<AlbumSearch>(`/v1/search/albums?${new URLSearchParams({ album, format })}`),
  suggestAlbums: (q: string, signal: AbortSignal) =>
    req<{ albums: SuggestedAlbum[] }>(`/v1/suggest/albums?${new URLSearchParams({ q })}`, { signal }),
  /** Films, sets and shows by the barcode of a disc or by title. Those from about the year come first. */
  searchMovies: (q: string, signal?: AbortSignal, year = "") =>
    req<MovieSearch>(`/v1/search/movies?${new URLSearchParams(year ? { q, year } : { q })}`, { signal }),
  /** The films of a set or the seasons of a show that searchMovies gave. */
  movieParts: (id: string) => req<MovieParts>(`/v1/movies/parts?${new URLSearchParams({ id })}`),
  versions: (igdbId: number, platform?: number) =>
    req<GameVersions>(`/v1/games/${igdbId}/versions${platform ? `?platform=${platform}` : ""}`),
  searchBarcode: (q: string) =>
    req<BarcodeSearch>(`/v1/search/barcode?${new URLSearchParams({ q })}`),
  barcodeReview: () => req<BarcodeReview>("/v1/barcode-review"),
  setBarcodeChecks: (enabled: boolean) =>
    req<void>("/v1/barcode-review", { method: "PUT", body: JSON.stringify({ enabled }) }),
  decideBarcode: (id: string, body: { accept?: BarcodeSuggestion[]; dismiss?: BarcodeSuggestion[] }) =>
    req<void>(`/v1/barcode-review/${id}`, { method: "POST", body: JSON.stringify(body) }),
  missingRegions: () => req<{ games: MissingRegion[] }>("/v1/library/missing-regions"),
  /** Sets regions by item id. Games that have one by now are skipped. */
  fillRegions: (regions: Record<string, string>) =>
    req<{ updated: number; skipped: number }>("/v1/library/missing-regions", {
      method: "POST",
      body: JSON.stringify({ regions }),
    }),
  checkPrice: (params: { title?: string; platform?: string; barcode?: string; edition?: string }) => {
    const qs = new URLSearchParams();
    if (params.title) qs.set("title", params.title);
    if (params.platform) qs.set("platform", params.platform);
    if (params.barcode) qs.set("barcode", params.barcode);
    if (params.edition) qs.set("edition", params.edition);
    return req<PriceCheck>(`/v1/prices/check?${qs}`);
  },
  backups: () => req<{ last_at: string | null; error: string }>("/v1/backups"),
  clearCache: () =>
    req<{ prices: number; covers: number; barcodes: number; games: number }>("/v1/cache/clear", {
      method: "POST",
    }),
};

/**
 * The platform of a game that a barcode's listing names. "nintendo switch 2" has to
 * pick Nintendo Switch 2 over Nintendo Switch, so the closest name wins.
 */
export function hintedPlatform(platforms: Platform[], hint?: string): Platform | undefined {
  const h = hint?.toLowerCase();
  if (!h) return undefined;
  const name = (p: Platform) => p.name.toLowerCase();
  return (
    platforms.find((p) => name(p) === h) ??
    platforms.find((p) => name(p).includes(h)) ??
    platforms.filter((p) => h.includes(name(p))).sort((a, b) => b.name.length - a.name.length)[0]
  );
}

export type CoverArt = "poster" | "box";

export function coverSrc(
  item: {
    id: string;
    cover_url?: string | null;
    box_cover_url?: string | null;
    igdb_game_id?: number | null;
  },
  art: CoverArt = "poster",
) {
  if (art === "box" && item.box_cover_url) return item.box_cover_url;
  if (item.cover_url) return item.cover_url;
  if (item.igdb_game_id) return `/v1/library/${item.id}/cover`;
  return null;
}

/** CLZ added dates are stored as UTC midnight; show that calendar day. */
export function formatAdded(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString("en-US", {
    timeZone: "UTC",
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

export function formatUSD(cents: number | null | undefined): string | null {
  if (cents == null || Number.isNaN(cents)) return null;
  return (cents / 100).toLocaleString("en-US", { style: "currency", currency: "USD" });
}

/** "24.99" or "$1,200" to cents. Blank is null; anything else unreadable is undefined. */
export function parseUSD(text: string): number | null | undefined {
  const s = text.trim().replace(/^\$/, "").replace(/,/g, "");
  if (!s) return null;
  if (!/^(\d+\.?\d{0,2}|\.\d{1,2})$/.test(s)) return undefined;
  const cents = Math.round(Number(s) * 100);
  return cents <= 100_000_000 ? cents : undefined;
}

/**
 * The price for this copy: entered by hand, else the market price for its
 * condition. Another condition's price is never substituted.
 */
export function valueCents(item: {
  completeness?: string;
  manual_price_cents?: number | null;
  value?: { loose_cents?: number | null; cib_cents?: number | null; new_cents?: number | null } | null;
}): number | null {
  if (item.manual_price_cents != null) return item.manual_price_cents;
  const v = item.value;
  if (!v) return null;
  switch (item.completeness) {
    case "loose":
      return v.loose_cents ?? null;
    case "cib":
      return v.cib_cents ?? null;
    case "new":
      return v.new_cents ?? null;
    default:
      return v.cib_cents ?? v.loose_cents ?? v.new_cents ?? null;
  }
}
