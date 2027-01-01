import { type FormEvent, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./api";
import type { LibraryItem } from "./types";

/** Lets a person pick the right box for a copy, or upload a picture of it. */
export function ArtworkPicker({ item, onClose }: { item: LibraryItem; onClose: () => void }) {
  const qc = useQueryClient();
  const file = useRef<HTMLInputElement>(null);
  const panel = useRef<HTMLElement>(null);
  // Braces, because newer browsers return a promise, which isn't a cleanup function.
  useEffect(() => {
    panel.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  }, []);
  const isGame = item.kind === "game"; // nothing to search for the others
  const [text, setText] = useState(item.title);
  const [query, setQuery] = useState("");

  const art = useQuery({
    queryKey: ["artwork", item.id, query],
    queryFn: () => api.artwork(item.id, query),
    refetchInterval: (q) => (q.state.data?.building ? 10_000 : false),
  });

  const change = useMutation({
    mutationFn: (run: () => Promise<LibraryItem>) => run(),
    onSuccess: async (saved) => {
      qc.setQueryData<LibraryItem>(["game", item.id], (old) =>
        old && {
          ...old,
          cover_id: saved.cover_id,
          cover_url: saved.cover_url,
          box_cover_id: saved.box_cover_id,
          box_cover_url: saved.box_cover_url,
          box_art_waiting: saved.box_art_waiting,
        },
      );
      void qc.invalidateQueries({ queryKey: ["library"] });
      void qc.invalidateQueries({ queryKey: ["artwork", item.id] });
      onClose();
    },
  });

  function onSearch(e: FormEvent) {
    e.preventDefault();
    setQuery(text.trim());
  }

  const options = art.data?.options ?? [];
  const error = change.error ?? art.error;

  return (
    <section ref={panel} aria-label="Change artwork" className="mt-6 rounded-lg border border-[#2a2e38] p-4">
      <div className="flex flex-wrap items-center gap-2">
        {isGame && (
          <form onSubmit={onSearch} className="flex min-w-0 flex-1 basis-full gap-2 sm:basis-0">
            <input
              value={text}
              onChange={(e) => setText(e.target.value)}
              aria-label="Search artwork by title"
              className="w-full min-w-0 rounded-lg border border-[#6f7789] bg-[#16181f] px-3 py-2 text-sm text-[#e8eaef] outline-none focus:border-[#e2b14a]"
            />
            <button type="submit" className={buttonCls}>
              Search
            </button>
          </form>
        )}
        <button type="button" className={buttonCls} disabled={change.isPending} onClick={() => file.current?.click()}>
          Upload a picture
        </button>
        <input
          ref={file}
          type="file"
          accept="image/*"
          hidden
          onChange={(e) => {
            const picked = e.target.files?.[0];
            e.target.value = "";
            if (picked) change.mutate(async () => api.uploadArtwork(item.id, await shrink(picked)));
          }}
        />
        {art.data?.chosen && (
          <button
            type="button"
            className={buttonCls}
            disabled={change.isPending}
            onClick={() => change.mutate(() => api.resetArtwork(item.id))}
          >
            {isGame || item.catalog_id ? "Use automatic art" : "Remove the picture"}
          </button>
        )}
        <button type="button" className={buttonCls} onClick={onClose}>
          Close
        </button>
      </div>

      {error && <p className="mt-3 text-sm text-red-400">{error.message}</p>}
      {change.isPending && <p className="mt-3 text-sm text-[#9aa3b2]">Saving…</p>}
      {isGame && art.isLoading && <p className="mt-3 text-sm text-[#9aa3b2]">Looking for artwork…</p>}
      {art.data?.building && (
        <p className="mt-3 text-sm text-[#9aa3b2]">
          The server is downloading the box art list for the first time. This takes a few minutes.
        </p>
      )}
      {isGame && art.data && !art.data.building && options.length === 0 && (
        <p className="mt-3 text-sm text-[#9aa3b2]">
          Nothing found for this title on {item.platform}. Try a shorter title, or upload a picture.
        </p>
      )}

      <ul className="mt-4 grid grid-cols-3 items-end gap-3 sm:grid-cols-5">
        {options.map((o) => (
          <li key={o.id}>
            <button
              type="button"
              disabled={change.isPending}
              onClick={() => change.mutate(() => api.chooseArtwork(item.id, o.id))}
              className="block w-full rounded-lg text-left outline-none hover:opacity-80 focus-visible:ring-2 focus-visible:ring-[#e2b14a]"
            >
              <img src={o.preview_url} alt="" loading="lazy" className="w-full rounded-lg border border-[#2a2e38]" />
              <span className="mt-1 block truncate text-xs text-[#e8eaef]" title={o.title}>
                {o.title}
              </span>
              <span className="block text-xs text-[#9aa3b2]">
                {o.source === "igdb" ? "IGDB poster" : o.region || "Region not listed"}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Redraws a photo upright and small, in a format the server can read. */
async function shrink(file: File): Promise<Blob> {
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
  } catch {
    throw new Error("This browser can't read that picture. Try a JPEG or PNG.");
  }
  const scale = Math.min(1, 1600 / Math.max(bitmap.width, bitmap.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(bitmap.width * scale);
  canvas.height = Math.round(bitmap.height * scale);
  const ctx = canvas.getContext("2d")!;
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/jpeg", 0.92));
  if (!blob) throw new Error("Could not read that picture.");
  return blob;
}

const buttonCls =
  "shrink-0 rounded-lg border border-[#6f7789] px-3 py-2 text-sm text-[#e8eaef] hover:text-[#e2b14a] disabled:opacity-50";
