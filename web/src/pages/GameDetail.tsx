import { FormEvent, type ReactNode, useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArtworkPicker } from "../ArtworkPicker";
import { CoverImage } from "../CoverImage";
import { api, formatAdded, formatUSD, parseUSD } from "../api";
import { EditionInput, VersionPicker, regionNames, useVersions } from "../versions";
import type { Completeness, Region } from "../types";

export default function GameDetail() {
  const { id } = useParams();
  const nav = useNavigate();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: ["game", id],
    queryFn: () => api.get(id!),
    enabled: !!id,
  });

  const [title, setTitle] = useState("");
  const [platform, setPlatform] = useState("");
  const [region, setRegion] = useState<string>("");
  const [edition, setEdition] = useState("");
  const versions = useVersions(q.data?.igdb_game_id, q.data?.igdb_platform_id);
  const [completeness, setCompleteness] = useState<Completeness>("unknown");
  const [notes, setNotes] = useState("");
  const [barcode, setBarcode] = useState("");
  const [price, setPrice] = useState("");
  const [changingArt, setChangingArt] = useState(false);
  const priceCents = parseUSD(price);
  // A new edition moves the copy to that edition's IGDB entry, and so to its cover.
  const versionID = () => {
    if (!q.data || edition.trim() === (q.data.edition ?? "")) return undefined;
    const list = versions.data?.versions ?? [];
    const wanted = edition.trim().toLowerCase();
    return (list.find((v) => v.edition.toLowerCase() === wanted) ?? list.find((v) => !v.edition))?.igdb_id;
  };

  useEffect(() => {
    if (!q.data) return;
    setTitle(q.data.title);
    setPlatform(q.data.platform);
    setRegion(q.data.region ?? "");
    setEdition(q.data.edition ?? "");
    setCompleteness(q.data.completeness);
    setNotes(q.data.notes);
    setBarcode(q.data.barcode ?? "");
    setPrice(q.data.manual_price_cents == null ? "" : (q.data.manual_price_cents / 100).toFixed(2));
    // New art doesn't touch updated_at, so changing it keeps unsaved edits.
  }, [q.data?.id, q.data?.updated_at]);

  const save = useMutation({
    mutationFn: () =>
      api.patch(id!, {
        title,
        platform,
        region: region || null,
        edition,
        igdb_game_id: versionID(),
        completeness,
        notes,
        barcode: barcode || null,
        manual_price_cents: priceCents,
      }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["library"] });
      nav("/");
    },
  });

  const del = useMutation({
    mutationFn: () => api.remove(id!),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["library"] });
      nav("/");
    },
  });

  if (q.isLoading) return <p className="p-8 text-[#9aa3b2]">Loading…</p>;
  if (q.isError || !q.data) return <p className="p-8 text-red-400">Not found.</p>;

  async function onSave(e: FormEvent) {
    e.preventDefault();
    if (priceCents === undefined) return;
    await save.mutateAsync();
  }

  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <Link to="/" className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← Game Library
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
            Change artwork
          </button>
        </div>
        <form onSubmit={onSave} className="space-y-3">
          <Field label="Title">
            <input value={title} onChange={(e) => setTitle(e.target.value)} className={inputCls} />
          </Field>
          <Field label="Platform">
            <input value={platform} onChange={(e) => setPlatform(e.target.value)} className={inputCls} />
          </Field>
          <Field label="Edition">
            <EditionInput value={edition} onChange={setEdition} className={inputCls} />
          </Field>
          <VersionPicker
            versions={versions.data?.versions ?? []}
            edition={edition}
            onPick={(v) => setEdition(v.edition)}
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
          <Field label="Barcode">
            <input value={barcode} onChange={(e) => setBarcode(e.target.value)} inputMode="numeric" className={inputCls} />
          </Field>
          <Field label="My price">
            <input
              value={price}
              onChange={(e) => setPrice(e.target.value)}
              inputMode="decimal"
              placeholder="Leave blank to use the market price"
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
          {q.data.value && (
            <div className="rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm">
              <div className="text-[#9aa3b2]">
                {q.data.value.source === "ebay" ? "eBay asking" : "PriceCharting"}
                {q.data.value.listings ? ` · ${q.data.value.listings} listings` : ""}
              </div>
              <div className="mt-1 text-[#e8eaef]">
                {q.data.value.product_name}
                {q.data.value.console_name ? ` · ${q.data.value.console_name}` : ""}
              </div>
              <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[#9aa3b2]">
                <span className={q.data.completeness === "loose" ? "text-[#e2b14a]" : ""}>
                  Loose {formatUSD(q.data.value.loose_cents) ?? "not enough data"}
                </span>
                <span className={q.data.completeness === "cib" ? "text-[#e2b14a]" : ""}>
                  CIB {formatUSD(q.data.value.cib_cents) ?? "not enough data"}
                </span>
                <span className={q.data.completeness === "new" ? "text-[#e2b14a]" : ""}>
                  New {formatUSD(q.data.value.new_cents) ?? "not enough data"}
                </span>
              </div>
              {q.data.value.url && (
                <a
                  href={q.data.value.url}
                  target="_blank"
                  rel="noreferrer"
                  className="mt-2 inline-block text-xs text-[#e2b14a] hover:underline"
                >
                  {q.data.value.source === "ebay" ? "See listings on eBay" : "Open on PriceCharting"}
                </a>
              )}
            </div>
          )}
          <p className="text-xs text-[#9aa3b2]">
            Added to collection {formatAdded(q.data.created_at)}
          </p>
          <div className="flex flex-wrap gap-2 pt-2">
            <button
              type="submit"
              disabled={save.isPending || priceCents === undefined}
              className="rounded-lg bg-[#e2b14a] px-4 py-2 text-sm font-medium text-[#111]"
            >
              {save.isSuccess && !save.isPending ? "Saved" : "Save"}
            </button>
            <button
              type="button"
              onClick={() => {
                if (confirm("Delete this copy from the library?")) del.mutate();
              }}
              className="rounded-lg border border-red-900 px-4 py-2 text-sm text-red-400"
            >
              Delete
            </button>
            <Link
              to={`/add?version_of=${q.data.id}`}
              className="rounded-lg border border-[#2a2e38] px-4 py-2 text-sm text-[#9aa3b2] hover:border-[#e2b14a]"
            >
              Add another version
            </Link>
          </div>
        </form>
      </div>
      {changingArt && <ArtworkPicker item={q.data} onClose={() => setChangingArt(false)} />}
    </div>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="block text-sm text-[#9aa3b2]">
      {label}
      <div className="mt-1">{children}</div>
    </label>
  );
}

const inputCls =
  "w-full rounded-lg border border-[#2a2e38] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef] outline-none focus:border-[#e2b14a]";
