import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, NavLink, useNavigate, useSearchParams } from "react-router-dom";
import { CoverImage } from "../CoverImage";
import { TMDBCredit } from "../FilmList";
import { api, formatAdded, formatUSD, valueCents } from "../api";
import { useCoverArt } from "../coverArt";
import { type LibraryInfo, libraryList, pagePath } from "../libraries";
import { gameKey, regionNames, unifyPlatforms, versionLabel } from "../versions";
import type { Kind, LibraryItem, Region } from "../types";

export default function Library({
  lib: info,
  igdb,
  boxArt = false,
}: {
  lib: LibraryInfo;
  igdb: boolean;
  boxArt?: boolean;
}) {
  const isGames = info.kind === "game";
  const [q, setQ] = useState("");
  const [platform, setPlatform] = useState("");
  // In the address, so that Statistics can link to a region.
  const [params, setParams] = useSearchParams();
  const region = params.get("region") ?? "";
  const [sort, setSort] = useState(() => loadSort(info.kind));
  const [view, setView] = useState<"grid" | "list">("grid");
  const [coverArt, setCoverArt] = useCoverArt();
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState("");
  const nav = useNavigate();
  const qc = useQueryClient();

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
    return [...map.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [allItems]);

  const regionCounts = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of allItems) map.set(regionOf(item), (map.get(regionOf(item)) ?? 0) + 1);
    return map;
  }, [allItems]);
  const unset = regionCounts.get("unset") ?? 0;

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

  async function logout() {
    await api.logout();
    await qc.invalidateQueries({ queryKey: ["me"] });
    nav("/login");
  }

  return (
    <div className="mx-auto max-w-7xl px-4 py-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Media Library</h1>
          <LibrarySwitcher />
          <p className="mt-3 text-sm text-[#9aa3b2]">
            {items.length} {items.length === 1 ? info.item : info.items}
            {platform ? ` · ${platform}` : ""}
            {shelfValue != null ? ` · ${formatUSD(shelfValue)}` : ""}
            {isGames && !igdb && " · IGDB not configured"}
            {isGames && coverArt === "box" && !boxArt && " · box art is turned off on the server"}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link
            to={pagePath(info, "stats")}
            className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2]"
          >
            Stats
          </Link>
          {isGames && (
            <>
              <Link
                to="/price-check"
                className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2]"
              >
                Price check
              </Link>
              <Link
                to="/barcode-review"
                className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2]"
              >
                Barcode fixes
              </Link>
              {unset > 0 && (
                <Link
                  to="/missing-regions"
                  className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2]"
                >
                  Missing regions ({unset})
                </Link>
              )}
            </>
          )}
          <button
            onClick={() => api.exportCSV({ kind: info.kind, q, platform, region, sort })}
            disabled={items.length === 0}
            className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2] disabled:opacity-40"
          >
            Export CSV
          </button>
          <label className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2] disabled:opacity-40 cursor-pointer">
            {importing ? "Importing…" : "Import CSV"}
            <input
              type="file"
              accept=".csv,text/csv"
              className="hidden"
              disabled={importing}
              onChange={async (e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file) return;
                if (
                  !confirm(
                    `Import replaces all your ${info.items} with this CSV. Your other libraries stay as they are. This cannot be undone. Continue?`,
                  )
                ) {
                  return;
                }
                setImportError("");
                setImporting(true);
                try {
                  await api.importCSV(info.kind, file);
                  await qc.invalidateQueries({ queryKey: ["library"] });
                } catch (err) {
                  setImportError(err instanceof Error ? err.message : "Import failed");
                } finally {
                  setImporting(false);
                }
              }}
            />
          </label>
          <Link
            to={pagePath(info, "add")}
            className="rounded-lg bg-[#e2b14a] px-3 py-2 text-sm font-medium text-[#111]"
          >
            Add {info.item}
          </Link>
          <button
            onClick={logout}
            className="rounded-lg border border-[#2a2e38] px-3 py-2 text-sm text-[#9aa3b2]"
          >
            Sign out
          </button>
        </div>
      </header>

      <div className="mt-6 flex flex-col gap-6 md:flex-row md:items-start">
        {allItems.length > 0 && (
          <PlatformSidebar
            lib={info}
            total={allItems.length}
            platforms={platformCounts}
            selected={platform}
            onSelect={setPlatform}
          />
        )}

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap gap-3">
            <input
              placeholder={info.kind === "music" ? "Search albums, artists and songs" : info.kind === "movie" ? "Search titles and directors" : "Search titles"}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              className="min-w-48 flex-1 rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm outline-none focus:border-[#e2b14a]"
            />
            <select
              value={sort}
              onChange={(e) => {
                const next = e.target.value;
                setSort(next);
                saveSort(info.kind, next);
              }}
              className="rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm"
            >
              {info.kind === "music" && <option value="artist">Artist</option>}
              <option value="title">Title</option>
              <option value="added">Date added</option>
            </select>
            {(regionCounts.size > 1 || region) && (
              <select
                aria-label="Region"
                value={region}
                onChange={(e) => setParams(e.target.value ? { region: e.target.value } : {}, { replace: true })}
                className="rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm"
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
            <div className="flex overflow-hidden rounded-lg border border-[#2a2e38] text-sm">
              <button
                type="button"
                className={`px-3 py-2 ${view === "grid" ? "bg-[#16181f] text-[#e2b14a]" : "text-[#9aa3b2]"}`}
                onClick={() => setView("grid")}
              >
                Grid
              </button>
              <button
                type="button"
                className={`px-3 py-2 ${view === "list" ? "bg-[#16181f] text-[#e2b14a]" : "text-[#9aa3b2]"}`}
                onClick={() => setView("list")}
              >
                List
              </button>
            </div>
            {isGames && (
              <div className="flex overflow-hidden rounded-lg border border-[#2a2e38] text-sm">
                <button
                  type="button"
                  className={`px-3 py-2 ${coverArt === "poster" ? "bg-[#16181f] text-[#e2b14a]" : "text-[#9aa3b2]"}`}
                  onClick={() => setCoverArt("poster")}
                >
                  Posters
                </button>
                <button
                  type="button"
                  className={`px-3 py-2 ${coverArt === "box" ? "bg-[#16181f] text-[#e2b14a]" : "text-[#9aa3b2]"}`}
                  onClick={() => {
                    setCoverArt("box");
                    void qc.invalidateQueries({ queryKey: ["library"] });
                  }}
                  title="Physical box fronts for each copy's region"
                >
                  Boxes
                </button>
              </div>
            )}
          </div>

          {lib.isLoading && <p className="mt-10 text-[#9aa3b2]">Loading…</p>}
          {lib.isError && <p className="mt-10 text-red-400">Could not load library.</p>}
          {importError && <p className="mt-4 text-red-400">{importError}</p>}

          {!lib.isLoading && allItems.length === 0 && (
            <div className="mt-16 text-center text-[#9aa3b2]">
              <p className="text-lg text-[#e8eaef]">Nothing on the shelf yet.</p>
              <p className="mt-1">{info.emptyHint}</p>
            </div>
          )}

          {!lib.isLoading && allItems.length > 0 && items.length === 0 && (
            <p className="mt-10 text-[#9aa3b2]">No {info.items} match this filter.</p>
          )}

          {items.length > 0 && view === "grid" && (
            <ul className="mt-6 grid grid-cols-2 items-start gap-4 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
              {items.map((item) => (
                <li key={item.id}>
                  <CoverCard item={item} version={versionLabel(item, multiple.has(gameKey(item)))} />
                </li>
              ))}
            </ul>
          )}
          {items.length > 0 && view === "list" && (
            <ul className="mt-6 divide-y divide-[#2a2e38] rounded-xl border border-[#2a2e38]">
              {items.map((item) => (
                <li key={item.id}>
                  <Link
                    to={`/item/${item.id}`}
                    className="flex items-center gap-4 px-3 py-2 hover:bg-[#16181f]"
                  >
                    <CoverThumb item={item} />
                    <div className="min-w-0">
                      <div className="truncate font-medium">{item.title}</div>
                      <div className="text-sm text-[#9aa3b2]">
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
        <p className="mt-12 text-center text-xs text-[#9aa3b2]">
          Game data from IGDB.com. Box fronts from the LaunchBox Games Database and TheGamesDB.
          Asking prices from eBay when configured.
        </p>
      )}
      {info.kind === "movie" && <TMDBCredit className="mt-12 text-center" />}
      {info.kind === "music" && (
        <p className="mt-12 text-center text-xs text-[#9aa3b2]">
          Album data from MusicBrainz. Covers from the Cover Art Archive.
        </p>
      )}
    </div>
  );
}

/** Tabs for the libraries. Each is a page of its own, so Back and bookmarks work. */
function LibrarySwitcher() {
  return (
    <nav aria-label="Libraries" className="mt-3 inline-flex overflow-hidden rounded-lg border border-[#2a2e38] text-sm">
      {libraryList.map((l) => (
        <NavLink
          key={l.kind}
          to={l.path}
          end
          className={({ isActive }) =>
            `px-4 py-2 ${isActive ? "bg-[#e2b14a] font-medium text-[#111]" : "text-[#9aa3b2] hover:text-[#e2b14a]"}`
          }
        >
          {l.name}
        </NavLink>
      ))}
    </nav>
  );
}

function PlatformSidebar({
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
      className="max-h-48 overflow-y-auto rounded-xl border border-[#2a2e38] md:sticky md:top-4 md:max-h-[calc(100vh-6rem)] md:w-56 md:shrink-0 divide-y divide-[#2a2e38]"
    >
      <PlatformRow label={`All ${lib.items}`} count={total} active={selected === ""} onClick={() => onSelect("")} />
      {platforms.map(([name, count]) => (
        <PlatformRow
          key={name}
          label={name}
          count={count}
          active={selected === name}
          onClick={() => onSelect(name)}
        />
      ))}
    </nav>
  );
}

function PlatformRow({
  label,
  count,
  active,
  onClick,
}: {
  label: string;
  count: number;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "true" : undefined}
      title={label}
      className={`flex w-full items-center justify-between gap-3 border-l-2 px-3 py-2 text-left text-sm ${
        active
          ? "border-[#e2b14a] bg-[#16181f] text-[#e2b14a]"
          : "border-transparent text-[#e8eaef] hover:bg-[#16181f]"
      }`}
    >
      <span className="truncate">{label}</span>
      <span className={`tabular-nums ${active ? "text-[#e2b14a]" : "text-[#9aa3b2]"}`}>{count}</span>
    </button>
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

function CoverCard({ item, version }: { item: LibraryItem; version: string }) {
  return (
    <Link to={`/item/${item.id}`} className="group block">
      <CoverImage item={item} layout="grid" />
      <div className="mt-2 truncate text-sm font-medium group-hover:text-[#e2b14a]">
        {item.title}
      </div>
      {madeBy(item) && <div className="truncate text-xs text-[#e8eaef]">{madeBy(item)}</div>}
      {version && (
        <div className="truncate text-xs text-[#e8eaef]" title={version}>
          {version}
        </div>
      )}
      <div className="truncate text-xs text-[#9aa3b2]">{item.platform}</div>
      {formatAdded(item.created_at) && (
        <div className="truncate text-xs text-[#9aa3b2]">{formatAdded(item.created_at)}</div>
      )}
      {formatUSD(valueCents(item)) && (
        <div className="truncate text-xs text-[#e2b14a]">{formatUSD(valueCents(item))}</div>
      )}
    </Link>
  );
}

function CoverThumb({ item }: { item: LibraryItem }) {
  return <CoverImage item={item} layout="thumb" />;
}
