import { FormEvent, useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { api, hintedPlatform } from "../api";
import BarcodeScanner, { canScanBarcode } from "../BarcodeScanner";
import { EditionInput, VersionPicker, addCopy, ownedLabel, regionNames, useVersions } from "../versions";
import type { Completeness, LibraryItem, Region, SearchGame } from "../types";

export default function AddGame({ igdb }: { igdb: boolean }) {
  const [tab, setTab] = useState<"search" | "barcode" | "manual">(igdb ? "search" : "barcode");
  const [session, setSession] = useState({ count: 0, last: "" });

  const [params, setParams] = useSearchParams();
  const versionOf = params.get("version_of");

  function noteAdded(name: string) {
    setSession((s) => ({ count: s.count + 1, last: name }));
  }

  return (
    <div className="mx-auto max-w-3xl px-4 py-8 sm:px-6">
      <h1 className="text-2xl font-semibold tracking-tight">Add game</h1>
      {session.last && (
        <p className="mt-3 text-sm text-accent">
          Added {session.last}
          {session.count > 1 ? ` · ${session.count} this session` : ""}
        </p>
      )}
      {versionOf ? (
        <AddVersion key={versionOf} id={versionOf} igdb={igdb} onAdded={noteAdded} onCancel={() => setParams({})} />
      ) : (
        <>
          <div className="mt-4 flex gap-2">
            <button
              disabled={!igdb}
              onClick={() => setTab("search")}
              className={`chip ${tab === "search" ? "chip-on" : ""}`}
            >
              Search
            </button>
            <button
              onClick={() => setTab("barcode")}
              className={`chip ${tab === "barcode" ? "chip-on" : ""}`}
            >
              Barcode
            </button>
            <button
              onClick={() => setTab("manual")}
              className={`chip ${tab === "manual" ? "chip-on" : ""}`}
            >
              Manual
            </button>
          </div>
          {!igdb && (
            <p className="mt-3 text-sm text-muted">
              Set IGDB_CLIENT_ID and IGDB_CLIENT_SECRET on the server to enable search. Barcode lookup still
              fills a product title when the catalog knows the UPC.
            </p>
          )}
          <div className="mt-6">
            {tab === "search" && igdb ? (
              <SearchAdd onAdded={noteAdded} />
            ) : tab === "barcode" ? (
              <BarcodeAdd igdb={igdb} onAdded={noteAdded} />
            ) : (
              <ManualAdd onAdded={noteAdded} />
            )}
          </div>
        </>
      )}
    </div>
  );
}

/** Starts from a copy already on the shelf, so only the version is left to fill in. */
function AddVersion({
  id,
  igdb,
  onAdded,
  onCancel,
}: {
  id: string;
  igdb: boolean;
  onAdded: (name: string) => void;
  onCancel: () => void;
}) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["game", id], queryFn: () => api.get(id) });
  if (q.isLoading) return <p className="mt-6 text-muted">Loading…</p>;
  if (q.isError || !q.data) return <p className="mt-6 text-red-400">Not found.</p>;
  const item = q.data;

  async function added(name: string) {
    await qc.invalidateQueries({ queryKey: ["library"] });
    onAdded(name);
    onCancel();
  }

  return (
    <div className="mt-6">
      <p className="mb-3 text-sm text-muted">Add another version of a game you own.</p>
      {igdb && item.igdb_game_id ? (
        <ConfirmIGDB game={gameFromItem(item)} title={item.title} platform={item.platform} edition="" onCancel={onCancel} onAdded={added} askBarcode />
      ) : (
        <ManualAdd
          initialTitle={item.title}
          initialPlatform={item.platform}
          onCancel={onCancel}
          onAdded={added}
        />
      )}
    </div>
  );
}

function gameFromItem(item: LibraryItem): SearchGame {
  return {
    igdb_id: item.igdb_game_id!,
    name: item.title,
    summary: "",
    cover_url: item.cover_url,
    first_release_date: null,
    platforms: item.igdb_platform_id ? [{ id: item.igdb_platform_id, name: item.platform }] : [],
  };
}

