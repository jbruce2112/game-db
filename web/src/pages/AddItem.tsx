import { type FormEvent, useId, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import type { LibraryInfo } from "../libraries";
import type { LibraryItem, Region } from "../types";
import { EditionInput, addCopy, regionNames } from "../versions";

/** Adds an album or movie by hand. */
export default function AddItem({ lib }: { lib: LibraryInfo }) {
  const [title, setTitle] = useState("");
  // Format and region stay for the next one, since shelves are usually added in order.
  const [format, setFormat] = useState("");
  const [region, setRegion] = useState("us");
  const [edition, setEdition] = useState("");
  const [barcode, setBarcode] = useState("");
  const [notes, setNotes] = useState("");
  const [added, setAdded] = useState<LibraryItem[]>([]);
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
      }),
    onSuccess: async (item) => {
      setAdded((list) => [...list, item]);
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

  const last = added[added.length - 1];
  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to={lib.path} className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← {lib.name}
      </Link>
      <h1 className="mt-4 text-2xl font-semibold">Add {lib.item}</h1>
      {last && (
        <p className="mt-3 text-sm text-[#e2b14a]" role="status">
          Added {last.title}
          {added.length > 1 ? ` · ${added.length} this session` : ""}
          {" · "}
          <Link to={`/item/${last.id}`} className="underline">
            Open it to add a picture
          </Link>
        </p>
      )}
      <form onSubmit={onSubmit} className="mt-6 space-y-3">
        <label className={labelCls}>
          Title
          <input required value={title} onChange={(e) => setTitle(e.target.value)} className={inputCls} />
        </label>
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
    </div>
  );
}

const labelCls = "block text-sm text-[#9aa3b2]";
const inputCls =
  "mt-1 w-full rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef] outline-none focus:border-[#e2b14a]";
