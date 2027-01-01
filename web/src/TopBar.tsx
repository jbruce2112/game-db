import { useQuery } from "@tanstack/react-query";
import { Link, NavLink, useLocation } from "react-router-dom";
import { api } from "./api";
import { type LibraryInfo, libraries, libraryList, pagePath } from "./libraries";

/** On every page: the libraries, and what can be done in the one on screen. */
export function TopBar() {
  const lib = useCurrentLibrary();
  const link = ({ isActive }: { isActive: boolean }) =>
    `rounded-lg px-3 py-2 text-sm ${isActive ? "text-accent" : "text-muted hover:text-ink"}`;
  return (
    <header className="z-30 border-b border-line bg-bg md:sticky md:top-0">
      <div className="mx-auto flex max-w-7xl flex-wrap items-center gap-x-6 px-4 sm:px-6">
        <Link to="/" className="py-3 font-semibold tracking-tight">
          Media Library
        </Link>
        <nav aria-label="Libraries" className="order-last flex w-full gap-5 md:order-none md:w-auto">
          {libraryList.map((l) => (
            <Link
              key={l.kind}
              to={l.path}
              aria-current={lib?.kind === l.kind ? "page" : undefined}
              className={`border-b-2 pt-1 pb-2.5 text-sm font-medium md:py-4 ${
                lib?.kind === l.kind ? "border-accent text-ink" : "border-transparent text-muted hover:text-ink"
              }`}
            >
              {l.name}
            </Link>
          ))}
          {lib?.kind === "game" && (
            <NavLink to="/price-check" className={({ isActive }) => `ml-auto pt-1 text-sm sm:hidden ${isActive ? "text-accent" : "text-muted"}`}>
              Price check
            </NavLink>
          )}
        </nav>
        <div className="ml-auto flex items-center py-2">
          {lib?.kind === "game" && (
            <NavLink to="/price-check" className={(s) => `${link(s)} hidden sm:block`}>
              Price check
            </NavLink>
          )}
          <NavLink to={pagePath(lib ?? libraries.game, "stats")} className={link}>
            Stats
          </NavLink>
          <NavLink to="/settings" className={link}>
            Settings
          </NavLink>
          <Link to={pagePath(lib ?? libraries.game, "add")} className="btn-primary ml-3">
            <span className="sm:hidden">Add</span>
            <span className="hidden sm:inline">Add {(lib ?? libraries.game).item}</span>
          </Link>
        </div>
      </div>
    </header>
  );
}

/** The library a page belongs to. Settings belong to none. */
function useCurrentLibrary(): LibraryInfo | undefined {
  const { pathname } = useLocation();
  const id = /^\/(?:item|game)\/([^/]+)/.exec(pathname)?.[1];
  const item = useQuery({ queryKey: ["game", id], queryFn: () => api.get(id!), enabled: !!id });
  if (id) return item.data && libraries[item.data.kind];
  if (pathname.startsWith("/settings")) return undefined;
  return libraryList.find((l) => l.path !== "/" && (pathname === l.path || pathname.startsWith(`${l.path}/`))) ?? libraries.game;
}
