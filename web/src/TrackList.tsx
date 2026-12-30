import type { LibraryItem } from "./types";

/** An album's tracks by disc, and which pressing it is. */
export function TrackList({ item }: { item: LibraryItem }) {
  const d = item.details;
  const discs = d?.discs ?? [];
  const facts = [d?.media, d?.country && countryName(d.country), d?.pressing].filter(Boolean).join(" · ");
  if (!facts && discs.length === 0 && !item.catalog_id) return null;
  return (
    <section className="mt-8 border-t border-[#2a2e38] pt-6">
      <h2 className="text-lg font-semibold">Tracks</h2>
      <p className="mt-1 text-sm text-[#9aa3b2]">
        {facts}
        {item.catalog_id && (
          <>
            {facts && " · "}
            <a
              href={`https://musicbrainz.org/release/${item.catalog_id}`}
              target="_blank"
              rel="noreferrer"
              className="text-[#e2b14a] hover:underline"
            >
              See this pressing on MusicBrainz
            </a>
          </>
        )}
      </p>
      {discs.length === 0 && <p className="mt-3 text-sm text-[#9aa3b2]">No track list yet.</p>}
      {discs.map((disc, i) => (
        <div key={i} className="mt-4">
          {(discs.length > 1 || disc.title) && (
            <h3 className="text-sm font-medium">{[`${disc.format || "Disc"} ${i + 1}`, disc.title].filter(Boolean).join(": ")}</h3>
          )}
          <ol className="mt-1 divide-y divide-[#2a2e38] text-sm">
            {disc.tracks.map((t, j) => (
              <li key={j} className="flex gap-3 py-1.5">
                <span className="w-14 shrink-0 text-[#9aa3b2]">{t.number}</span>
                <span className="min-w-0 flex-1">
                  {t.title}
                  {t.artist && <span className="text-[#9aa3b2]"> · {t.artist}</span>}
                </span>
                {!!t.seconds && (
                  <span className="tabular-nums text-[#9aa3b2]">
                    {Math.floor(t.seconds / 60)}:{String(t.seconds % 60).padStart(2, "0")}
                  </span>
                )}
              </li>
            ))}
          </ol>
        </div>
      ))}
    </section>
  );
}

const countries = new Intl.DisplayNames("en", { type: "region" });

/** MusicBrainz has codes of its own for Europe and for everywhere. */
export function countryName(code: string): string {
  if (code === "XE") return "Europe";
  if (code === "XW") return "Worldwide";
  try {
    return countries.of(code) ?? code;
  } catch {
    return code;
  }
}
