import { type FormEvent, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { countryName } from "../TrackList";
import { api } from "../api";
import BarcodeScanner, { canScanBarcode } from "../BarcodeScanner";
import { libraries } from "../libraries";
import { addCopy, ownedLabel } from "../versions";
import type { AlbumRelease, LibraryItem } from "../types";
import { AddedNote, ItemForm } from "./AddItem";

const lib = libraries.music;
const formats = ["", "CD", "Vinyl", "Cassette"];

/**
 * Adds albums one after another: look one up, pick the pressing, and the field is
 * ready for the next. The server gets the tracks and cover after that.
 */
export default function AddAlbum() {
  const [text, setText] = useState("");
  const [format, setFormat] = useState("");
  const [query, setQuery] = useState<{ text: string; format: string } | null>(null);
  const [byHand, setByHand] = useState(false);
  const [scanning, setScanning] = useState(false);
  // The camera opens again after each album that was found with it.
  const [scanned, setScanned] = useState(false);
  const [added, setAdded] = useState<LibraryItem[]>([]);
  const input = useRef<HTMLInputElement>(null);
  const qc = useQueryClient();

  const search = useQuery({
    queryKey: ["albums", query],
    queryFn: () => api.searchAlbums(query!.text, query!.format),
    enabled: !!query,
    retry: false,
    staleTime: 60_000,
  });
  const found = query ? search.data : undefined;

  function noteAdded(item: LibraryItem) {
    setAdded((list) => [...list, item]);
    setText("");
    setQuery(null);
    setByHand(false);
    // Owned copies in kept answers are out of date now.
    qc.removeQueries({ queryKey: ["albums"] });
    void qc.invalidateQueries({ queryKey: ["library"] });
    if (scanned) setScanning(true);
  }

  const add = useMutation({
    mutationFn: (r: AlbumRelease) =>
      addCopy({
        kind: "music",
        title: r.title,
        platform: r.format || format || "CD",
        edition: r.edition,
        region: r.region || undefined,
        barcode: found?.barcode || (/^(\d{8}|\d{12,13})$/.test(r.barcode) ? r.barcode : undefined),
        catalog: "musicbrainz",
        catalog_id: r.id,
        details: {
          artist: r.artist,
          artist_sort: r.artist_sort,
          released: r.date,
          country: r.country,
          label: r.label,
          catalog_number: r.catalog_number,
          media: r.media,
          pressing: r.note,
        },
      }),
    onSuccess: noteAdded,
  });

  // Ready for the next one, also for a hand scanner that types.
  useEffect(() => {
    if (!scanning && !byHand) input.current?.focus();
  }, [scanning, byHand, added.length]);

  function lookUp(value: string, inFormat = format) {
    const q = value.trim();
    if (!q) return;
    add.reset();
    setByHand(false);
    if (query?.text === q && query.format === inFormat) void search.refetch();
    else setQuery({ text: q, format: inFormat });
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    setScanned(false);
    lookUp(text);
  }

  const nothing = found?.releases.length === 0;
  const mine = new Set(found?.owned.map((o) => o.catalog_id));

  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to={lib.path} className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← {lib.name}
      </Link>
      <h1 className="mt-4 text-2xl font-semibold">Add album</h1>
      <AddedNote added={added} hint="Open" />

      <form onSubmit={onSubmit} className="mt-3 flex flex-wrap gap-2">
        <input
          ref={input}
          value={text}
          onChange={(e) => setText(e.target.value)}
          aria-label="Barcode, catalog number, or artist and album"
          placeholder="Barcode, catalog number, or artist and album"
          className="min-w-60 flex-1 rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm outline-none focus:border-[#e2b14a]"
        />
        {canScanBarcode() && (
          <button type="button" onClick={() => setScanning(true)} className={plainButton}>
            Scan
          </button>
        )}
        <button disabled={!text.trim()} className="rounded-lg bg-[#e2b14a] px-4 py-2 text-sm font-medium text-[#111] disabled:opacity-40">
          Look up
        </button>
      </form>
      <div className="mt-3 flex flex-wrap items-center gap-2 text-sm" role="group" aria-label="Format">
        {formats.map((f) => (
          <button
            key={f}
            type="button"
            aria-pressed={format === f}
            onClick={() => {
              setFormat(f);
              if (query && !found?.barcode) lookUp(query.text, f);
            }}
            className={`rounded-lg px-3 py-1.5 ${format === f ? "bg-[#e2b14a] text-[#111]" : "border border-[#2a2e38] text-[#9aa3b2]"}`}
          >
            {f || "Any format"}
          </button>
        ))}
        <button type="button" onClick={() => setByHand((open) => !open)} aria-expanded={byHand} className="ml-auto text-[#e2b14a] hover:underline">
          Enter by hand
        </button>
      </div>

      {search.isFetching && (
        <p className="mt-6 text-sm text-[#9aa3b2]" role="status">
          Looking it up. This takes a few seconds when MusicBrainz is busy.
        </p>
      )}
      {query && search.error && !search.isFetching && (
        <p className="mt-6 text-sm text-red-400" role="alert">
          {search.error.message}.{" "}
          <button type="button" onClick={() => lookUp(query.text, query.format)} className="text-[#e2b14a] underline">
            Try again
          </button>
        </p>
      )}
      {add.error && (
        <p className="mt-6 text-sm text-red-400" role="alert">
          Not added: {add.error.message}
        </p>
      )}
      {!!found?.owned.length && (
        <div className="mt-6 text-sm">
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
      {nothing && !search.isFetching && (
        <p className="mt-6 text-sm text-[#9aa3b2]">
          {found?.barcode
            ? "MusicBrainz doesn't have this barcode. Try the artist and album, or enter it by hand to keep the barcode."
            : "Nothing found. Try fewer words, or enter it by hand."}
        </p>
      )}
      {!!found?.releases.length && !search.isFetching && !byHand && (
        <>
          <p className="mt-6 text-sm text-[#9aa3b2]">
            {found.releases.length === 1 ? "Is this it?" : `${found.releases.length} pressings.`} Pick yours to add it.
          </p>
          <ul className="mt-2 divide-y divide-[#2a2e38] rounded-xl border border-[#2a2e38]">
            {found.releases.map((r) => (
              <li key={r.id}>
                <button
                  type="button"
                  disabled={add.isPending}
                  onClick={() => add.mutate(r)}
                  className="flex w-full items-center gap-4 px-3 py-2 text-left hover:bg-[#16181f] disabled:opacity-60"
                >
                  <ReleaseCover release={r} />
                  <span className="min-w-0">
                    <span className="block font-medium">
                      {r.title} <span className="font-normal text-[#9aa3b2]">{r.artist}</span>
                    </span>
                    <span className="block text-sm">
                      {[r.country && countryName(r.country), r.date.slice(0, 4), r.media, r.catalog_number].filter(Boolean).join(" · ")}
                    </span>
                    <span className="block text-xs text-[#9aa3b2]">
                      {[r.label, `${r.tracks} tracks`, r.note].filter(Boolean).join(" · ")}
                    </span>
                    {mine.has(r.id) && <span className="block text-xs text-[#e2b14a]">You have this pressing</span>}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {byHand && <ItemForm key={found?.barcode} lib={lib} initialBarcode={found?.barcode} onAdded={noteAdded} />}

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

/** The pressing's own cover, or else the album's. */
function ReleaseCover({ release }: { release: AlbumRelease }) {
  const [failed, setFailed] = useState(0);
  const src = [release.cover_url, release.album_cover_url].filter(Boolean)[failed];
  return (
    <span className="grid h-14 w-14 shrink-0 place-items-center overflow-hidden rounded bg-[#0e0f12] text-xs text-[#9aa3b2]">
      {src ? (
        <img src={src} alt="" loading="lazy" onError={() => setFailed((n) => n + 1)} className="h-full w-full object-cover" />
      ) : (
        "No cover"
      )}
    </span>
  );
}

const plainButton = "rounded-lg border border-[#2a2e38] px-4 py-2 text-sm text-[#9aa3b2] hover:border-[#e2b14a]";
