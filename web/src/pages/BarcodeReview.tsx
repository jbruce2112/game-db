import { type ReactNode, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { api } from "../api";
import { regionNames, versionLabel } from "../versions";
import type { BarcodeReview as Review, BarcodeSuggestion, Region, ReviewGame } from "../types";

type Entry = Review["entries"][number];

export default function BarcodeReview() {
  const qc = useQueryClient();
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const review = useQuery({
    queryKey: ["barcode-review"],
    queryFn: api.barcodeReview,
    refetchInterval: (q) => {
      const p = q.state.data?.progress;
      return p?.enabled && p.checked < p.total ? 15_000 : false;
    },
  });

  async function run(label: string, work: () => Promise<unknown>) {
    setError("");
    setBusy(label);
    try {
      await work();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong");
    } finally {
      await qc.invalidateQueries({ queryKey: ["barcode-review"] });
      void qc.invalidateQueries({ queryKey: ["library"] });
      void qc.invalidateQueries({ queryKey: ["game"] });
      setBusy("");
    }
  }

  const data = review.data;
  const fixes = data?.entries.filter((e) => e.suggestions.every((s) => s.kind !== "mismatch")) ?? [];
  const mismatches = data?.entries.filter((e) => e.suggestions.some((s) => s.kind === "mismatch")) ?? [];

  async function approveAll() {
    let changed = 0;
    for (const [i, e] of fixes.entries()) {
      setBusy(`Approving ${i + 1} of ${fixes.length}…`);
      try {
        await api.decideBarcode(e.game.id, { accept: e.suggestions });
      } catch (err) {
        // 404 and 409: the game was edited or deleted meanwhile.
        const status = (err as { status?: number }).status;
        if (status !== 409 && status !== 404) throw err;
        changed++;
      }
    }
    if (changed) setError(`${changed} skipped because the game changed in the meantime.`);
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6">
      <Link to="/" className="text-sm text-[#9aa3b2] hover:text-[#e2b14a]">
        ← Games
      </Link>
      <h1 className="mt-4 text-2xl font-semibold tracking-tight">Barcode fixes</h1>
      <p className="mt-1 text-sm text-[#9aa3b2]">
        Compares your games with what product catalogs call their barcodes, and with each other. It fills in blank
        editions and regions, and corrects titles that came from a shop and platforms that are spelled two ways. Nothing
        changes until you approve it.
      </p>

      {review.isLoading && <p className="mt-8 text-[#9aa3b2]">Loading…</p>}
      {review.isError && <p className="mt-8 text-red-400">Could not load the suggestions.</p>}
      {data && (
        <>
          <Progress
            progress={data.progress}
            disabled={!!busy}
            onToggle={(on) => run("Saving…", () => api.setBarcodeChecks(on))}
          />
          <p role="status" className="mt-3 min-h-5 text-sm">
            {error ? <span className="text-red-400">{error}</span> : <span className="text-[#9aa3b2]">{busy}</span>}
          </p>

          <Section
            title="Suggested changes"
            count={fixes.length}
            action={
              fixes.length > 1 && (
                <button
                  type="button"
                  disabled={!!busy}
                  onClick={() => {
                    if (confirm(`Approve the suggestions for all ${fixes.length} games?`)) void run("Approving…", approveAll);
                  }}
                  className={secondary}
                >
                  Approve all
                </button>
              )
            }
          >
            {fixes.length === 0 && <Empty>No suggestions right now.</Empty>}
            {fixes.map((e) => (
              <FixRow
                key={`${e.game.id}:${e.suggestions.map((s) => s.value).join("|")}`}
                entry={e}
                disabled={!!busy}
                onDecide={(accept, dismiss) => run("Saving…", () => api.decideBarcode(e.game.id, { accept, dismiss }))}
              />
            ))}
          </Section>

          {mismatches.length > 0 && (
            <Section title="Possible wrong matches" count={mismatches.length}>
              {mismatches.map((e) => (
                <Row key={e.game.id} game={e.game}>
                  <p className="mt-1 text-sm text-[#e8eaef]">
                    {e.suggestions[0].reason === "platform"
                      ? "The barcode is listed for another console: "
                      : "The barcode is listed as another game: "}
                    <span className="text-[#e2b14a]">{e.product_title}</span>
                  </p>
                  <div className="mt-3 flex flex-wrap gap-2">
                    <Link to={`/item/${e.game.id}`} className={primary}>
                      Edit game
                    </Link>
                    <button
                      type="button"
                      disabled={!!busy}
                      onClick={() => run("Saving…", () => api.decideBarcode(e.game.id, { dismiss: e.suggestions }))}
                      className={secondary}
                    >
                      My game is right
                    </button>
                  </div>
                </Row>
              ))}
            </Section>
          )}

          <GameList title="No barcode" games={data.no_barcode} hint="Scan or type a barcode on the game's page to check it." />
          <GameList title="Barcode not in the catalogs" games={data.not_found} hint="These have to be filled in by hand." />
        </>
      )}
    </div>
  );
}

function Progress({
  progress: p,
  disabled,
  onToggle,
}: {
  progress: Review["progress"];
  disabled: boolean;
  onToggle: (on: boolean) => void;
}) {
  const left = p.total - p.checked;
  let state: string;
  if (p.total === 0) state = "None of your games has a barcode yet.";
  else if (left === 0) state = "All barcodes are checked.";
  else if (!p.enabled) {
    const days = Math.ceil(left / 80);
    state = `The free catalog allows about 80 lookups a day, so the rest takes ${days === 1 ? "up to a day" : `about ${days} days`} in the background.`;
  } else if (p.wait_until) {
    const at = new Date(p.wait_until).toLocaleString(undefined, { weekday: "short", hour: "numeric", minute: "2-digit" });
    state = p.error ? `${p.error} Trying again ${at}.` : `Reached the catalog's limit. Continues ${at}.`;
  } else state = "Checking in the background. You can leave this page.";
  return (
    <div className="mt-6 rounded-lg border border-[#2a2e38] bg-[#16181f] p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="text-sm text-[#e8eaef]">
          {p.checked} of {p.total} barcodes checked
        </div>
        {(left > 0 || p.enabled) && p.total > 0 && (
          <button
            type="button"
            disabled={disabled}
            onClick={() => onToggle(!p.enabled)}
            className={p.enabled ? secondary : primary}
          >
            {p.enabled ? (left > 0 ? "Pause" : "Stop checking new games") : p.checked > 0 ? "Continue" : "Start"}
          </button>
        )}
      </div>
      <div
        role="progressbar"
        aria-label="Barcodes checked"
        aria-valuenow={p.checked}
        aria-valuemax={p.total}
        className="mt-3 h-2 overflow-hidden rounded bg-[#2a2e38]"
      >
        <div className="h-full bg-[#e2b14a]" style={{ width: `${p.total ? (p.checked / p.total) * 100 : 0}%` }} />
      </div>
      <p className="mt-2 text-sm text-[#9aa3b2]">{state}</p>
    </div>
  );
}

function FixRow({
  entry,
  disabled,
  onDecide,
}: {
  entry: Entry;
  disabled: boolean;
  onDecide: (accept: BarcodeSuggestion[], dismiss: BarcodeSuggestion[]) => void;
}) {
  const [off, setOff] = useState<string[]>([]);
  const accept = entry.suggestions.filter((s) => !off.includes(s.kind));
  const dismiss = entry.suggestions.filter((s) => off.includes(s.kind));
  return (
    <Row game={entry.game}>
      <div className="mt-2 space-y-1">
        {entry.suggestions.map((s) => (
          <label key={s.kind} className="flex items-start gap-2 text-sm text-[#e8eaef]">
            <input
              type="checkbox"
              checked={!off.includes(s.kind)}
              onChange={(e) => setOff(e.target.checked ? off.filter((k) => k !== s.kind) : [...off, s.kind])}
              className="mt-1 accent-[#e2b14a]"
            />
            <span>
              {fieldNames[s.kind]}:{" "}
              <span className="text-[#e2b14a]">
                {s.kind === "region" ? (regionNames[s.value as Region] ?? s.value) : s.value}
              </span>
              {s.reason === "barcode" && <span className="text-[#9aa3b2]"> (a guess from the barcode's number)</span>}
            </span>
          </label>
        ))}
      </div>
      {entry.product_title && <p className="mt-2 text-xs text-[#9aa3b2]">Listed as “{entry.product_title}”</p>}
      <div className="mt-3 flex flex-wrap gap-2">
        <button
          type="button"
          disabled={disabled || accept.length === 0}
          onClick={() => onDecide(accept, dismiss)}
          className={primary}
        >
          Approve
        </button>
        <button type="button" disabled={disabled} onClick={() => onDecide([], entry.suggestions)} className={secondary}>
          Dismiss
        </button>
      </div>
    </Row>
  );
}

function Row({ game, children }: { game: ReviewGame; children: ReactNode }) {
  const version = versionLabel(game);
  return (
    <li className="flex gap-4 rounded-lg border border-[#2a2e38] bg-[#16181f] p-3">
      <div className="h-24 w-18 shrink-0 overflow-hidden rounded bg-[#0e0f12]">
        {game.cover_url && <img src={game.cover_url} alt="" loading="lazy" onError={(e) => (e.currentTarget.hidden = true)} className="h-full w-full object-cover" />}
      </div>
      <div className="min-w-0 flex-1">
        <Link to={`/item/${game.id}`} className="font-medium text-[#e8eaef] hover:text-[#e2b14a]">
          {game.title}
        </Link>
        <div className="text-sm text-[#9aa3b2]">
          {game.platform}
          {version && ` · ${version}`}
          {game.barcode && ` · ${game.barcode}`}
        </div>
        {children}
      </div>
    </li>
  );
}

function Section({
  title,
  count,
  action,
  children,
}: {
  title: string;
  count: number;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="mt-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-lg font-medium">
          {title} <span className="text-sm text-[#9aa3b2]">{count}</span>
        </h2>
        {action}
      </div>
      <ul className="mt-3 space-y-3">{children}</ul>
    </section>
  );
}

function GameList({ title, games, hint }: { title: string; games: ReviewGame[]; hint: string }) {
  if (games.length === 0) return null;
  return (
    <details className="mt-6 rounded-lg border border-[#2a2e38] p-3">
      <summary className="cursor-pointer text-lg font-medium">
        {title} <span className="text-sm text-[#9aa3b2]">{games.length}</span>
      </summary>
      <p className="mt-2 text-sm text-[#9aa3b2]">{hint}</p>
      <ul className="mt-2 divide-y divide-[#2a2e38]">
        {games.map((g) => (
          <li key={g.id}>
            <Link to={`/item/${g.id}`} className="flex flex-wrap justify-between gap-x-4 py-2 text-sm hover:text-[#e2b14a]">
              <span>{g.title}</span>
              <span className="text-[#9aa3b2]">{[g.platform, versionLabel(g), g.barcode].filter(Boolean).join(" · ")}</span>
            </Link>
          </li>
        ))}
      </ul>
    </details>
  );
}

function Empty({ children }: { children: ReactNode }) {
  return <li className="text-sm text-[#9aa3b2]">{children}</li>;
}

const fieldNames: Record<BarcodeSuggestion["kind"], string> = {
  title: "Title",
  platform: "Platform",
  edition: "Edition",
  region: "Region",
  mismatch: "Listed as",
};

const primary = "rounded-lg bg-[#e2b14a] hover:bg-[#edc46c] px-3 py-1.5 text-sm font-medium text-[#111] disabled:opacity-40";
const secondary =
  "rounded-lg border border-[#6f7789] px-3 py-1.5 text-sm text-[#e8eaef] hover:border-[#e2b14a] disabled:opacity-40";
