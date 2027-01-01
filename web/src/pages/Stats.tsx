import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { api, formatUSD, valueCents } from "../api";
import { type LibraryInfo, capitalized } from "../libraries";
import { unifyPlatforms } from "../versions";
import type { LibraryItem } from "../types";

const regionLabels: Record<string, string> = {
  us: "USA",
  eu: "Europe",
  jp: "Japan",
  au: "Australia",
  other: "Other",
};

const completenessOrder = ["cib", "loose", "new", "unknown"] as const;
const completenessLabels: Record<string, string> = {
  cib: "CIB",
  loose: "Loose",
  new: "New",
  unknown: "Unknown",
};

export default function Stats({ lib: info }: { lib: LibraryInfo }) {
  const isGames = info.kind === "game";
  const format = info.format.toLowerCase();
  const lib = useQuery({
    queryKey: ["library", info.kind, "title"],
    queryFn: () => api.library({ kind: info.kind, sort: "title" }),
  });
  const items = useMemo(() => unifyPlatforms(lib.data?.items ?? []), [lib.data]);
  const stats = useMemo(() => buildStats(items), [items]);
  const [yearPlatform, setYearPlatform] = useState("");
  const [cumulativePlatform, setCumulativePlatform] = useState("");
  const yearRows = useMemo(() => countsByYear(items, yearPlatform), [items, yearPlatform]);
  const cumulativeRows = useMemo(
    () => cumulative(countsByYear(items, cumulativePlatform)),
    [items, cumulativePlatform],
  );

  return (
    <div className="mx-auto max-w-5xl px-4 py-8 sm:px-6">
      <h1 className="text-2xl font-semibold tracking-tight">Statistics</h1>
      <p className="mt-1 text-sm text-muted">
        {lib.isLoading ? "Loading…" : `${stats.total} ${stats.total === 1 ? info.item : info.items} on the shelf`}
      </p>

      {lib.isError && <p className="mt-10 text-red-400">Could not load library.</p>}

      {!lib.isLoading && stats.total === 0 && (
        <p className="mt-16 text-center text-muted">Nothing on the shelf yet.</p>
      )}

      {stats.total > 0 && (
        <div className="mt-6 space-y-12">
          <div>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <Hero label={capitalized(info.items)} value={stats.total} />
              <Hero label={info.formats} value={stats.platforms.length} />
              {stats.shelfCents != null && (
                <>
                  <Hero label="Shelf value" value={formatUSD(stats.shelfCents) ?? "—"} />
                  <Hero label="Median price" value={formatUSD(stats.medianCents) ?? "—"} />
                </>
              )}
            </div>
            <p className="mt-3 text-xs text-muted">
              {pct(stats.withCover, stats.total)} have a cover, {pct(stats.withBarcode, stats.total)} a barcode and{" "}
              {pct(stats.priced, stats.total)} a price.
              {stats.priced > 0 &&
                (isGames
                  ? " Prices are your own where entered, otherwise eBay asking prices. Completeness “unknown” uses the CIB price when there is one."
                  : " Prices are the ones you entered.")}
            </p>
          </div>

          <div className="grid gap-x-8 gap-y-12 lg:grid-cols-2">
            <YearSection
              title="Added by year"
              footer="Copies added in each year. Empty years are shown as zero."
              filterLabel={`Filter added-by-year chart by ${format}`}
              allLabel={`All ${info.formats.toLowerCase()}`}
              platforms={stats.platforms.map((p) => p.name)}
              platform={yearPlatform}
              onPlatform={setYearPlatform}
              rows={yearRows}
            />
            <YearSection
              title="Shelf size"
              footer="Running total of copies on the shelf by the end of each year."
              filterLabel={`Filter shelf-size chart by ${format}`}
              allLabel={`All ${info.formats.toLowerCase()}`}
              platforms={stats.platforms.map((p) => p.name)}
              platform={cumulativePlatform}
              onPlatform={setCumulativePlatform}
              rows={cumulativeRows}
            />
            <Section title={info.formats} rows={stats.platforms} total={stats.total} />
            {stats.shelfCents != null && (
              <MoneySection title={`Value by ${format}`} rows={stats.valueByPlatform} totalCents={stats.shelfCents} />
            )}
            {stats.shelfCents != null && <Ranked title="Most expensive" rows={stats.mostExpensive} />}
            <div className="space-y-12">
              <Section
                title="Region"
                rows={stats.regions.map((r) => ({ ...r, to: `${info.path}?region=${r.key}` }))}
                total={stats.total}
              />
              {isGames && <Section title="Completeness" rows={stats.completeness} total={stats.total} />}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function YearSection({
  title,
  footer,
  filterLabel,
  allLabel,
  platforms,
  platform,
  onPlatform,
  rows,
}: {
  title: string;
  footer: string;
  filterLabel: string;
  allLabel: string;
  platforms: string[];
  platform: string;
  onPlatform: (value: string) => void;
  rows: { year: number; count: number }[];
}) {
  return (
    <section>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-medium">{title}</h2>
        <select
          value={platform}
          onChange={(e) => onPlatform(e.target.value)}
          className="field"
          aria-label={filterLabel}
        >
          <option value="">{allLabel}</option>
          {platforms.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
      </div>
      {rows.length === 0 ? (
        <p className="mt-3 text-sm text-muted">No added dates to chart.</p>
      ) : (
        <>
          <YearChart rows={rows} />
          <p className="mt-2 text-xs text-muted">{footer}</p>
        </>
      )}
    </section>
  );
}

function YearChart({ rows }: { rows: { year: number; count: number }[] }) {
  const w = 480;
  const h = 200;
  const padL = 34;
  const padR = 16;
  const padT = 16;
  const padB = 30;
  const max = Math.max(...rows.map((r) => r.count), 1);
  const innerW = w - padL - padR;
  const innerH = h - padT - padB;
  const xAt = (i: number) => (rows.length === 1 ? padL + innerW / 2 : padL + (i / (rows.length - 1)) * innerW);
  const yAt = (count: number) => padT + innerH - (count / max) * innerH;
  const points = rows.map((row, i) => `${xAt(i)},${yAt(row.count)}`).join(" ");
  const labelEvery = rows.length > 8 ? Math.ceil(rows.length / 8) : 1;
  return (
    <svg
      viewBox={`0 0 ${w} ${h}`}
      className="mt-3 w-full overflow-visible rounded-xl bg-panel"
      role="img"
      aria-label={rows.map((r) => `${r.year}: ${r.count}`).join(", ")}
    >
      <line x1={padL} y1={padT} x2={padL} y2={h - padB} stroke="var(--color-line)" />
      <line x1={padL} y1={h - padB} x2={w - padR} y2={h - padB} stroke="var(--color-line)" />
      <text x={10} y={padT + 4} fill="var(--color-muted)" fontSize="11">
        {max}
      </text>
      <text x={10} y={h - padB} fill="var(--color-muted)" fontSize="11">
        0
      </text>
      <polyline fill="none" stroke="var(--color-accent)" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" points={points} />
      {rows.map((row, i) => (
        <g key={row.year}>
          <circle cx={xAt(i)} cy={yAt(row.count)} r="3.5" fill="var(--color-accent)" />
          {i % labelEvery === 0 && (
            <text x={xAt(i)} y={h - 10} textAnchor="middle" fill="var(--color-muted)" fontSize="11">
              {row.year}
            </text>
          )}
        </g>
      ))}
    </svg>
  );
}

function Hero({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="rounded-xl bg-panel px-4 py-3">
      <div className="truncate text-2xl font-semibold tabular-nums">{value}</div>
      <div className="mt-1 truncate text-xs text-muted">{label}</div>
    </div>
  );
}

function Section({
  title,
  rows,
  total,
}: {
  title: string;
  /** With `to`, the name links to the items it counts. */
  rows: { name: string; count: number; to?: string }[];
  total: number;
}) {
  return (
    <section>
      <h2 className="font-medium">{title}</h2>
      <ul className="mt-3 space-y-2">
        {rows.map((row) => (
          <li key={row.name}>
            <div className="flex items-baseline justify-between gap-3 text-sm">
              {row.to ? (
                <Link to={row.to} className="truncate underline decoration-line underline-offset-4 hover:text-accent">
                  {row.name}
                </Link>
              ) : (
                <span className="truncate">{row.name}</span>
              )}
              <span className="shrink-0 tabular-nums text-muted">
                {row.count}
                <span className="ml-2 text-xs">{pct(row.count, total)}</span>
              </span>
            </div>
            <Bar share={total ? row.count / total : 0} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function MoneySection({
  title,
  rows,
  totalCents,
}: {
  title: string;
  rows: { name: string; cents: number }[];
  totalCents: number;
}) {
  return (
    <section>
      <h2 className="font-medium">{title}</h2>
      <ul className="mt-3 space-y-2">
        {rows.map((row) => (
          <li key={row.name}>
            <div className="flex items-baseline justify-between gap-3 text-sm">
              <span className="truncate">{row.name}</span>
              <span className="shrink-0 tabular-nums text-muted">
                {formatUSD(row.cents)}
                <span className="ml-2 text-xs">{pct(row.cents, totalCents)}</span>
              </span>
            </div>
            <Bar share={totalCents ? row.cents / totalCents : 0} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function Ranked({
  title,
  rows,
}: {
  title: string;
  rows: { id: string; title: string; platform: string; cents: number }[];
}) {
  return (
    <section>
      <h2 className="font-medium">{title}</h2>
      <ol className="mt-3 divide-y divide-line overflow-hidden rounded-xl border border-line">
        {rows.map((row, i) => (
          <li key={row.id}>
            <Link to={`/item/${row.id}`} className="flex items-baseline gap-3 px-3 py-2 hover:bg-panel">
              <span className="w-5 shrink-0 tabular-nums text-xs text-muted">{i + 1}</span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm">{row.title}</span>
                <span className="block truncate text-xs text-muted">{row.platform}</span>
              </span>
              <span className="shrink-0 tabular-nums text-sm text-accent">{formatUSD(row.cents)}</span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}

function Bar({ share }: { share: number }) {
  return (
    <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-line">
      <div
        className="h-full rounded-full bg-accent"
        style={{ width: `${Math.min(Math.max(share, 0), 1) * 100}%` }}
      />
    </div>
  );
}

function pct(n: number, total: number) {
  if (!total) return "0%";
  return `${Math.round((n / total) * 100)}%`;
}

function median(values: number[]) {
  if (!values.length) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  if (sorted.length % 2 === 1) return sorted[mid];
  return Math.round((sorted[mid - 1] + sorted[mid]) / 2);
}

export function buildStats(items: LibraryItem[]) {
  const live = items.filter((item) => !item.deleted_at);
  const total = live.length;
  const platforms = countBy(live, (i) => i.platform);
  const regionMap = new Map<string, number>();
  const completeMap = new Map<string, number>();
  const platValue = new Map<string, number>();
  const pricedRows: { id: string; title: string; platform: string; cents: number }[] = [];
  let withBarcode = 0;
  let withCover = 0;
  for (const item of live) {
    const region = item.region && regionLabels[item.region] ? item.region : "";
    regionMap.set(region, (regionMap.get(region) ?? 0) + 1);
    const c = completenessLabels[item.completeness] ? item.completeness : "unknown";
    completeMap.set(c, (completeMap.get(c) ?? 0) + 1);
    if (item.barcode) withBarcode += 1;
    if (item.cover_id || item.cover_url) withCover += 1;
    const cents = valueCents(item);
    if (cents != null) {
      platValue.set(item.platform, (platValue.get(item.platform) ?? 0) + cents);
      pricedRows.push({ id: item.id, title: item.title, platform: item.platform, cents });
    }
  }
  const regionOrder = ["us", "eu", "jp", "au", "other", ""];
  const shelfCents = pricedRows.length ? pricedRows.reduce((s, r) => s + r.cents, 0) : null;
  return {
    total,
    withBarcode,
    withCover,
    priced: pricedRows.length,
    shelfCents,
    medianCents: median(pricedRows.map((r) => r.cents)),
    highest: pricedRows.slice().sort((a, b) => b.cents - a.cents || a.title.localeCompare(b.title))[0] ?? null,
    platforms: platforms.sort((a, b) => b.count - a.count || a.name.localeCompare(b.name)),
    regions: regionOrder
      .filter((k) => regionMap.has(k))
      .map((k) => ({ key: k || "unset", name: k ? regionLabels[k] : "Unset", count: regionMap.get(k) ?? 0 })),
    completeness: completenessOrder
      .filter((k) => completeMap.has(k))
      .map((k) => ({ name: completenessLabels[k], count: completeMap.get(k) ?? 0 })),
    valueByPlatform: [...platValue.entries()]
      .filter(([, cents]) => cents > 0)
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .map(([name, cents]) => ({ name, cents })),
    mostExpensive: pricedRows
      .slice()
      .sort((a, b) => b.cents - a.cents || a.title.localeCompare(b.title))
      .slice(0, 10),
  };
}

export function countsByYear(items: LibraryItem[], platform = "") {
  const live = items.filter((item) => !item.deleted_at);
  const filtered = platform ? live.filter((item) => item.platform === platform) : live;
  const map = new Map<number, number>();
  for (const item of filtered) {
    const y = yearOf(item.created_at);
    if (y == null) continue;
    map.set(y, (map.get(y) ?? 0) + 1);
  }
  if (map.size === 0) return [];
  const years = [...map.keys()];
  const minY = Math.min(...years);
  const maxY = Math.max(...years);
  const rows: { year: number; count: number }[] = [];
  for (let y = minY; y <= maxY; y++) {
    rows.push({ year: y, count: map.get(y) ?? 0 });
  }
  return rows;
}

export function cumulative(rows: { year: number; count: number }[]) {
  let sum = 0;
  return rows.map((row) => {
    sum += row.count;
    return { year: row.year, count: sum };
  });
}

function yearOf(iso: string) {
  if (!iso || iso.length < 4) return null;
  const y = Number(iso.slice(0, 4));
  if (!Number.isInteger(y) || y < 1970 || y > 2100) return null;
  return y;
}

function countBy(items: LibraryItem[], key: (i: LibraryItem) => string) {
  const map = new Map<string, number>();
  for (const item of items) {
    const k = key(item);
    map.set(k, (map.get(k) ?? 0) + 1);
  }
  return [...map.entries()].map(([name, count]) => ({ name, count }));
}
