import { useEffect, useState } from "react";

/** Main colors to choose from. All are light enough for dark text on top, and to read on the dark background. */
export const accents = [
  { id: "gold", name: "Gold", color: "#e2b14a" },
  { id: "orange", name: "Orange", color: "#f29a5c" },
  { id: "coral", name: "Coral", color: "#f58a83" },
  { id: "pink", name: "Pink", color: "#f093c0" },
  { id: "violet", name: "Violet", color: "#b7a1f7" },
  { id: "blue", name: "Blue", color: "#82b4f8" },
  { id: "teal", name: "Teal", color: "#55cbbd" },
  { id: "green", name: "Green", color: "#8ccf7e" },
] as const;

export type AccentID = (typeof accents)[number]["id"];

const KEY = "accent";

function load(): AccentID {
  try {
    const saved = localStorage.getItem(KEY);
    const known = accents.find((a) => a.id === saved);
    if (known) return known.id;
  } catch {
    /* ignore */
  }
  return "gold";
}

function apply(id: AccentID) {
  document.documentElement.style.setProperty("--color-accent", accents.find((a) => a.id === id)!.color);
}

/** Before the first paint, so the page doesn't change color while it loads. */
export function applySavedAccent() {
  apply(load());
}

/** The main color, kept in this browser. */
export function useAccent(): [AccentID, (id: AccentID) => void] {
  const [id, setID] = useState(load);
  // Another tab may have changed it.
  useEffect(() => {
    const onStorage = () => {
      setID(load());
      apply(load());
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);
  return [
    id,
    (next) => {
      try {
        localStorage.setItem(KEY, next);
      } catch {
        /* ignore */
      }
      apply(next);
      setID(next);
    },
  ];
}
