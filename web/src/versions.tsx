import { useId } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import type { GameVersion, OwnedCopy, Region } from "./types";

export const regionNames: Record<Region, string> = {
  us: "US",
  eu: "EU / UK",
  jp: "JP",
  au: "AU",
  other: "Other",
};

/** Editions to suggest while typing; anything else can be entered too. */
const commonEditions = [
  "Collector's Edition",
  "Limited Edition",
  "Special Edition",
  "Deluxe Edition",
  "Game of the Year Edition",
  "Launch Edition",
  "Steelbook",
  "Foil cover",
  "Greatest Hits",
  "PlayStation Hits",
  "Platinum",
  "Platinum Hits",
  "Player's Choice",
  "Nintendo Selects",
];

/** "Game of the Year Edition · EU / UK", or "" for a plain copy without a region. */
export function versionLabel(item: { edition?: string | null; region?: string | null }, showRegion = true): string {
  const region = showRegion && item.region ? (regionNames[item.region as Region] ?? item.region) : "";
  return [item.edition, region].filter(Boolean).join(" · ");
}

export function ownedLabel(o: OwnedCopy): string {
  return [o.title, o.platform, versionLabel({ edition: o.edition || "Standard", region: o.region })].join(" · ");
}

/** Identifies copies that differ only by version. */
export function gameKey(item: { title: string; platform: string }): string {
  return `${item.title.trim().toLowerCase()}|${item.platform.trim().toLowerCase()}`;
}

export function useVersions(igdbId: number | null | undefined, platformId?: number | null) {
  return useQuery({
    queryKey: ["versions", igdbId, platformId ?? 0],
    queryFn: () => api.versions(igdbId!, platformId ?? undefined),
    enabled: !!igdbId,
    retry: false,
  });
}

export function EditionInput({
  value,
  onChange,
  className,
}: {
  value: string;
  onChange: (value: string) => void;
  className: string;
}) {
  const id = useId();
  return (
    <>
      <input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        list={id}
        maxLength={100}
        placeholder="Standard"
        className={className}
      />
      <datalist id={id}>
        {commonEditions.map((e) => (
          <option key={e} value={e} />
        ))}
      </datalist>
    </>
  );
}

/** Cover tiles for the editions IGDB lists. Hidden when there is only the standard one. */
export function VersionPicker({
  versions,
  edition,
  onPick,
}: {
  versions: GameVersion[];
  edition: string;
  onPick: (version: GameVersion) => void;
}) {
  if (versions.length < 2) return null;
  const current = edition.trim().toLowerCase();
  return (
    <ul className="mt-2 flex gap-2 overflow-x-auto pb-1" aria-label="Editions">
      {versions.map((v) => {
        const active = v.edition.toLowerCase() === current;
        return (
          <li key={v.edition} className="w-24 shrink-0">
            <button
              type="button"
              onClick={() => onPick(v)}
              aria-pressed={active}
              className={`w-full rounded-lg border p-1 text-left ${
                active ? "border-[#e2b14a]" : "border-[#2a2e38] hover:border-[#e2b14a]"
              }`}
            >
              <div className="aspect-[3/4] overflow-hidden rounded bg-[#0e0f12]">
                {v.cover_url && <img src={v.cover_url} alt="" className="h-full w-full object-cover" />}
              </div>
              <div className="mt-1 line-clamp-2 text-xs text-[#e8eaef]">{v.edition || "Standard"}</div>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
