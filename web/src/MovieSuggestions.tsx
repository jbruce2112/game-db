import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import type { MovieMatch, MovieSearch } from "./types";

const pause = 350;

/** A barcode uses up one of the day's lookups, so it is never looked up while typing. */
export const isCode = (text: string) => /^[\d\s-]{6,}$/.test(text.trim());

/** Films and shows that match the title being typed. Unmount it to stop looking. */
export default function MovieSuggestions({
  title,
  released,
  onPick,
}: {
  title: string;
  /** What is in the Released field, of which the year counts. */
  released: string;
  onPick: (match: MovieMatch, search: MovieSearch) => void;
}) {
  const typed = title.trim().replace(/\s+/g, " ");
  const year = released.match(/^\s*(\d{4})(?!\d)/)?.[1] ?? "";
  const [settled, setSettled] = useState({ typed: "", year: "" });
  useEffect(() => {
    const timer = setTimeout(() => setSettled({ typed, year }), pause);
    return () => clearTimeout(timer);
  }, [typed, year]);

  const canSuggest = (text: string) => text.length >= 2 && !isCode(text);
  const enabled = canSuggest(settled.typed) && canSuggest(typed);
  const found = useQuery({
    queryKey: ["movies", settled.typed.toLowerCase(), settled.year],
    queryFn: ({ signal }) => api.searchMovies(settled.typed, signal, settled.year),
    enabled,
    retry: false,
    staleTime: 60_000,
    placeholderData: (before) => before, // the list stays while the next one loads
  });
  if (!enabled) return null;
  const waiting = found.isFetching || settled.typed !== typed || settled.year !== year;
  const matches = found.data?.matches ?? [];
  return (
    <div className="mt-2">
      <p className="min-h-5 text-xs text-[#9aa3b2]" role="status">
        {waiting
          ? "Looking for films…"
          : found.error
            ? `No suggestions right now: ${found.error.message}`
            : matches.length
              ? "Pick yours to fill in its details and poster"
              : "No films match so far"}
      </p>
      {!!matches.length && !(found.error && !waiting) && (
        <ul
          aria-label="Matching films"
          className={`mt-1 max-h-96 divide-y divide-[#2a2e38] overflow-y-auto rounded-xl border border-[#2a2e38] ${waiting ? "opacity-60" : ""}`}
        >
          {matches.map((m) => (
            <li key={m.id}>
              <button
                type="button"
                onClick={() => onPick(m, found.data!)}
                className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm hover:bg-[#16181f]"
              >
                <span className="h-14 w-10 shrink-0 overflow-hidden rounded bg-[#0e0f12]">
                  {m.poster_url && <img src={m.poster_url} alt="" loading="lazy" className="h-full w-full object-cover" />}
                </span>
                <span className="min-w-0">
                  <span className="block font-medium text-[#e8eaef]">
                    {m.title} <span className="font-normal text-[#9aa3b2]">{m.released.slice(0, 4)}</span>
                  </span>
                  {m.kind !== "movie" && (
                    <span className="block text-xs text-[#e2b14a]">{m.kind === "set" ? "Set of films: choose which" : "TV show: choose the seasons"}</span>
                  )}
                  <span className="line-clamp-1 text-xs text-[#9aa3b2]">{m.overview}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