function SearchAdd({ onAdded }: { onAdded: (name: string) => void }) {
  const [q, setQ] = useState("");
  const [platformId, setPlatformId] = useState(0);
  const [submitted, setSubmitted] = useState<{ q: string; platformId: number } | null>(null);
  const qc = useQueryClient();
  const platforms = useQuery({
    queryKey: ["platforms"],
    queryFn: api.platforms,
  });
  const search = useQuery({
    queryKey: ["search", submitted?.q, submitted?.platformId],
    queryFn: () => api.search(submitted!.q, submitted!.platformId || undefined),
    enabled: !!submitted?.q,
  });
  const [picked, setPicked] = useState<SearchGame | null>(null);

  return (
    <div>
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const title = q.trim();
          if (!title) return;
          setSubmitted({ q: title, platformId });
          setPicked(null);
        }}
      >
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Title"
          autoFocus
          className="min-w-48 flex-1 field"
        />
        <select
          value={platformId}
          onChange={(e) => setPlatformId(Number(e.target.value))}
          className="min-w-44 field"
          aria-label="Platform"
        >
          <option value={0}>All platforms</option>
          {(platforms.data?.platforms ?? []).map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
        <button className="btn-primary">
          Search
        </button>
      </form>
      {platforms.isError && (
        <p className="mt-2 text-xs text-muted">Could not load the platform list. Search still works for all platforms.</p>
      )}
      {search.isLoading && <p className="mt-4 text-muted">Searching…</p>}
      {search.isError && <p className="mt-4 text-red-400">Search failed.</p>}
      {search.isSuccess && !picked && (search.data.games ?? []).length === 0 && (
        <p className="mt-4 text-muted">No matches{submitted?.platformId ? " for that platform" : ""}.</p>
      )}
      {!picked && (
        <ul className="mt-4 space-y-2">
          {(search.data?.games ?? []).map((g) => (
            <li key={g.igdb_id}>
              <button
                onClick={() => setPicked(g)}
                className="flex w-full items-center gap-3 rounded-lg border border-line bg-panel p-2 text-left hover:border-accent"
              >
                <div className="h-16 w-12 overflow-hidden rounded bg-bg">
                  {g.cover_url ? (
                    <img src={g.cover_url} alt="" className="h-full w-full object-cover" />
                  ) : null}
                </div>
                <div>
                  <div className="font-medium">{g.name}</div>
                  <div className="text-xs text-muted">
                    {g.platforms.map((p) => p.name).join(", ") || "No platforms"}
                  </div>
                </div>
              </button>
            </li>
          ))}
        </ul>
      )}
      {picked && (
        <ConfirmIGDB
          game={picked}
          preferredPlatformId={submitted?.platformId || undefined}
          onCancel={() => setPicked(null)}
          onAdded={async (name) => {
            await qc.invalidateQueries({ queryKey: ["library"] });
            setQ("");
            setSubmitted(null);
            setPicked(null);
            onAdded(name);
          }}
        />
      )}
    </div>
  );
}

function hintPlatformId(game: SearchGame, hint?: string, preferred?: number) {
  if (preferred && game.platforms.some((p) => p.id === preferred)) return preferred;
  return (hintedPlatform(game.platforms, hint) ?? game.platforms[0])?.id ?? 0;
}

