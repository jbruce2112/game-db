import { FormEvent, type ReactNode, useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArtworkPicker } from "../ArtworkPicker";
import { CoverImage } from "../CoverImage";
import { api, formatAdded, formatUSD, parseUSD, valueCents } from "../api";
import { libraries } from "../libraries";
import { EditionInput, VersionPicker, regionNames, useVersions } from "../versions";
import { DiscRegionSelect, FilmList, discRegionName } from "../FilmList";
import { TrackList } from "../TrackList";
import type { Completeness, LibraryItem, Region } from "../types";

export default function GameDetail() {
  const { id } = useParams();
  const nav = useNavigate();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: ["game", id],
    queryFn: () => api.get(id!),
    enabled: !!id,
    // Tracks, films and the cover arrive a few seconds after an item is added.
    refetchInterval: (query) => {
      const it = query.state.data;
      const filling = it?.catalog_id && !(it.kind === "music" ? it.details?.discs : it.details?.films);
      return filling && Date.now() - Date.parse(it.created_at) < 120_000 ? 3000 : false;
    },
  });

  const [title, setTitle] = useState("");
  const [platform, setPlatform] = useState("");
  const [region, setRegion] = useState<string>("");
  const [edition, setEdition] = useState("");
  const [editing, setEditing] = useState(false);
  const versions = useVersions(editing ? q.data?.igdb_game_id : null, q.data?.igdb_platform_id);
  const [completeness, setCompleteness] = useState<Completeness>("unknown");
  const [notes, setNotes] = useState("");
  const [barcode, setBarcode] = useState("");
  const [price, setPrice] = useState("");
  const [album, setAlbum] = useState(noAlbum);
  const [changingArt, setChangingArt] = useState(false);
  const priceCents = parseUSD(price);
  // What the form was last filled from. Once something is typed, a late reload
  // or new artwork no longer refills it.
  const [loaded, setLoaded] = useState<LibraryItem | null>(null);
  const [touched, setTouched] = useState(false);
  // A new edition moves the copy to that edition's IGDB entry, and so to its cover.
  const versionID = () => {
    if (!loaded || edition.trim() === (loaded.edition ?? "")) return undefined;
    const list = versions.data?.versions ?? [];
    const wanted = edition.trim().toLowerCase();
    return (list.find((v) => v.edition.toLowerCase() === wanted) ?? list.find((v) => !v.edition))?.igdb_id;
  };

  useEffect(() => {
    if (!q.data || touched) return;
    setLoaded(q.data);
    setTitle(q.data.title);
    setPlatform(q.data.platform);
    setRegion(q.data.region ?? "");
    setEdition(q.data.edition ?? "");
    setCompleteness(q.data.completeness);
    setNotes(q.data.notes);
    setBarcode(q.data.barcode ?? "");
    setAlbum(albumFields(q.data));
    setPrice(q.data.manual_price_cents == null ? "" : (q.data.manual_price_cents / 100).toFixed(2));
  }, [q.data, touched]);

  const save = useMutation({
    mutationFn: () => {
      // Only what changed, so an edit made elsewhere isn't undone. An empty
      // region or barcode clears it.
      const before: Record<string, unknown> = {
        title: loaded?.title,
        platform: loaded?.platform,
        region: loaded?.region ?? "",
        edition: loaded?.edition ?? "",
        completeness: loaded?.completeness,
        notes: loaded?.notes,
        barcode: loaded?.barcode ?? "",
        manual_price_cents: loaded?.manual_price_cents ?? null,
      };
      const now = { title, platform, region, edition: edition.trim(), completeness, notes, barcode, manual_price_cents: priceCents };
      const changed = Object.fromEntries(Object.entries(now).filter(([k, v]) => v !== before[k]));
      const details = loaded && changes(albumFields(loaded), album);
      return api.patch(id!, { ...changed, details: details ?? undefined, igdb_game_id: versionID() });
    },
    onSuccess: async (updated) => {
      qc.setQueryData<LibraryItem>(["game", id], (old) => ({ ...updated, value: updated.value ?? old?.value }));
      setTouched(false);
      setEditing(false);
      await qc.invalidateQueries({ queryKey: ["library"] });
    },
  });

  const del = useMutation({
    mutationFn: () => api.remove(id!),
    onSuccess: async (updated) => {
      await qc.invalidateQueries({ queryKey: ["library"] });
      nav(libraries[updated.kind].path);
    },
  });

  if (q.isLoading) return <p className="p-8 text-[#9aa3b2]">Loading…</p>;
  if (q.isError || !q.data) return <p className="p-8 text-red-400">Not found.</p>;

  function onSave(e: FormEvent) {
    e.preventDefault();
    if (priceCents === undefined) return;
    save.mutate();
  }

  const lib = libraries[q.data.kind];
  const isGame = lib.kind === "game";
  const films = q.data.details?.films ?? [];
  // Shown where nothing was typed.
  const onlyFilm = films.length === 1 ? films[0] : undefined;

  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to={lib.path} className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← {lib.name}
      </Link>
      <div className="mt-6 grid gap-8 sm:grid-cols-[minmax(0,220px)_1fr]">
        <div>
          <CoverImage item={q.data} layout="detail" />
          <button
            type="button"
            aria-expanded={changingArt}
            onClick={() => setChangingArt((open) => !open)}
            className="mt-2 text-sm text-[#e2b14a] hover:underline"
          >
            {isGame ? "Change artwork" : q.data.cover_id ? "Change picture" : "Add a picture"}
          </button>
        </div>
        {!editing && (
          <div>
            <ItemDetails item={q.data} />
            {del.error && <p className="mt-4 text-sm text-red-400">Not deleted: {del.error.message}</p>}
            <div className="mt-6 flex flex-wrap gap-2">
              <button
                type="button"
                onClick={() => setEditing(true)}
                className="rounded-lg bg-[#e2b14a] hover:bg-[#edc46c] px-4 py-2 text-sm font-medium text-[#111]"
              >
                Edit
              </button>
              {isGame && (
                <Link to={`/add?version_of=${q.data.id}`} className={plainButton}>
                  Add another version
                </Link>
              )}
              <button
                type="button"
                disabled={del.isPending}
                onClick={() => {
                  if (confirm("Delete this copy from the library?")) del.mutate();
                }}
                className="rounded-lg border border-red-700 px-4 py-2 text-sm text-red-400 disabled:opacity-40"
              >
                Delete
              </button>
            </div>
          </div>
        )}
        {editing && (
          <form onSubmit={onSave} onChange={() => setTouched(true)} className="space-y-3">
            <Field label="Title">
              <input value={title} onChange={(e) => setTitle(e.target.value)} className={inputCls} />
            </Field>
            {lib.kind === "music" && (
              <Field label="Artist">
                <input value={album.artist} onChange={(e) => setAlbum({ ...album, artist: e.target.value })} className={inputCls} />
              </Field>
            )}
            <Field label={lib.format}>
              <input value={platform} onChange={(e) => setPlatform(e.target.value)} className={inputCls} />
            </Field>
            <Field label="Edition">
              <EditionInput value={edition} onChange={setEdition} className={inputCls} suggestions={lib.editions} />
            </Field>
            <VersionPicker
              versions={versions.data?.versions ?? []}
              edition={edition}
              onPick={(v) => {
                setEdition(v.edition);
                setTouched(true);
              }}
            />
            <Field label="Region">
              <select value={region} onChange={(e) => setRegion(e.target.value)} className={inputCls}>
                <option value="">—</option>
                {(["us", "eu", "jp", "au", "other"] as Region[]).map((r) => (
                  <option key={r} value={r}>
                    {regionNames[r]}
                  </option>
                ))}
              </select>
            </Field>
            {isGame && (
              <Field label="Completeness">
                <select
                  value={completeness}
                  onChange={(e) => setCompleteness(e.target.value as Completeness)}
                  className={inputCls}
                >
                  <option value="unknown">Unknown</option>
                  <option value="loose">Loose</option>
                  <option value="cib">CIB</option>
                  <option value="new">New / sealed</option>
                </select>
              </Field>
            )}
            {lib.kind === "music" && (
              <div className="grid gap-3 sm:grid-cols-3">
                <Field label="Released">
                  <input value={album.released} onChange={(e) => setAlbum({ ...album, released: e.target.value })} className={inputCls} />
                </Field>
                <Field label="Label">
                  <input value={album.label} onChange={(e) => setAlbum({ ...album, label: e.target.value })} className={inputCls} />
                </Field>
                <Field label="Catalog number">
                  <input
                    value={album.catalog_number}
                    onChange={(e) => setAlbum({ ...album, catalog_number: e.target.value })}
                    className={inputCls}
                  />
                </Field>
              </div>
            )}
            {lib.kind === "movie" && (
              <div className="grid gap-3 sm:grid-cols-3">
                <Field label="Released">
                  <input
                    value={album.released}
                    onChange={(e) => setAlbum({ ...album, released: e.target.value })}
                    placeholder={onlyFilm?.released?.slice(0, 4)}
                    className={inputCls}
                  />
                </Field>
                <Field label="Director">
                  <input
                    value={album.director}
                    onChange={(e) => setAlbum({ ...album, director: e.target.value })}
                    placeholder={onlyFilm?.director}
                    className={inputCls}
                  />
                </Field>
                <Field label="Disc region">
                  <DiscRegionSelect value={album.disc_region} onChange={(v) => setAlbum({ ...album, disc_region: v })} className={inputCls} />
                </Field>
              </div>
            )}
            <Field label="Barcode">
              <input value={barcode} onChange={(e) => setBarcode(e.target.value)} inputMode="numeric" className={inputCls} />
            </Field>
            <Field label="My price">
              <input
                value={price}
                onChange={(e) => setPrice(e.target.value)}
                inputMode="decimal"
                placeholder={isGame ? "Leave blank to use the market price" : "What it is worth to you"}
                className={inputCls}
              />
              {priceCents === undefined && (
                <span className="mt-1 block text-xs text-red-400">Enter an amount like 24.99.</span>
              )}
            </Field>
            <Field label="Notes">
              <textarea
                value={notes}
                onChange={(e) => setNotes(e.target.value)}
                rows={4}
                className={inputCls}
              />
            </Field>
            {save.error && <p className="text-sm text-red-400">Not saved: {save.error.message}</p>}
            <div className="flex flex-wrap gap-2 pt-2">
              <button
                type="submit"
                disabled={save.isPending || priceCents === undefined}
                className="rounded-lg bg-[#e2b14a] hover:bg-[#edc46c] px-4 py-2 text-sm font-medium text-[#111] disabled:opacity-40"
              >
                {save.isPending ? "Saving…" : "Save"}
              </button>
              <button
                type="button"
                disabled={save.isPending}
                onClick={() => {
                  // Fills the form from the saved copy again.
                  setTouched(false);
                  setEditing(false);
                  save.reset();
                }}
                className={plainButton}
              >
                Cancel
              </button>
            </div>
          </form>
        )}
      </div>
      {changingArt && <ArtworkPicker item={q.data} onClose={() => setChangingArt(false)} />}
      {lib.kind === "music" && <TrackList item={q.data} />}
      {lib.kind === "movie" && <FilmList item={q.data} />}
    </div>
  );
}

