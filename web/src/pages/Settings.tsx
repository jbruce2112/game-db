import { type ReactNode, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import { accents, useAccent } from "../accent";
import { type CoverArt, api } from "../api";
import { useCoverArt } from "../coverArt";
import { type LibraryInfo, libraryList } from "../libraries";

export default function Settings() {
  const [accent, setAccent] = useAccent();
  const [coverArt, setCoverArt] = useCoverArt();
  const me = useQuery({ queryKey: ["me"], queryFn: api.me });
  const games = useQuery({ queryKey: ["library", "game", "title"], queryFn: () => api.library({ kind: "game", sort: "title" }) });
  const noRegion = games.data?.items.filter((i) => !i.region).length ?? 0;
  const qc = useQueryClient();
  const nav = useNavigate();

  async function signOut() {
    await api.logout();
    await qc.invalidateQueries({ queryKey: ["me"] });
    nav("/login");
  }

  return (
    <div className="mx-auto max-w-3xl px-4 py-8 sm:px-6">
      <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>

      <Group title="Appearance" note="Kept in this browser.">
        <Row label="Main color">
          <div role="radiogroup" aria-label="Main color" className="flex flex-wrap gap-2.5">
            {accents.map((a) => (
              <button
                key={a.id}
                type="button"
                role="radio"
                aria-checked={accent === a.id}
                aria-label={a.name}
                title={a.name}
                onClick={() => setAccent(a.id)}
                style={{ backgroundColor: a.color }}
                className={`size-7 rounded-full ring-offset-2 ring-offset-panel ${accent === a.id ? "ring-2 ring-ink" : "hover:ring-2 hover:ring-edge"}`}
              />
            ))}
          </div>
        </Row>
        <Row
          label="Game covers"
          hint={
            me.data && !me.data.box_art_configured && coverArt === "box"
              ? "Box art is turned off on the server."
              : "Boxes are the fronts of each copy's region. Posters are IGDB's art."
          }
        >
          <select value={coverArt} onChange={(e) => setCoverArt(e.target.value as CoverArt)} aria-label="Game covers" className="field">
            <option value="box">Boxes</option>
            <option value="poster">Posters</option>
          </select>
        </Row>
      </Group>

      <Group title="Tidy up games">
        <Row label="Barcode fixes" hint="Finds missing editions and regions, shop titles, and wrong barcodes.">
          <Link to="/barcode-review" className="btn">
            Open
          </Link>
        </Row>
        <Row label="Missing regions" hint={games.data && (noRegion ? `${noRegion} ${noRegion === 1 ? "game has" : "games have"} no region.` : "Every game has a region.")}>
          {noRegion > 0 && (
            <Link to="/missing-regions" className="btn">
              Open
            </Link>
          )}
        </Row>
      </Group>

      <Group title="Import and export" note="A CSV file you import replaces everything in that library.">
        {libraryList.map((lib) => (
          <LibraryFiles key={lib.kind} lib={lib} />
        ))}
      </Group>

      {me.data && (
        <Group title="Lookups" note="Turned on with keys on the server. The README says how to get them.">
          <Row label="Game search">{onOff(me.data.igdb_configured)}</Row>
          <Row label="Movie search">{onOff(me.data.tmdb_configured)}</Row>
          <Row label="Game prices">{onOff(me.data.prices_configured)}</Row>
        </Group>
      )}

      <Group title="Storage">
        <Backups />
        <CacheClear />
      </Group>

      <button type="button" onClick={signOut} className="btn mt-10">
        Sign out
      </button>
    </div>
  );
}

const onOff = (on?: boolean) => <span className={`text-sm ${on ? "text-accent" : "text-muted"}`}>{on ? "On" : "Off"}</span>;

function Group({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <section className="mt-10">
      <h2 className="font-medium">{title}</h2>
      <div className="mt-3 divide-y divide-line rounded-xl bg-panel px-4">{children}</div>
      {note && <p className="mt-2 px-4 text-xs text-muted">{note}</p>}
    </section>
  );
}

function Row({ label, hint, children }: { label: string; hint?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex min-h-14 flex-wrap items-center justify-between gap-x-6 gap-y-3 py-3">
      <div className="min-w-0 flex-1 basis-48">
        <div className="text-sm">{label}</div>
        {hint && <div className="mt-0.5 text-xs text-muted">{hint}</div>}
      </div>
      {children}
    </div>
  );
}

function LibraryFiles({ lib }: { lib: LibraryInfo }) {
  const qc = useQueryClient();
  const file = useRef<HTMLInputElement>(null);
  const items = useQuery({ queryKey: ["library", lib.kind, "title"], queryFn: () => api.library({ kind: lib.kind, sort: "title" }) });
  const count = items.data?.items.length;
  const load = useMutation({
    mutationFn: (csv: File) => api.importCSV(lib.kind, csv),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["library"] }),
  });
  return (
    <Row
      label={lib.name}
      hint={
        load.isPending ? (
          "Importing…"
        ) : load.error ? (
          <span className="text-red-400">{load.error.message}</span>
        ) : load.data ? (
          `Imported ${load.data.imported}.`
        ) : (
          count != null && `${count} ${count === 1 ? lib.item : lib.items}`
        )
      }
    >
      <div className="flex gap-2">
        <button type="button" disabled={!count} onClick={() => api.exportCSV({ kind: lib.kind, q: "", platform: "", region: "", sort: "title" })} className="btn">
          Export
        </button>
        <button type="button" disabled={load.isPending} onClick={() => file.current?.click()} className="btn">
          Import…
        </button>
      </div>
      <input
        ref={file}
        type="file"
        accept=".csv,text/csv"
        aria-label={`CSV file for ${lib.name}`}
        className="hidden"
        onChange={(e) => {
          const csv = e.target.files?.[0];
          e.target.value = "";
          if (!csv) return;
          if (confirm(`Import replaces all your ${lib.items} with this CSV. Your other libraries stay as they are. This cannot be undone. Continue?`)) {
            load.mutate(csv);
          }
        }}
      />
    </Row>
  );
}

