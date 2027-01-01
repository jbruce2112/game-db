import { type FormEvent, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { api } from "../api";
import BarcodeScanner, { canScanBarcode } from "../BarcodeScanner";
import { TMDBCredit } from "../FilmList";
import { libraries } from "../libraries";
import { EditionInput, addCopy, ownedLabel, regionNames } from "../versions";
import { isCode } from "../MovieSuggestions";
import type { LibraryItem, MovieMatch, MoviePart, MovieSearch, Region } from "../types";
import { AddedNote, ItemForm, type MovieCopy } from "./AddItem";

const lib = libraries.movie;
const pause = 350;

/** Several films or seasons that are one item on the shelf. */
type Box = {
  /** "movie/" or "tv/1396/": what goes before the numbers in the id to save. */
  prefix: string;
  name: string;
  parts: MoviePart[];
  picked: number[];
  /** Typed over the suggested one. */
  title?: string;
};

/**
 * Adds movies one after another: scan a barcode or type a title, pick the film,
 * and the field is ready for the next. The server gets the details and cover after that.
 */
export default function AddMovie({ tmdb }: { tmdb: boolean }) {
  const [text, setText] = useState("");
  const [query, setQuery] = useState("");
  // These describe the copy, not the film. The shop's listing for a barcode fills them in.
  const [format, setFormat] = useState("");
  const [edition, setEdition] = useState("");
  const [region, setRegion] = useState<string>("us");
  // The barcode that was looked up, also when the film is then searched for by name.
  const [barcode, setBarcode] = useState("");
  const [box, setBox] = useState<Box | null>(null);
  // Typed in the form before a set or show was picked there.
  const [typedCopy, setTypedCopy] = useState<Pick<MovieCopy, "notes" | "details"> | null>(null);
  const [byHand, setByHand] = useState(false);
  const [scanning, setScanning] = useState(false);
  // The camera opens again after each movie that was found with it.
  const [scanned, setScanned] = useState(false);
  const [added, setAdded] = useState<LibraryItem[]>([]);
  const input = useRef<HTMLInputElement>(null);
  const qc = useQueryClient();

  const search = useQuery({
    queryKey: ["movies", query.toLowerCase()],
    queryFn: ({ signal }) => api.searchMovies(query, signal),
    enabled: !!query,
    retry: false,
    staleTime: 60_000,
    // While a title is typed, the last list stays until the next one is there.
    placeholderData: (before) => (isCode(query) || before?.barcode ? undefined : before),
  });
  const found = query ? search.data : undefined;

  useEffect(() => {
    const typed = text.trim().replace(/\s+/g, " ");
    if (!tmdb || typed.length < 2 || isCode(typed)) return;
    const timer = setTimeout(() => setQuery(typed), pause);
    return () => clearTimeout(timer);
  }, [text, tmdb]);

  // What the listing for a barcode says about the copy.
  const listing = found?.barcode ? found : undefined;
  useEffect(() => {
    if (!listing) return;
    setBarcode(listing.barcode);
    if (listing.format) setFormat(listing.format);
    setEdition(listing.edition);
    if (listing.region) setRegion(listing.region);
    if (!listing.matches.length) setByHand(true);
  }, [listing]);

  function noteAdded(item: LibraryItem) {
    setAdded((list) => [...list, item]);
    setText("");
    setQuery("");
    setBarcode("");
    setEdition("");
    setBox(null);
    setTypedCopy(null);
    setByHand(false);
    // Owned copies in kept answers are out of date now.
    qc.removeQueries({ queryKey: ["movies"] });
    void qc.invalidateQueries({ queryKey: ["library"] });
    if (scanned) setScanning(true);
  }

  const add = useMutation({
    mutationFn: ({ title, id }: { title: string; id: string }) =>
      addCopy({
        kind: "movie",
        title,
        platform: format,
        edition: edition.trim(),
        region: region || undefined,
        barcode: barcode || undefined,
        catalog: "tmdb",
        catalog_id: id,
        ...typedCopy,
      }),
    onSuccess: noteAdded,
  });

  const open = useMutation({
    mutationFn: ({ m }: { m: MovieMatch; from?: MovieSearch }) => api.movieParts(m.id),
    onSuccess: (p, { m, from }) => {
      const wanted = m.kind === "tv" && !from?.all_seasons ? (from?.seasons ?? []) : p.parts.map((x) => x.number).filter((n) => m.kind === "set" || n > 0);
      setBox({ prefix: p.prefix, name: p.title, parts: p.parts, picked: wanted.filter((n) => p.parts.some((x) => x.number === n)) });
    },
  });

  // Ready for the next one, also for a hand scanner that types.
  useEffect(() => {
    if (!scanning && !byHand) input.current?.focus();
  }, [scanning, byHand, added.length]);

  function lookUp(value: string) {
    const q = value.trim();
    if (!q) return;
    add.reset();
    setByHand(false);
    if (isCode(q)) setBarcode(q.replace(/\D/g, "")); // not the last disc's, also when this fails
    if (isCode(q) || !fillingBox) setBox(null);
    if (query === q) void search.refetch();
    else setQuery(q);
  }

  const matches = found?.matches ?? [];
  const fillingBox = box?.prefix === "movie/";

  function pick(m: MovieMatch) {
    if (m.kind === "movie" && fillingBox) putInBox(m);
    else if (m.kind === "movie") add.mutate({ title: m.title, id: m.id });
    else open.mutate({ m, from: found });
  }

  /** Goes on with a set or show that was picked in the form, where its films or seasons can't be. */
  function pickFromForm(m: MovieMatch, from: MovieSearch, copy: MovieCopy) {
    add.reset();
    setFormat(copy.format.trim());
    setEdition(copy.edition);
    setRegion(copy.region);
    setBarcode(copy.barcode.replace(/\D/g, ""));
    setTypedCopy({ notes: copy.notes, details: copy.details });
    setBox(null);
    setText(m.title);
    setQuery(m.title);
    setByHand(false);
    open.mutate({ m, from });
  }

  function putInBox(m: MovieMatch) {
    const part = { number: Number(m.id.split("/")[1]), title: m.title, released: m.released, poster_url: m.poster_url };
    setBox((b) => {
      if (b?.prefix !== "movie/") return { prefix: "movie/", name: "", parts: [part], picked: [part.number] };
      if (b.parts.some((p) => p.number === part.number)) return { ...b, picked: [...new Set([...b.picked, part.number])] };
      return { ...b, parts: [...b.parts, part], picked: [...b.picked, part.number] };
    });
    setText("");
  }

  const boxTitle = box ? (box.title ?? suggestedTitle(box)) : "";
  const error = add.error ? `Not added: ${add.error.message}` : open.error ? open.error.message : "";

  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to={lib.path} className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← {lib.name}
      </Link>
      <h1 className="mt-4 text-2xl font-semibold">Add movie</h1>
      <AddedNote added={added} hint="Open" />

      <form
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          setScanned(false);
          lookUp(text);
        }}
        className="mt-3 flex flex-wrap gap-2"
      >
        <input
          ref={input}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setByHand(false);
            if (!box) setTypedCopy(null);
            if (!e.target.value.trim()) setQuery("");
          }}
          aria-label="Barcode, film, or TV show"
          placeholder="Barcode, film, or TV show"
          className={`min-w-60 flex-1 ${fieldCls}`}
        />
        {canScanBarcode() && (
          <button type="button" onClick={() => setScanning(true)} className={plainButton}>
            Scan
          </button>
        )}
        <button disabled={!text.trim()} className={mainButton}>
          Look up
        </button>
      </form>
      {!tmdb && (
        <p className="mt-3 text-sm text-[#9aa3b2]">
          Films can't be looked up until the server has a TMDB_API_KEY. The README says how to get one. A barcode still fills in what shops call the disc.
        </p>
      )}

      {!byHand && (
        <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
          <div role="group" aria-label="Format" className="flex flex-wrap gap-2">
            {[...lib.formatSuggestions, ...(format && !lib.formatSuggestions.includes(format) ? [format] : [])].map((f) => (
              <button
                key={f}
                type="button"
                aria-pressed={format === f}
                onClick={() => setFormat(f)}
                className={`rounded-lg border px-3 py-2 ${format === f ? "border-[#e2b14a] bg-[#e2b14a] text-[#111]" : "border-[#6f7789] text-[#e8eaef] hover:border-[#e2b14a]"}`}
              >
                {f}
              </button>
            ))}
          </div>
          <label className="flex items-center gap-2 text-[#9aa3b2]">
            Edition
            <EditionInput value={edition} onChange={setEdition} suggestions={lib.editions} className={`w-44 ${fieldCls}`} />
          </label>
          <select value={region} onChange={(e) => setRegion(e.target.value)} aria-label="Region" className={`${fieldCls}`}>
            <option value="">No region</option>
            {(Object.keys(regionNames) as Region[]).map((r) => (
              <option key={r} value={r}>
                {regionNames[r]}
              </option>
            ))}
          </select>
        </div>
      )}
      <button type="button" onClick={() => setByHand((is) => !is)} aria-expanded={byHand} className="mt-3 text-sm text-[#e2b14a] hover:underline">
        {byHand ? "Back to the search" : "Enter by hand"}
      </button>

      {barcode && (
        <p className="mt-3 text-sm text-[#9aa3b2]">
          {listing?.product_title ? `Shops call this “${listing.product_title}”. ` : ""}
          Barcode {barcode} will be saved with the movie you add.{" "}
          <button type="button" onClick={() => setBarcode("")} className="text-[#e2b14a] underline">
            Leave it out
          </button>
        </p>
      )}
      {search.isFetching && (
        <p className="mt-4 text-sm text-[#9aa3b2]" role="status">
          Looking it up…
        </p>
      )}
      {query && search.error && !search.isFetching && (
        <p className="mt-4 text-sm text-red-400" role="alert">
          {search.error.message}.{" "}
          <button type="button" onClick={() => void search.refetch()} className="text-[#e2b14a] underline">
            Try again
          </button>
        </p>
      )}
      {error && (
        <p className="mt-4 text-sm text-red-400" role="alert">
          {error}
        </p>
      )}
      {!search.isFetching && listing && !matches.length && (
        <p className="mt-4 text-sm text-[#9aa3b2]">
          {listing.lookup_error
            ? `${listing.lookup_error}.`
            : listing.product_title
              ? "No film matches that name."
              : "No shop listing has this barcode."}{" "}
          Type the title above to keep the barcode, or enter it by hand.
        </p>
      )}
      {!search.isFetching && query && found && !found.barcode && !matches.length && (
        <p className="mt-4 text-sm text-[#9aa3b2]">Nothing found. Try fewer words, or enter it by hand.</p>
      )}
      {!!found?.owned.length && !byHand && (
        <div className="mt-4 text-sm">
          <p className="text-[#9aa3b2]">Already on your shelf</p>
          <ul>
            {found.owned.map((o) => (
              <li key={o.id}>
                <Link to={`/item/${o.id}`} className="text-[#e2b14a] hover:underline">
                  {ownedLabel(o)}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}

      {box && !byHand && (
        <section aria-label="Box" className="mt-6 rounded-xl border border-[#e2b14a] p-4">
          <h2 className="font-semibold">What's in the box?</h2>
          <ul className="mt-2 space-y-1">
            {box.parts.map((p) => (
              <li key={p.number}>
                <label className="flex items-center gap-3 text-sm">
                  <input
                    type="checkbox"
                    checked={box.picked.includes(p.number)}
                    onChange={(e) =>
                      setBox({ ...box, picked: e.target.checked ? [...box.picked, p.number] : box.picked.filter((n) => n !== p.number) })
                    }
                  />
                  <span>
                    {p.title}
                    <span className="text-[#9aa3b2]">
                      {p.released && ` · ${p.released.slice(0, 4)}`}
                      {!!p.episodes && ` · ${p.episodes} episodes`}
                    </span>
                  </span>
                </label>
              </li>
            ))}
          </ul>
          <label className="mt-3 block text-sm text-[#9aa3b2]">
            Title on the shelf
            <input value={boxTitle} onChange={(e) => setBox({ ...box, title: e.target.value })} className={`mt-1 w-full text-[#e8eaef] ${fieldCls}`} />
          </label>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={!box.picked.length || !boxTitle.trim() || !format || add.isPending}
              onClick={() => add.mutate({ title: boxTitle.trim(), id: box.prefix + inOrder(box).join(",") })}
              className={mainButton}
            >
              Add to library
            </button>
            <button type="button" onClick={() => (setBox(null), setTypedCopy(null))} className={plainButton}>
              Cancel
            </button>
            {!format && <span className="text-sm text-[#9aa3b2]">Pick a format above first.</span>}
            {typedCopy && <span className="text-sm text-[#9aa3b2]">What else you typed is saved too.</span>}
            {box.prefix === "movie/" && <span className="text-sm text-[#9aa3b2]">Search for another film to put it in this box too.</span>}
          </div>
        </section>
      )}

      {!!matches.length && !byHand && (
        <>
          <p className="mt-6 text-sm text-[#9aa3b2]">
            {fillingBox ? "Pick a film to put it in the box." : format ? "Pick yours to add it." : "Pick a format above first, then the film."}
          </p>
          <ul className={`mt-2 divide-y divide-[#2a2e38] rounded-xl border border-[#2a2e38] ${search.isPlaceholderData ? "opacity-60" : ""}`}>
            {matches.map((m) => (
              <li key={m.id} className="flex items-center gap-2 pr-3 hover:bg-[#16181f]">
                <button
                  type="button"
                  disabled={add.isPending || open.isPending || (m.kind === "movie" && !format && !fillingBox)}
                  onClick={() => pick(m)}
                  className="flex min-w-0 flex-1 items-center gap-4 px-3 py-2 text-left disabled:opacity-60"
                >
                  <span className="h-20 w-14 shrink-0 overflow-hidden rounded bg-[#0e0f12]">
                    {m.poster_url && <img src={m.poster_url} alt="" loading="lazy" className="h-full w-full object-cover" />}
                  </span>
                  <span className="min-w-0">
                    <span className="block font-medium">
                      {m.title} <span className="font-normal text-[#9aa3b2]">{m.released.slice(0, 4)}</span>
                    </span>
                    {m.kind !== "movie" && (
                      <span className="block text-sm text-[#e2b14a]">{m.kind === "set" ? "Set of films: choose which" : "TV show: choose the seasons"}</span>
                    )}
                    <span className="line-clamp-2 text-xs text-[#9aa3b2]">{m.overview}</span>
                  </span>
                </button>
                {m.kind === "movie" && (
                  <button type="button" onClick={() => putInBox(m)} title="For a box with several films" className="shrink-0 text-xs text-[#e2b14a] hover:underline">
                    + Box set
                  </button>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {byHand && (
        <ItemForm
          key={listing?.barcode ?? ""}
          lib={lib}
          initial={{ title: listing?.title, format: listing?.format || format, barcode, edition: listing?.edition || edition, region }}
          onPickBox={tmdb ? pickFromForm : undefined}
          onAdded={noteAdded}
        />
      )}
      <TMDBCredit className="mt-12 text-center" />

      {scanning && (
        <BarcodeScanner
          onClose={() => {
            setScanning(false);
            setScanned(false);
          }}
          onCode={(code) => {
            setScanning(false);
            setScanned(true);
            setText(code);
            lookUp(code);
          }}
        />
      )}
    </div>
  );
}

/** The picked numbers as they are listed, so that the same box always gets the same id. */
function inOrder(box: Box): number[] {
  return box.parts.map((p) => p.number).filter((n) => box.picked.includes(n));
}

function suggestedTitle(box: Box): string {
  const picked = inOrder(box);
  if (box.prefix === "movie/") return box.name || box.parts.filter((p) => picked.includes(p.number)).map((p) => p.title).join(" / ");
  const seasons = box.parts.filter((p) => p.number > 0).map((p) => p.number);
  const only = box.parts.find((p) => p.number === picked[0]);
  if (!only) return box.name;
  if (picked.length === 1) return `${box.name}: ${only.title}`;
  if (seasons.every((n) => picked.includes(n))) return `${box.name}: The Complete Series`;
  const inARow = picked.every((n, i) => i === 0 || n === picked[i - 1] + 1);
  return `${box.name}: Seasons ${inARow ? `${picked[0]}–${picked[picked.length - 1]}` : picked.join(", ")}`;
}

const fieldCls = "rounded-lg border border-[#6f7789] bg-[#16181f] px-3 py-2 text-sm outline-none focus:border-[#e2b14a]";
const plainButton = "rounded-lg border border-[#6f7789] px-4 py-2 text-sm text-[#e8eaef] hover:border-[#e2b14a]";
const mainButton = "rounded-lg bg-[#e2b14a] hover:bg-[#edc46c] px-4 py-2 text-sm font-medium text-[#111] disabled:opacity-40";
