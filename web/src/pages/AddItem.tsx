import { type FormEvent, useId, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import type { LibraryInfo } from "../libraries";
import type { LibraryItem, Region } from "../types";
import { EditionInput, addCopy, regionNames } from "../versions";

/** Adds a movie by hand. */
export default function AddItem({ lib }: { lib: LibraryInfo }) {
  const [added, setAdded] = useState<LibraryItem[]>([]);
  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to={lib.path} className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← {lib.name}
      </Link>
      <h1 className="mt-4 text-2xl font-semibold">Add {lib.item}</h1>
      <AddedNote added={added} hint="Open it to add a picture" />
      <ItemForm lib={lib} onAdded={(item) => setAdded((list) => [...list, item])} />
    </div>
  );
}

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
  initialBarcode = "",
  onAdded,
}: {
  lib: LibraryInfo;
  initialBarcode?: string;
  onAdded: (item: LibraryItem) => void;
}) {
  const isMusic = lib.kind === "music";
  const [artist, setArtist] = useState("");
  const [released, setReleased] = useState("");
  const [label, setLabel] = useState("");
  const [catalogNumber, setCatalogNumber] = useState("");
  const [title, setTitle] = useState("");
  // Format and region stay for the next one, since shelves are usually added in order.
  const [format, setFormat] = useState("");
  const [region, setRegion] = useState("us");
  const [edition, setEdition] = useState("");
  const [barcode, setBarcode] = useState(initialBarcode);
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
        details: isMusic ? { artist: artist.trim(), released: released.trim(), label: label.trim(), catalog_number: catalogNumber.trim() } : undefined,
      }),
    onSuccess: async (item) => {
      onAdded(item);
      setArtist("");
      setReleased("");
      setLabel("");
      setCatalogNumber("");
      setTitle("");
      setEdition("");
      setBarcode("");
      setNotes("");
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
        <input required value={title} onChange={(e) => setTitle(e.target.value)} className={inputCls} />
      </label>
      {isMusic && (
        <label className={labelCls}>
          Artist
          <input value={artist} onChange={(e) => setArtist(e.target.value)} className={inputCls} />
        </label>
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