/** One item, to read. What is empty is left out. */
function ItemDetails({ item }: { item: LibraryItem }) {
  const lib = libraries[item.kind];
  const isGame = lib.kind === "game";
  const d = item.details;
  const film = d?.films?.length === 1 ? d.films[0] : undefined;
  const cents = valueCents(item);
  const rows: [string, string | null | undefined][] = [
    ["Region", item.region && regionNames[item.region]],
    ["Completeness", isGame ? completenessNames[item.completeness] : null],
    ["Released", d?.released || film?.released?.slice(0, 4)],
    ["Director", d?.director || film?.director],
    ["Disc region", d?.disc_region && discRegionName(d.disc_region)],
    ["Label", d?.label],
    ["Catalog number", d?.catalog_number],
    ["Barcode", item.barcode],
    ["Added to collection", formatAdded(item.created_at)],
    ["Notes", item.notes],
  ];
  return (
    <div>
      <h1 className="text-2xl font-semibold tracking-tight">{item.title}</h1>
      {d?.artist && <p className="mt-1">{d.artist}</p>}
      <p className="mt-1 text-sm text-[#9aa3b2]">{[item.platform, item.edition ?? (isGame ? "Standard" : null)].filter(Boolean).join(" · ")}</p>
      {cents != null && (
        <p className="mt-4">
          <span className="text-2xl font-semibold tabular-nums text-[#e2b14a]">{formatUSD(cents)}</span>{" "}
          <span className="text-sm text-[#9aa3b2]">{item.manual_price_cents == null ? "market price" : "my price"}</span>
        </p>
      )}
      <dl className="mt-5 divide-y divide-[#2a2e38] border-y border-[#2a2e38] text-sm">
        {rows.map(
          ([label, text]) =>
            text && (
              <div key={label} className="flex gap-4 py-2">
                <dt className="w-36 shrink-0 text-[#9aa3b2]">{label}</dt>
                <dd className="min-w-0 whitespace-pre-wrap break-words">{text}</dd>
              </div>
            ),
        )}
      </dl>
      {item.value && <MarketPrices item={item} value={item.value} />}
    </div>
  );
}