function BarcodeAdd({ igdb, onAdded }: { igdb: boolean; onAdded: (name: string) => void }) {
  const [q, setQ] = useState("");
  const [scanning, setScanning] = useState(false);
  const [usedCamera, setUsedCamera] = useState(false);
  const [lookup, setLookup] = useState("");
  const qc = useQueryClient();
  const result = useQuery({
    queryKey: ["barcode", lookup],
    queryFn: () => api.searchBarcode(lookup),
    enabled: !!lookup,
  });
  const [picked, setPicked] = useState<SearchGame | null>(null);
  const [reviewOpen, setReviewOpen] = useState(false);

  useEffect(() => {
    const games = result.data?.games ?? [];
    setPicked(games[0] ?? null);
    if (result.data && lookup) setReviewOpen(true);
  }, [result.data, lookup]);

  function submit(code: string, fromCamera = false) {
    const digits = code.replace(/\D/g, "");
    if (!digits) return;
    if (fromCamera) setUsedCamera(true);
    setQ(digits);
    setLookup(digits);
    setPicked(null);
    setScanning(false);
  }

  async function afterAdded(name: string) {
    await qc.invalidateQueries({ queryKey: ["library"] });
    // The next scan of this barcode has to show the copy just added.
    qc.removeQueries({ queryKey: ["barcode"] });
    setQ("");
    setLookup("");
    setPicked(null);
    setReviewOpen(false);
    onAdded(name);
    if (usedCamera && canScanBarcode()) {
      setScanning(true);
    }
  }

  function cancelReview() {
    setReviewOpen(false);
    setLookup("");
    setQ("");
    setPicked(null);
    setUsedCamera(false);
  }

  return (
    <div>
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          submit(q);
        }}
      >
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="UPC / EAN"
          autoFocus
          inputMode="numeric"
          className="min-w-48 flex-1 field"
        />
        {canScanBarcode() && (
          <button
            type="button"
            onClick={() => setScanning(true)}
            className="btn"
          >
            Camera
          </button>
        )}
        <button className="btn-primary">Look up</button>
      </form>
      <p className="mt-2 text-xs text-muted">Scan or look up a barcode, then confirm the details before it is saved.</p>
      {scanning && (
        <BarcodeScanner
          onCode={(code) => submit(code, true)}
          onClose={() => {
            setUsedCamera(false);
            setScanning(false);
          }}
        />
      )}
      {result.isLoading && <p className="mt-4 text-muted">Looking up barcode…</p>}
      {result.isError && <p className="mt-4 text-red-400">Barcode lookup failed.</p>}
      {result.data?.lookup_error && !reviewOpen && (
        <p className="mt-4 text-sm text-muted">{result.data.lookup_error}</p>
      )}
      {!igdb && lookup && !result.data?.product_title && (
        <p className="mt-3 text-sm text-muted">IGDB is not configured, so only the product title can be filled.</p>
      )}
      {reviewOpen && result.data && (
        <div className="fixed inset-0 z-50 flex items-end justify-center bg-black/60 p-4 sm:items-center">
          <div className="max-h-[90vh] w-full max-w-md overflow-y-auto rounded-xl border border-line bg-panel p-4 shadow-xl">
            <h2 className="text-lg font-semibold">Review copy</h2>
            {result.data.owned.length > 0 && (
              <p className="mt-2 text-sm text-accent">
                Already on the shelf: {result.data.owned.map(ownedLabel).join(", ")}. You can
                still add another copy.
              </p>
            )}
            {picked ? (
              <>
                <ConfirmIGDB
                  key={picked.igdb_id}
                  game={picked}
                  preferredPlatformId={hintPlatformId(picked, result.data.platform_hint)}
                  barcode={result.data.barcode}
                  edition={result.data.edition}
                  region={result.data.region}
                  addLabel="Add"
                  cancelLabel="Cancel"
                  embedded
                  onCancel={cancelReview}
                  onAdded={afterAdded}
                />
                {(result.data.games ?? []).length > 1 && (
                  <div className="mt-4">
                    <div className="text-xs text-muted">Other matches</div>
                    <ul className="mt-2 space-y-2">
                      {result.data.games.map((g) => (
                        <li key={g.igdb_id}>
                          <button
                            type="button"
                            onClick={() => setPicked(g)}
                            className={`flex w-full items-center gap-3 rounded-lg border p-2 text-left text-sm ${
                              picked.igdb_id === g.igdb_id
                                ? "border-accent"
                                : "border-line hover:border-accent"
                            }`}
                          >
                            <div>
                              <div className="font-medium">{g.name}</div>
                              <div className="text-xs text-muted">{g.platforms.map((p) => p.name).join(", ")}</div>
                            </div>
                          </button>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </>
            ) : (
              <ManualAdd
                key={result.data.barcode}
                initialTitle={result.data.query || result.data.product_title}
                initialPlatform={result.data.platform || ""}
                initialBarcode={result.data.barcode}
                initialEdition={result.data.edition}
                initialRegion={result.data.region}
                onCancel={cancelReview}
                onAdded={afterAdded}
              />
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function ConfirmIGDB({
  game,
  preferredPlatformId,
  barcode,
  edition: hintedEdition,
  region: hintedRegion = "us",
  title,
  platform,
  askBarcode = false,
  addLabel = "Add to library",
  cancelLabel = "Back",
  embedded = false,
  onCancel,
  onAdded,
}: {
  game: SearchGame;
  preferredPlatformId?: number;
  barcode?: string;
  /** From the barcode. "" means standard; undefined follows the picked IGDB entry. */
  edition?: string;
  region?: Region;
  /** Replace IGDB's names, to match the copy already on the shelf. */
  title?: string;
  platform?: string;
  askBarcode?: boolean;
  addLabel?: string;
  cancelLabel?: string;
  embedded?: boolean;
  onCancel: () => void;
  onAdded: (name: string) => void;
}) {
  const [platformId, setPlatformId] = useState(() => {
    if (preferredPlatformId && game.platforms.some((p) => p.id === preferredPlatformId)) {
      return preferredPlatformId;
    }
    return game.platforms[0]?.id ?? 0;
  });
  const [region, setRegion] = useState<string>(hintedRegion);
  const [completeness, setCompleteness] = useState<Completeness | "">("");
  const [code, setCode] = useState(barcode ?? "");
  const qc = useQueryClient();
  const versions = useVersions(game.igdb_id, platformId);
  // Until something is chosen: the barcode's edition, else the picked entry's own.
  const [chosen, setChosen] = useState<string | null>(null);
  const named = !!hintedEdition && game.name.toLowerCase().includes(hintedEdition.toLowerCase());
  const hint = title === undefined ? versions.data?.selected || (named ? "" : hintedEdition) : hintedEdition;
  const edition = chosen ?? hint ?? "";
  const match = versions.data?.versions.find((v) => v.edition.toLowerCase() === edition.trim().toLowerCase());
  const standard = versions.data?.versions.find((v) => !v.edition);
  const name = title ?? versions.data?.title ?? game.name;
  const add = useMutation({
    mutationFn: () =>
      addCopy({
        igdb_game_id: (match ?? standard)?.igdb_id ?? game.igdb_id,
        igdb_platform_id: platformId || game.platforms[0]?.id || undefined,
        title: name,
        platform,
        edition,
        region: region || undefined,
        completeness,
        barcode: code || undefined,
      }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["versions"] });
      onAdded(edition ? `${name} (${edition})` : name);
    },
  });
  const completenessSet = completeness === "loose" || completeness === "cib" || completeness === "new";

  return (
    <div className={embedded ? "mt-3" : "mt-4 rounded-xl border border-line bg-panel p-4"}>
      <div className="font-medium">{name}</div>
      {(versions.data?.owned.length ?? 0) > 0 && (
        <p className="mt-1 text-sm text-accent">On the shelf: {versions.data!.owned.map(ownedLabel).join(", ")}</p>
      )}
      {game.summary && (
        <p className="mt-2 line-clamp-4 text-sm text-muted">{game.summary}</p>
      )}
      <label className="mt-4 block text-sm text-muted">
        Edition
        <EditionInput
          value={edition}
          onChange={setChosen}
          className="mt-1 w-full field"
        />
      </label>
      <VersionPicker versions={versions.data?.versions ?? []} edition={edition} onPick={(v) => setChosen(v.edition)} />
      {platform ? (
        <p className="mt-3 text-sm text-muted">{platform}</p>
      ) : (
        <label className="mt-4 block text-sm text-muted">
          Platform
          <select
            value={platformId}
            onChange={(e) => setPlatformId(Number(e.target.value))}
            className="mt-1 w-full field"
          >
            {game.platforms.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <div className="mt-3 grid grid-cols-2 gap-3">
        <label className="text-sm text-muted">
          Region
          <select
            value={region}
            onChange={(e) => setRegion(e.target.value)}
            className="mt-1 w-full field"
          >
            <option value="">—</option>
            {(["us", "eu", "jp", "au", "other"] as Region[]).map((r) => (
              <option key={r} value={r}>
                {regionNames[r]}
              </option>
            ))}
          </select>
        </label>
        <label className="text-sm text-muted">
          Completeness
          <select
            required
            value={completeness}
            onChange={(e) => setCompleteness(e.target.value as Completeness)}
            className="mt-1 w-full field"
          >
            <option value="" disabled>
              Select…
            </option>
            <option value="loose">Loose</option>
            <option value="cib">CIB</option>
            <option value="new">New / sealed</option>
          </select>
        </label>
      </div>
      {askBarcode && (
        <label className="mt-3 block text-sm text-muted">
          Barcode
          <input
            value={code}
            onChange={(e) => setCode(e.target.value)}
            inputMode="numeric"
            className="mt-1 w-full field"
          />
        </label>
      )}
      {add.isError && <p className="mt-3 text-sm text-red-400">Not added: {add.error.message}</p>}
      {!completenessSet && <p className="mt-3 text-sm text-muted">Still needed: completeness</p>}
      <div className="mt-4 flex gap-2">
        <button
          onClick={() => add.mutate()}
          disabled={add.isPending || !completenessSet}
          className="btn-primary disabled:opacity-40"
        >
          {addLabel}
        </button>
        <button type="button" onClick={onCancel} className="btn">
          {cancelLabel}
        </button>
      </div>
    </div>
  );
}

function ManualAdd({
  initialTitle = "",
  initialPlatform = "",
  initialBarcode = "",
  initialEdition = "",
  initialRegion = "us",
  onCancel,
  onAdded,
}: {
  initialTitle?: string;
  initialPlatform?: string;
  initialBarcode?: string;
  initialEdition?: string;
  initialRegion?: Region;
  onCancel?: () => void;
  onAdded: (name: string) => void;
}) {
  const [title, setTitle] = useState(initialTitle);
  const [platform, setPlatform] = useState(initialPlatform);
  const [region, setRegion] = useState<string>(initialRegion);
  const [completeness, setCompleteness] = useState<Completeness | "">("");
  const [notes, setNotes] = useState("");
  const [barcode, setBarcode] = useState(initialBarcode);
  const [edition, setEdition] = useState(initialEdition);
  const qc = useQueryClient();

  const completenessSet = completeness === "loose" || completeness === "cib" || completeness === "new";

  const add = useMutation({
    mutationFn: () =>
      addCopy({
        title,
        platform,
        edition,
        region: region || undefined,
        completeness,
        notes,
        barcode: barcode || undefined,
      }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["library"] });
      const name = title;
      setTitle("");
      setPlatform("");
      setNotes("");
      setBarcode("");
      setEdition("");
      onAdded(name);
    },
  });

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!completenessSet || add.isPending) return;
    add.mutate();
  }

  return (
    <form onSubmit={onSubmit} className="space-y-3">
      <label className="block text-sm text-muted">
        Title
        <input
          required
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          className="mt-1 w-full field"
        />
      </label>
      <label className="block text-sm text-muted">
        Platform
        <input
          required
          value={platform}
          onChange={(e) => setPlatform(e.target.value)}
          className="mt-1 w-full field"
        />
      </label>
      <label className="block text-sm text-muted">
        Edition
        <EditionInput
          value={edition}
          onChange={setEdition}
          className="mt-1 w-full field"
        />
      </label>
      <label className="block text-sm text-muted">
        Region
        <select
          value={region}
          onChange={(e) => setRegion(e.target.value)}
          className="mt-1 w-full field"
        >
          <option value="">—</option>
          {(["us", "eu", "jp", "au", "other"] as Region[]).map((r) => (
            <option key={r} value={r}>
              {regionNames[r]}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm text-muted">
        Completeness
        <select
          required
          value={completeness}
          onChange={(e) => setCompleteness(e.target.value as Completeness)}
          className="mt-1 w-full field"
        >
          <option value="" disabled>
            Select…
          </option>
          <option value="loose">Loose</option>
          <option value="cib">CIB</option>
          <option value="new">New / sealed</option>
        </select>
      </label>
      <label className="block text-sm text-muted">
        Barcode
        <input
          value={barcode}
          onChange={(e) => setBarcode(e.target.value)}
          inputMode="numeric"
          className="mt-1 w-full field"
        />
      </label>
      <label className="block text-sm text-muted">
        Notes
        <textarea
          value={notes}
          onChange={(e) => setNotes(e.target.value)}
          rows={3}
          className="mt-1 w-full field"
        />
      </label>
      {add.error && <p className="text-sm text-red-400">Not added: {add.error.message}</p>}
      <div className="flex gap-2">
        <button
          disabled={add.isPending}
          className="btn-primary disabled:opacity-40"
        >
          {onCancel ? "Add" : "Add to library"}
        </button>
        {onCancel && (
          <button
            type="button"
            onClick={onCancel}
            className="btn"
          >
            Cancel
          </button>
        )}
      </div>
    </form>
  );
}
