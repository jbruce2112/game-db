import type { LibraryItem } from "./types";

/** What is in a movie's box: its films or TV seasons. */
export function FilmList({ item }: { item: LibraryItem }) {
  const films = item.details?.films ?? [];
  if (!item.catalog_id) return null;
  const seasons = films.some((f) => f.season != null);
  return (
    <section className="mt-8 border-t border-[#2a2e38] pt-6">
      <h2 className="text-lg font-semibold">{seasons ? "Seasons" : films.length > 1 ? "Films in this set" : "About the film"}</h2>
      {films.length === 0 && <p className="mt-3 text-sm text-[#9aa3b2]">No details from TMDB yet.</p>}
      <ul className="mt-2 divide-y divide-[#2a2e38]">
        {films.map((f) => (
          <li key={f.id} className="py-3">
            <a href={tmdbPage(item.catalog_id!, f.id)} target="_blank" rel="noreferrer" className="font-medium hover:text-[#e2b14a]">
              {f.title}
            </a>
            <p className="text-sm text-[#9aa3b2]">
              {[f.released?.slice(0, 4), f.director || f.creator, f.minutes && duration(f.minutes), f.episodes && `${f.episodes} episodes`]
                .filter(Boolean)
                .join(" · ")}
            </p>
            {f.overview && <p className="mt-1 text-sm">{f.overview}</p>}
          </li>
        ))}
      </ul>
      <TMDBCredit className="mt-4" />
    </section>
  );
}

/** TMDB asks for this sentence wherever its data is used. */
export function TMDBCredit({ className }: { className: string }) {
  return (
    <p className={`${className} text-xs text-[#9aa3b2]`}>
      Film data and posters from{" "}
      <a href="https://www.themoviedb.org/" target="_blank" rel="noreferrer" className="underline">
        TMDB
      </a>
      . This product uses the TMDB API but is not endorsed or certified by TMDB.
    </p>
  );
}

const discRegions: Record<string, string> = {
  "1": "DVD 1: US, Canada",
  "2": "DVD 2: Europe, Japan",
  "3": "DVD 3: Southeast Asia",
  "4": "DVD 4: Australia, Latin America",
  "5": "DVD 5: Africa, Russia, India",
  "6": "DVD 6: China",
  A: "Blu-ray A: Americas, Japan",
  B: "Blu-ray B: Europe, Australia",
  C: "Blu-ray C: Asia",
  free: "Region free",
};

export const discRegionName = (code: string) => discRegions[code] ?? code;

/** Which players a disc works in. */
export function DiscRegionSelect({ value, onChange, className }: { value: string; onChange: (value: string) => void; className: string }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} className={className}>
      <option value="">—</option>
      {value && !(value in discRegions) && <option value={value}>{value}</option>}
      {Object.entries(discRegions).map(([key, name]) => (
        <option key={key} value={key}>
          {name}
        </option>
      ))}
    </select>
  );
}

function tmdbPage(catalogId: string, id: number): string {
  const [kind, show] = catalogId.split("/");
  return `https://www.themoviedb.org/${kind === "tv" ? `tv/${show}/season/${id}` : `movie/${id}`}`;
}

function duration(minutes: number): string {
  const h = Math.floor(minutes / 60);
  return h ? `${h} h ${minutes % 60} min` : `${minutes} min`;
}
