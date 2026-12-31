import type { Kind } from "./types";

/** What differs between the libraries: names, addresses, and what to suggest while typing. */
export type LibraryInfo = {
  kind: Kind;
  name: string;
  path: string;
  item: string;
  items: string;
  /** What the platform field means here. */
  format: string;
  formats: string;
  formatSuggestions: string[];
  editions: string[];
  emptyHint: string;
};

export const libraries: Record<Kind, LibraryInfo> = {
  game: {
    kind: "game",
    name: "Games",
    path: "/",
    item: "game",
    items: "games",
    format: "Platform",
    formats: "Platforms",
    formatSuggestions: [],
    editions: [
      "Collector's Edition",
      "Limited Edition",
      "Special Edition",
      "Deluxe Edition",
      "Game of the Year Edition",
      "Launch Edition",
      "Steelbook",
      "Foil cover",
      "Greatest Hits",
      "PlayStation Hits",
      "Platinum",
      "Platinum Hits",
      "Player's Choice",
      "Nintendo Selects",
    ],
    emptyHint: "Add a game from IGDB or enter one manually.",
  },
  music: {
    kind: "music",
    name: "Music",
    path: "/music",
    item: "album",
    items: "albums",
    format: "Format",
    formats: "Formats",
    formatSuggestions: ["CD", "Vinyl", "Cassette"],
    editions: ["Deluxe Edition", "Remastered", "Limited Edition", "Anniversary Edition", "Colored vinyl"],
    emptyHint: "Scan the barcode of a CD or record, or search for it.",
  },
  movie: {
    kind: "movie",
    name: "Movies",
    path: "/movies",
    item: "movie",
    items: "movies",
    format: "Format",
    formats: "Formats",
    formatSuggestions: ["4K Ultra HD", "Blu-ray", "DVD", "VHS"],
    editions: ["Steelbook", "Collector's Edition", "Limited Edition", "Director's Cut", "Criterion Collection"],
    emptyHint: "Scan the barcode of a DVD or Blu-ray, or search for it.",
  },
};

export const libraryList = Object.values(libraries);

/** The address of a page inside a library, such as "/music/add". */
export function pagePath(lib: LibraryInfo, page: string): string {
  return lib.path === "/" ? `/${page}` : `${lib.path}/${page}`;
}

export function capitalized(s: string): string {
  return s[0].toUpperCase() + s.slice(1);
}
