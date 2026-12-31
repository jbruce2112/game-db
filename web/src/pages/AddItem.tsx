import { type FormEvent, useId, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { DiscRegionSelect } from "../FilmList";
import type { LibraryInfo } from "../libraries";
import AlbumSuggestions from "../AlbumSuggestions";
import type { LibraryItem, Region, SuggestedAlbum } from "../types";
import { EditionInput, addCopy, regionNames } from "../versions";

/** Says what was added last, with a link to it. */
export function AddedNote({ added, hint }: { added: LibraryItem[]; hint: string }) {
  const last = added[added.length - 1];
  return (
    <p className="mt-3 min-h-5 text-sm text-[#e2b14a]" role="status">
      {last && (
        <>
          Added {[last.title, last.details?.artist, last.platform].filter(Boolean).join(" · ")}
          {added.length > 1 ? ` · ${added.length} this session` : ""}
          {" · "}
          <Link to={`/item/${last.id}`} className="underline">
            {hint}
          </Link>
        </>
      )}
    </p>
  );
}

/** Everything about an album or movie, typed in by hand. */
export function ItemForm({
  lib,
  initial,
  onPickAlbum,
  onAdded,
}: {
  lib: LibraryInfo;
  initial?: { title?: string; artist?: string; format?: string; barcode?: string; edition?: string; region?: string };
  /** Offers albums while the title is typed. Gets what is in the barcode field too. */
  onPickAlbum?: (album: SuggestedAlbum, barcode: string) => void;
  onAdded: (item: LibraryItem) => void;
}) {
  const isMusic = lib.kind === "music";
  const [artist, setArtist] = useState(initial?.artist ?? "");
  const [released, setReleased] = useState("");
  const [label, setLabel] = useState("");
  const [catalogNumber, setCatalogNumber] = useState("");
  const [title, setTitle] = useState(initial?.title ?? "");
  // Format and region stay for the next one, since shelves are usually added in order.
  const [format, setFormat] = useState(initial?.format ?? "");
  const [region, setRegion] = useState(initial?.region ?? "us");
  const [edition, setEdition] = useState(initial?.edition ?? "");
  const [director, setDirector] = useState("");
  const [discRegion, setDiscRegion] = useState("");
  const [barcode, setBarcode] = useState(initial?.barcode ?? "");
  // Text that came filled in was already looked up.
  const [typed, setTyped] = useState<"" | "title" | "artist">("");
  const [notes, setNotes] = useState("");
  const formatList = useId();
  const qc = useQueryClient();

  const add = useMutation({
    mutationFn: () =>
      addCopy({
        kind: lib.kind,
        title,
        platform: format,
        edition,
        region: region || undefined,
        notes,
        barcode: barcode || undefined,
        details: isMusic
          ? { artist: artist.trim(), released: released.trim(), label: label.trim(), catalog_number: catalogNumber.trim() }
          : { released: released.trim(), director: director.trim(), disc_region: discRegion },
      }),
    onSuccess: async (item) => {
      onAdded(item);
      setArtist("");
      setReleased("");
      setLabel("");
      setCatalogNumber("");
      setTitle("");
      setTyped("");
      setEdition("");
      setBarcode("");
      setNotes("");
      setDirector("");
      await qc.invalidateQueries({ queryKey: ["library"] });
    },
  });

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!add.isPending) add.mutate();
  }

  return (
    <form onSubmit={onSubmit} className="mt-6 space-y-3">
      <label className={labelCls}>
        Title
        <input required value={title} onChange={(e) => (setTitle(e.target.value), setTyped("title"))} className={inputCls} />
      </label>
      {isMusic && (
        <label className={labelCls}>
          Artist
          <input value={artist} onChange={(e) => (setArtist(e.target.value), setTyped("artist"))} className={inputCls} />
        </label>
      )}
      {onPickAlbum && typed && (
        // The last word may be unfinished, so the field being typed in goes last.
        <AlbumSuggestions
          text={typed === "artist" ? `${title} ${artist}` : `${artist} ${title}`}
          onPick={(album) => onPickAlbum(album, barcode)}
        />
      )}
      <label className={labelCls}>
        {lib.format}
        <input
          required
          value={format}
          onChange={(e) => setFormat(e.target.value)}
          list={formatList}
          placeholder={lib.formatSuggestions.join(", ")}
          className={inputCls}
        />
      </label>
      <datalist id={formatList}>
        {lib.formatSuggestions.map((f) => (
          <option key={f} value={f} />
        ))}
      </datalist>
      <label className={labelCls}>
        Edition
        <EditionInput value={edition} onChange={setEdition} className={inputCls} suggestions={lib.editions} />
      </label>
      {isMusic && (
        <div className="grid gap-3 sm:grid-cols-3">
          <label className={labelCls}>
            Released
            <input value={released} onChange={(e) => setReleased(e.target.value)} placeholder="1977" className={inputCls} />
          </label>
          <label className={labelCls}>
            Label
            <input value={label} onChange={(e) => setLabel(e.target.value)} className={inputCls} />
          </label>
          <label className={labelCls}>
            Catalog number
            <input value={catalogNumber} onChange={(e) => setCatalogNumber(e.target.value)} className={inputCls} />
          </label>
        </div>
      )}
      {!isMusic && (
        <div className="grid gap-3 sm:grid-cols-3">
          <label className={labelCls}>
            Released
            <input value={released} onChange={(e) => setReleased(e.target.value)} placeholder="1999" className={inputCls} />
          </label>
          <label className={labelCls}>
            Director
            <input value={director} onChange={(e) => setDirector(e.target.value)} className={inputCls} />
          </label>
          <label className={labelCls}>
            Disc region
            <DiscRegionSelect value={discRegion} onChange={setDiscRegion} className={inputCls} />
          </label>
        </div>
      )}
      <label className={labelCls}>
        Region
        <select value={region} onChange={(e) => setRegion(e.target.value)} className={inputCls}>
          <option value="">—</option>
          {(Object.keys(regionNames) as Region[]).map((r) => (
            <option key={r} value={r}>
              {regionNames[r]}
            </option>
          ))}
        </select>
      </label>
      <label className={labelCls}>
        Barcode
        <input value={barcode} onChange={(e) => setBarcode(e.target.value)} inputMode="numeric" className={inputCls} />
      </label>
      <label className={labelCls}>
        Notes
        <textarea value={notes} onChange={(e) => setNotes(e.target.value)} rows={3} className={inputCls} />
      </label>
      {add.error && <p className="text-sm text-red-400">Not added: {add.error.message}</p>}
      <button
        disabled={add.isPending}
        className="rounded-lg bg-[#e2b14a] px-4 py-2 text-sm font-medium text-[#111] disabled:opacity-40"
      >
        Add to library
      </button>
    </form>
  );
}

const labelCls = "block text-sm text-[#9aa3b2]";
const inputCls =
  "mt-1 w-full rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef] outline-none focus:border-[#e2b14a]";
