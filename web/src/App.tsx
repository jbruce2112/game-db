import { Navigate, Route, Routes } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import Login from "./pages/Login";
import Library from "./pages/Library";
import GameDetail from "./pages/GameDetail";
import AddGame from "./pages/AddGame";
import BarcodeReview from "./pages/BarcodeReview";
import MissingRegions from "./pages/MissingRegions";
import PriceCheck from "./pages/PriceCheck";
import Stats from "./pages/Stats";
import AddAlbum from "./pages/AddAlbum";
import AddMovie from "./pages/AddMovie";
import { libraries, libraryList, pagePath } from "./libraries";

export default function App() {
  const me = useQuery({
    queryKey: ["me"],
    queryFn: api.me,
  });

  if (me.isLoading) {
    return (
      <div className="grid min-h-screen place-items-center text-[#9aa3b2]">
        Loading…
      </div>
    );
  }

  if (me.isError) {
    return (
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    );
  }

  return (
    <div className="min-h-screen">
      <Routes>
        {libraryList.map((lib) => (
          <Route
            key={lib.kind}
            path={lib.path}
            element={
              <Library
                key={lib.kind}
                lib={lib}
                igdb={!!me.data?.igdb_configured}
                boxArt={!!me.data?.box_art_configured}
              />
            }
          />
        ))}
        <Route path="/add" element={<AddGame igdb={!!me.data?.igdb_configured} />} />
        <Route path="/price-check" element={<PriceCheck igdb={!!me.data?.igdb_configured} prices={!!me.data?.prices_configured} />} />
        <Route path={pagePath(libraries.music, "add")} element={<AddAlbum />} />
        <Route path={pagePath(libraries.movie, "add")} element={<AddMovie tmdb={!!me.data?.tmdb_configured} />} />
        <Route path="/item/:id" element={<GameDetail />} />
        {/* Where items were before there were other libraries. */}
        <Route path="/game/:id" element={<GameDetail />} />
        <Route path="/barcode-review" element={<BarcodeReview />} />
        <Route path="/missing-regions" element={<MissingRegions />} />
        {libraryList.map((lib) => (
          <Route key={lib.kind} path={pagePath(lib, "stats")} element={<Stats key={lib.kind} lib={lib} />} />
        ))}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </div>
  );
}
