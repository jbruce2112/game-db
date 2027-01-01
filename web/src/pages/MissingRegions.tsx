import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { api } from "../api";
import { regionNames, unifyPlatforms } from "../versions";
import type { MissingRegion, Region } from "../types";

const regions = Object.keys(regionNames) as Region[];

/** Sets the region of games that have none, many at once. Nothing changes until Save. */
export default function MissingRegions() {
  const qc = useQueryClient();
  const [platform, setPlatform] = useState("");
  // Choices made here; games without one keep the suggestion.
  const [picks, setPicks] = useState<Record<string, Region | "">>({});
  const [saving, setSaving] = useState(false);
  const [note, setNote] = useState("");
  const [error, setError] = useState("");
  const missing = useQuery({ queryKey: ["missing-regions"], queryFn: api.missingRegions });

  const rows = useMemo(() => {
    const games = missing.data?.games ?? [];
    const named = unifyPlatforms(games.map((g) => g.game));
    return games.map((g, i) => ({ ...g, platform: named[i].platform }));
  }, [missing.data]);
  const platforms = useMemo(() => {
    const counts = new Map<string, number>();
    for (const r of rows) counts.set(r.platform, (counts.get(r.platform) ?? 0) + 1);
    return [...counts].sort((a, b) => a[0].localeCompare(b[0]));
  }, [rows]);
  // Saving the last game of a platform takes it off the list.
  const selected = platforms.some(([name]) => name === platform) ? platform : "";
  const shown = selected ? rows.filter((r) => r.platform === selected) : rows;
  const guessed = shown.filter((r) => r.suggestion);
  const unknown = shown.filter((r) => !r.suggestion);
  const choice = (r: MissingRegion) => picks[r.game.id] ?? r.suggestion;
  const ready = shown.filter((r) => choice(r));

  function pick(list: MissingRegion[], region: Region | "") {
    setNote("");
    setPicks((old) => ({ ...old, ...Object.fromEntries(list.map((r) => [r.game.id, region])) }));
  }

  async function save() {
    setError("");
    setNote("");
    setSaving(true);
    try {
      const { updated, skipped } = await api.fillRegions(Object.fromEntries(ready.map((r) => [r.game.id, choice(r)])));
      setNote(
        `Saved ${updated} ${updated === 1 ? "region" : "regions"}.` +
          (skipped ? ` ${skipped} skipped because the game changed in the meantime.` : ""),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the regions");
    } finally {
      await qc.invalidateQueries({ queryKey: ["missing-regions"] });
      for (const key of ["library", "game", "barcode-review"]) void qc.invalidateQueries({ queryKey: [key] });
      setSaving(false);
    }
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6">
      <Link to="/" className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← Games
      </Link>
      <h1 className="mt-4 text-2xl font-semibold tracking-tight">Missing regions</h1>
      <p className="mt-1 text-sm text-[#9aa3b2]">
        Games without a region. Where a barcode points to one, it is filled in below as a guess. Nothing changes until you
        save, and regions you already set are never replaced.
      </p>

      {missing.isLoading && <p className="mt-8 text-[#9aa3b2]">Loading…</p>}
      {missing.isError && <p className="mt-8 text-red-400">Could not load the games.</p>}
      {missing.data && rows.length === 0 && (
        <p className="mt-16 text-center text-lg text-[#e8eaef]">{note || "Every game has a region."}</p>
      )}

      {rows.length > 0 && (
        <>
          <div className="sticky top-0 z-10 mt-6 flex flex-wrap items-center gap-3 border-b border-[#2a2e38] bg-[#0e0f12] py-3">
            <select
              aria-label="Platform"
              value={selected}
              onChange={(e) => setPlatform(e.target.value)}
              className={select}
            >
              <option value="">All platforms ({rows.length})</option>
              {platforms.map(([name, n]) => (
                <option key={name} value={name}>
                  {name} ({n})
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={saving || ready.length === 0}
              onClick={save}
              className="rounded-lg bg-[#e2b14a] hover:bg-[#edc46c] px-3 py-2 text-sm font-medium text-[#111] disabled:opacity-40"
            >
              {saving ? "Saving…" : `Save ${ready.length} ${ready.length === 1 ? "region" : "regions"}`}
            </button>
            <p role="status" className="text-sm">
              {error ? <span className="text-red-400">{error}</span> : <span className="text-[#9aa3b2]">{note}</span>}
            </p>
          </div>
          <Group title="Guessed from the barcode" rows={guessed} choice={choice} onPick={pick} disabled={saving} />
          <Group title="No guess" rows={unknown} choice={choice} onPick={pick} disabled={saving} />
        </>
      )}
    </div>
  );
}

function Group({
  title,
  rows,
  choice,
  onPick,
  disabled,
}: {
  title: string;
  rows: (MissingRegion & { platform: string })[];
  choice: (r: MissingRegion) => Region | "";
  onPick: (rows: MissingRegion[], region: Region | "") => void;
  disabled: boolean;
}) {
  if (rows.length === 0) return null;
  const same = rows.every((r) => choice(r) === choice(rows[0])) ? choice(rows[0]) : "mixed";
  return (
    <section className="mt-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-medium">
          {title} <span className="text-sm text-[#9aa3b2]">{rows.length}</span>
        </h2>
        <label className="flex items-center gap-2 text-sm text-[#9aa3b2]">
          Set all {rows.length} to
          <RegionSelect value={same} disabled={disabled} onChange={(region) => onPick(rows, region)} />
        </label>
      </div>
      <ul className="mt-3 divide-y divide-[#2a2e38] rounded-xl border border-[#2a2e38]">
        {rows.map((r) => (
          <li key={r.game.id} className="flex items-center gap-3 px-3 py-2">
            <div className="h-14 w-11 shrink-0 overflow-hidden rounded bg-[#16181f]">
              {r.game.cover_url && (
                <img
                  src={r.game.cover_url}
                  alt=""
                  loading="lazy"
                  onError={(e) => (e.currentTarget.hidden = true)}
                  className="h-full w-full object-cover"
                />
              )}
            </div>
            <div className="min-w-0 flex-1">
              <Link to={`/item/${r.game.id}`} className="block truncate font-medium hover:text-[#e2b14a]">
                {r.game.title}
              </Link>
              <div className="truncate text-sm text-[#9aa3b2]">
                {[r.platform, r.game.edition, r.game.barcode].filter(Boolean).join(" · ")}
                {r.reason === "listing" && " · named in the shop listing"}
              </div>
            </div>
            <RegionSelect
              label={`Region of ${r.game.title}`}
              value={choice(r)}
              disabled={disabled}
              onChange={(region) => onPick([r], region)}
            />
          </li>
        ))}
      </ul>
    </section>
  );
}

function RegionSelect({
  value,
  label,
  disabled,
  onChange,
}: {
  value: Region | "" | "mixed";
  label?: string;
  disabled: boolean;
  onChange: (region: Region | "") => void;
}) {
  return (
    <select
      aria-label={label}
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value as Region | "")}
      className={`${select} shrink-0`}
    >
      {value === "mixed" && (
        <option value="mixed" disabled>
          Mixed
        </option>
      )}
      <option value="">Not set</option>
      {regions.map((r) => (
        <option key={r} value={r}>
          {regionNames[r]}
        </option>
      ))}
    </select>
  );
}

const select = "rounded-lg border border-[#6f7789] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef]";
