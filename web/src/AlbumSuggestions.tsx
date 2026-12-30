import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import type { SuggestedAlbum } from "./types";

/** MusicBrainz takes a request a second, so it is asked once typing pauses. */
const pause = 450;

/** Too short to complete, or only digits, as in a barcode. Albums like "1984" are fine. */
function canSuggest(text: string) {
  const letters = text.match(/[\p{L}\p{N}]/gu)?.length ?? 0;
  return letters >= 3 && !/^[\d\s-]{6,}$/.test(text);
}

/** Albums that match what is being typed. Unmount it to stop looking. */
export default function AlbumSuggestions({ text, onPick }: { text: string; onPick: (album: SuggestedAlbum) => void }) {
  const typed = text.trim().replace(/\s+/g, " ");
  const [settled, setSettled] = useState("");
  useEffect(() => {
    const timer = setTimeout(() => setSettled(typed), pause);
    return () => clearTimeout(timer);
  }, [typed]);

  const enabled = canSuggest(settled) && canSuggest(typed);
  const found = useQuery({
    queryKey: ["album-suggestions", settled.toLowerCase()],
    queryFn: ({ signal }) => api.suggestAlbums(settled, signal),
    enabled,
    retry: 2, // it is often busy for a moment
    staleTime: Infinity,
    placeholderData: (before) => before, // the list stays while the next one loads
  });
  if (!enabled) return null;
  const waiting = found.isFetching || settled !== typed;
  const albums = found.data?.albums ?? [];
  return (
    <div className="mt-2">
      <p className="min-h-5 text-xs text-[#9aa3b2]" role="status">
        {waiting
          ? "Looking for albums…"
          : found.error
            ? "No suggestions right now. MusicBrainz may be busy."
            : albums.length
              ? "Pick an album to see its pressings"
              : "No albums match so far"}
      </p>
      {!!albums.length && !(found.error && !waiting) && (
        <ul
          aria-label="Matching albums"
          className={`mt-1 divide-y divide-[#2a2e38] rounded-xl border border-[#2a2e38] ${waiting ? "opacity-60" : ""}`}
        >
          {albums.map((a) => (
            <li key={a.id}>
              <button
                type="button"
                onClick={() => onPick(a)}
                className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm hover:bg-[#16181f]"
              >
                <SmallCover src={a.cover_url} />
                <span className="min-w-0">
                  <span className="block font-medium text-[#e8eaef]">{a.title}</span>
                  <span className="block text-xs text-[#9aa3b2]">
                    {[a.artist, a.released.slice(0, 4), a.type !== "Album" && a.type].filter(Boolean).join(" · ")}
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function SmallCover({ src }: { src: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <span className="h-10 w-10 shrink-0 overflow-hidden rounded bg-[#0e0f12]">
      {!failed && <img src={src} alt="" loading="lazy" onError={() => setFailed(true)} className="h-full w-full object-cover" />}
    </span>
  );
}
