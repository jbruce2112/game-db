import { type ReactNode, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";
import { CoverImage } from "../CoverImage";
import { TMDBCredit } from "../FilmList";
import { api, formatAdded, formatUSD, valueCents } from "../api";
import { useCoverArt } from "../coverArt";
import type { LibraryInfo } from "../libraries";
import { gameKey, regionNames, unifyPlatforms, versionLabel } from "../versions";
import type { Kind, LibraryItem, Region } from "../types";

export default function Library({ lib: info }: { lib: LibraryInfo }) {
  const isGames = info.kind === "game";
  const [q, setQ] = useState("");
  const [platform, setPlatform] = useState("");
  // In the address, so that Statistics can link to a region.
  const [params, setParams] = useSearchParams();
  const region = params.get("region") ?? "";
  const [sort, setSort] = useState(() => loadSort(info.kind));
  const [view, setView] = useState<"grid" | "list">("grid");
  const [coverArt] = useCoverArt();

  const lib = useQuery({
    queryKey: ["library", info.kind, sort],
    queryFn: () => api.library({ kind: info.kind, sort }),
    refetchInterval: (query) => {
      if (query.state.data?.covers_pending) return 4000;
      if (coverArt === "box" && query.state.data?.boxes_pending) return 10_000;
      if (query.state.data?.prices_pending) return 10_000;
      return false;
    },
  });

  const allItems = useMemo(() => unifyPlatforms(lib.data?.items ?? []), [lib.data]);
  const platformCounts = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of allItems) {
      map.set(item.platform, (map.get(item.platform) ?? 0) + 1);
    }
    return [...map.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  }, [allItems]);

  const regionCounts = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of allItems) map.set(regionOf(item), (map.get(regionOf(item)) ?? 0) + 1);
    return map;
  }, [allItems]);

  // Games on the shelf in more than one version, whose cards also show the region.
  const multiple = useMemo(() => {
    const seen = new Set<string>();
    const out = new Set<string>();
    for (const item of allItems) {
      const key = gameKey(item);
      if (seen.has(key)) out.add(key);
      seen.add(key);
    }
    return out;
  }, [allItems]);

  const items = useMemo(() => {
    const query = q.trim().toLowerCase();
    return allItems.filter((item) => {
      if (platform && item.platform !== platform) return false;
      if (region && regionOf(item) !== region) return false;
      if (query && !searchText(item).includes(query)) return false;
      return true;
    });
  }, [allItems, platform, region, q]);

  const shelfValue = useMemo(() => {
    let sum = 0;
    let n = 0;
    for (const item of items) {
      const cents = valueCents(item);
      if (cents != null) {
        sum += cents;
        n++;
      }
    }
    return n > 0 ? sum : null;
  }, [items]);

  const filtered = !!(q.trim() || platform || region);

  return (
    <div className="mx-auto max-w-7xl px-4 py-6 sm:px-6">
      <div className="flex flex-col gap-6 md:flex-row md:items-start">
        {allItems.length > 0 && (
          <PlatformList
            lib={info}
            total={allItems.length}
            platforms={platformCounts}
            selected={platform}
            onSelect={setPlatform}
          />
        )}

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-3">
            <h1 className="mr-auto text-lg font-semibold tracking-tight">
              {items.length} {items.length === 1 ? info.item : info.items}
              {shelfValue != null && <span className="ml-2 font-normal text-muted">{formatUSD(shelfValue)}</span>}
              {filtered && items.length > 0 && (
                <button
                  type="button"
                  onClick={() => api.exportCSV({ kind: info.kind, q, platform, region, sort })}
                  className="ml-3 text-sm font-normal text-accent hover:underline"
                >
                  Export these
                </button>
              )}
            </h1>
            <input
              type="search"
              aria-label="Search"
              placeholder={info.kind === "music" ? "Artist, album or song" : info.kind === "movie" ? "Title or director" : "Search titles"}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              className="field w-full sm:w-64"
            />
            {(regionCounts.size > 1 || region) && (
              <select
                aria-label="Region"
                value={region}
                onChange={(e) => setParams(e.target.value ? { region: e.target.value } : {}, { replace: true })}
                className="field"
              >
                <option value="">All regions</option>
                {[...Object.keys(regionNames), "unset"]
                  .filter((r) => regionCounts.has(r) || r === region)
                  .map((r) => (
                    <option key={r} value={r}>
                      {r === "unset" ? "No region" : regionNames[r as Region]} ({regionCounts.get(r) ?? 0})
                    </option>
                  ))}
              </select>
            )}
            <select
              aria-label="Sort"
              value={sort}
              onChange={(e) => {
                const next = e.target.value;
                setSort(next);
                saveSort(info.kind, next);
              }}
              className="field"
            >
              {info.kind === "music" && <option value="artist">By artist</option>}
              <option value="title">By title</option>
              <option value="added">Newest first</option>
            </select>
            <div className="flex gap-0.5 rounded-lg bg-panel p-1">
              <ViewButton name="Grid" active={view === "grid"} onClick={() => setView("grid")}>
                <path d="M2.5 2.5h4v4h-4zM9.5 2.5h4v4h-4zM2.5 9.5h4v4h-4zM9.5 9.5h4v4h-4z" />
              </ViewButton>
              <ViewButton name="List" active={view === "list"} onClick={() => setView("list")}>
                <path d="M2.5 4h11M2.5 8h11M2.5 12h11" />
              </ViewButton>
            </div>
          </div>

          {lib.isLoading && <p className="mt-10 text-muted">Loading…</p>}
          {lib.isError && <p className="mt-10 text-red-400">Could not load library.</p>}

          {!lib.isLoading && allItems.length === 0 && (
            <div className="mt-16 text-center text-muted">
              <p className="text-lg text-ink">Nothing on the shelf yet.</p>
              <p className="mt-1">{info.emptyHint}</p>
            </div>
          )}

          {!lib.isLoading && allItems.length > 0 && items.length === 0 && (
            <p className="mt-10 text-muted">No {info.items} match this filter.</p>
          )}

          {items.length > 0 && view === "grid" && (
            <ul className="mt-6 grid grid-cols-2 gap-x-4 gap-y-7 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
              {items.map((item) => (
                // Covers share a row, so that those of different heights stand on one line.
                <li key={item.id} className="row-span-2 grid grid-rows-subgrid gap-y-0">
                  <CoverCard item={item} version={versionLabel(item, multiple.has(gameKey(item)))} showDate={sort === "added"} />
                </li>
              ))}
            </ul>
          )}
          {items.length > 0 && view === "list" && (
            <ul className="mt-4 divide-y divide-line">
              {items.map((item) => (
                <li key={item.id}>
                  <Link
                    to={`/item/${item.id}`}
                    className="flex items-center gap-4 rounded-lg px-2 py-2 hover:bg-panel"
                  >
                    <CoverThumb item={item} />
                    <div className="min-w-0">
                      <div className="truncate font-medium">{item.title}</div>
                      <div className="text-sm text-muted">
                        {madeBy(item) ? `${madeBy(item)} · ` : ""}
                        {item.platform}
                        {versionLabel(item) ? ` · ${versionLabel(item)}` : ""}
                        {isGames && ` · ${item.completeness}`}
                        {formatAdded(item.created_at) ? ` · ${formatAdded(item.created_at)}` : ""}
                        {formatUSD(valueCents(item)) ? ` · ${formatUSD(valueCents(item))}` : ""}
                      </div>
                    </div>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>

      {isGames && (
        <p className="mt-12 text-center text-xs text-muted">
          Game data from IGDB.com. Box fronts from the LaunchBox Games Database and TheGamesDB.
          Asking prices from eBay when configured.
        </p>
      )}
      {info.kind === "movie" && <TMDBCredit className="mt-12 text-center" />}
      {info.kind === "music" && (
        <p className="mt-12 text-center text-xs text-muted">
          Album data from MusicBrainz. Covers from the Cover Art Archive.
        </p>
      )}
    </div>
  );
}

function ViewButton({ name, active, onClick, children }: { name: string; active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={name}
      aria-pressed={active}
      title={name}
      onClick={onClick}
      className={`rounded-md p-1.5 ${active ? "bg-line text-accent" : "text-muted hover:text-ink"}`}
    >
      <svg viewBox="0 0 16 16" aria-hidden className="size-4.5 fill-none stroke-current stroke-[1.5]" strokeLinecap="round" strokeLinejoin="round">
        {children}
      </svg>
    </button>
  );
}

/** Platforms or formats, most items first: a column beside the shelf, or a row to swipe on a phone. */
function PlatformList({
  lib,
  total,
  platforms,
  selected,
  onSelect,
}: {
  lib: LibraryInfo;
  total: number;
  platforms: [string, number][];
  selected: string;
  onSelect: (platform: string) => void;
}) {
  return (
    <nav
      aria-label={lib.formats}
      className="-mx-4 flex gap-2 overflow-x-auto px-4 [scrollbar-width:none] md:sticky md:top-20 md:mx-0 md:max-h-[calc(100vh-6rem)] md:w-48 md:shrink-0 md:flex-col md:gap-0.5 md:overflow-y-auto md:px-0"
    >
      {[["", total] as [string, number], ...platforms].map(([name, count]) => (
        <button
          key={name}
          type="button"
          onClick={() => onSelect(name)}
          aria-current={selected === name ? "true" : undefined}
          title={name || undefined}
          className={`flex shrink-0 items-center justify-between gap-2 rounded-lg px-3 py-1.5 text-left text-sm md:gap-3 ${
            selected === name ? "bg-line font-medium text-accent" : "bg-panel text-ink hover:bg-line md:bg-transparent md:hover:bg-panel"
          }`}
        >
          <span className="truncate">{name || `All ${lib.items}`}</span>
          <span className={`text-xs tabular-nums ${selected === name ? "text-accent" : "text-muted"}`}>{count}</span>
        </button>
      ))}
    </nav>
  );
}

/** "unset" for items without a region. */
function regionOf(item: LibraryItem): string {
  return item.region && item.region in regionNames ? item.region : "unset";
}

/** An album's artist, a movie's year, or how many films or seasons are in a box. */
function madeBy({ details: d }: LibraryItem): string {
  if (d?.artist) return d.artist;
  if (d?.films && d.films.length > 1) return `${d.films.length} ${d.films[0].season == null ? "films" : "seasons"}`;
  return (d?.released || d?.films?.[0]?.released || "").slice(0, 4);
}

/** What a search looks through: also artists, songs, labels, and catalog numbers, and the films in a box with their directors. */
function searchText({ title, edition, details: d }: LibraryItem): string {
  const songs = d?.discs?.flatMap((disc) => disc.tracks.flatMap((t) => [t.title, t.artist])) ?? [];
  const films = d?.films?.flatMap((f) => [f.title, f.director, f.creator]) ?? [];
  return [title, edition, d?.artist, d?.label, d?.catalog_number, d?.director, ...films, ...songs].filter(Boolean).join("\n").toLowerCase();
}

/** Albums are sorted by artist until another order is picked, so they have a setting of their own. */
const sortKey = (kind: Kind) => (kind === "music" ? "librarySort.music" : "librarySort");

function loadSort(kind: Kind): string {
  const orders = kind === "music" ? ["artist", "title", "added"] : ["title", "added"];
  try {
    const v = localStorage.getItem(sortKey(kind));
    if (v && orders.includes(v)) return v;
  } catch {
    /* ignore */
  }
  return orders[0];
}

function saveSort(kind: Kind, sort: string) {
  try {
    localStorage.setItem(sortKey(kind), sort);
  } catch {
    /* ignore */
  }
}

function CoverCard({ item, version, showDate }: { item: LibraryItem; version: string; showDate: boolean }) {
  const price = formatUSD(valueCents(item));
  return (
    <Link to={`/item/${item.id}`} className="group row-span-2 grid grid-rows-subgrid gap-y-0 rounded-lg">
      <div className="self-end transition duration-150 group-hover:-translate-y-0.5 group-hover:brightness-110">
        <CoverImage item={item} layout="grid" />
      </div>
      <div className="min-w-0 pt-2.5 text-xs leading-5 text-muted">
        <div className="truncate text-sm font-medium text-ink group-hover:text-accent">{item.title}</div>
        {madeBy(item) && <div className="truncate">{madeBy(item)}</div>}
        {version && (
          <div className="truncate" title={version}>
            {version}
          </div>
        )}
        <div className="flex justify-between gap-2">
          <span className="truncate">{item.platform}</span>
          {price && <span className="text-accent tabular-nums">{price}</span>}
        </div>
        {showDate && formatAdded(item.created_at) && <div className="truncate">{formatAdded(item.created_at)}</div>}
      </div>
    </Link>
  );
}

function CoverThumb({ item }: { item: LibraryItem }) {
  return <CoverImage item={item} layout="thumb" />;
}