const completenessNames: Record<Completeness, string> = { unknown: "Unknown", loose: "Loose", cib: "CIB", new: "New / sealed" };

function MarketPrices({ item, value }: { item: LibraryItem; value: NonNullable<LibraryItem["value"]> }) {
  return (
    <div className="mt-5 rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm">
      <div className="text-[#9aa3b2]">
        {value.source === "ebay" ? "eBay asking" : "PriceCharting"}
        {value.listings ? ` · ${value.listings} listings` : ""}
      </div>
      <div className="mt-1 text-[#e8eaef]">
        {value.product_name}
        {value.console_name ? ` · ${value.console_name}` : ""}
      </div>
      <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[#9aa3b2]">
        <span className={item.completeness === "loose" ? "text-[#e2b14a]" : ""}>
          Loose {formatUSD(value.loose_cents) ?? "not enough data"}
        </span>
        <span className={item.completeness === "cib" ? "text-[#e2b14a]" : ""}>
          CIB {formatUSD(value.cib_cents) ?? "not enough data"}
        </span>
        <span className={item.completeness === "new" ? "text-[#e2b14a]" : ""}>
          New {formatUSD(value.new_cents) ?? "not enough data"}
        </span>
      </div>
      {value.url && (
        <a
          href={value.url}
          target="_blank"
          rel="noreferrer"
          className="mt-2 inline-block text-xs text-[#e2b14a] hover:underline"
        >
          {value.source === "ebay" ? "See listings on eBay" : "Open on PriceCharting"}
        </a>
      )}
    </div>
  );
}

const noAlbum = { artist: "", released: "", label: "", catalog_number: "", director: "", disc_region: "" };

/** The details of an album or movie that can be edited here. */
function albumFields({ details: d }: LibraryItem): typeof noAlbum {
  return {
    artist: d?.artist ?? "",
    released: d?.released ?? "",
    label: d?.label ?? "",
    catalog_number: d?.catalog_number ?? "",
    director: d?.director ?? "",
    disc_region: d?.disc_region ?? "",
  };
}

/** Only what was changed. A new artist also replaces the name to sort under. */
function changes(before: typeof noAlbum, now: typeof noAlbum): Record<string, string> | null {
  const out: Record<string, string> = {};
  for (const key of Object.keys(now) as (keyof typeof noAlbum)[]) {
    if (now[key].trim() !== before[key]) out[key] = now[key].trim();
  }
  if (out.artist !== undefined) out.artist_sort = "";
  return Object.keys(out).length ? out : null;
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="block text-sm text-[#9aa3b2]">
      {label}
      <div className="mt-1">{children}</div>
    </label>
  );
}

const plainButton = "rounded-lg border border-[#6f7789] px-4 py-2 text-sm text-[#e8eaef] hover:border-[#e2b14a]";

const inputCls =
  "w-full rounded-lg border border-[#6f7789] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef] outline-none focus:border-[#e2b14a]";