function Backups() {
  const { data, isError } = useQuery({ queryKey: ["backups"], queryFn: api.backups });
  const last = data?.last_at ? new Date(data.last_at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : null;
  return (
    <Row
      label="Backups"
      hint={
        <>
          The server backs up the library and its covers every day.
          {data?.error && <span className="block text-red-400">The latest backup failed: {data.error}. The server tries again every hour.</span>}
          {isError && <span className="block text-red-400">Could not check the backups.</span>}
        </>
      }
    >
      {data && <span className="text-sm text-muted">{last ? `Last: ${last}` : "No backup yet"}</span>}
    </Row>
  );
}

function CacheClear() {
  const qc = useQueryClient();
  const [asked, setAsked] = useState(false);
  const clear = useMutation({
    mutationFn: api.clearCache,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["library"] }),
    onSettled: () => setAsked(false),
  });
  return (
    <Row
      label="Cached covers and prices"
      hint={
        clear.error ? (
          <span className="text-red-400">{clear.error.message}</span>
        ) : clear.data ? (
          `Cleared ${clear.data.covers} covers, ${clear.data.prices} prices and ${clear.data.barcodes} barcode lookups.`
        ) : (
          "They download again after clearing. Your shelves, notes, and your own prices and pictures stay."
        )
      }
    >
      {asked ? (
        <div className="flex gap-2">
          <button type="button" disabled={clear.isPending} onClick={() => clear.mutate()} className="btn text-red-400">
            {clear.isPending ? "Clearing…" : "Clear them"}
          </button>
          <button type="button" disabled={clear.isPending} onClick={() => setAsked(false)} className="btn">
            Cancel
          </button>
        </div>
      ) : (
        <button type="button" onClick={() => setAsked(true)} className="btn">
          Clear…
        </button>
      )}
    </Row>
  );
}
