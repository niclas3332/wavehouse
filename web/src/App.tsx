import { Navigate, Route, Routes, useLocation } from "react-router";
import { Layout } from "./components/Layout";
import { Spinner } from "./components/ui";
import { useMe } from "./lib/session";
import { Admin } from "./pages/Admin";
import { Collection } from "./pages/Collection";
import { Downloads } from "./pages/Downloads";
import { Home } from "./pages/Home";
import { ImportPage } from "./pages/Import";
import { LibraryPage } from "./pages/Library";
import { Liked } from "./pages/Liked";
import { StatsPage } from "./pages/Stats";
import { StatsArtistPage, StatsCalendarPage, StatsDayPage } from "./pages/StatsPages";
import { Login } from "./pages/Login";
import { NotFound } from "./pages/NotFound";
import { OfflinePage } from "./pages/Offline";
import { PlaylistPage } from "./pages/Playlist";
import { SearchPage } from "./pages/Search";
import { CatalogAlbumPage, CatalogPlaylistPage, CatalogArtistPage } from "./pages/CatalogPages";
import { SettingsPage } from "./pages/Settings";
import { SharePage } from "./pages/Share";
import { UploadPage } from "./pages/Upload";

export function App() {
  // a share link plays without a login: no session, no player, no layout
  const { pathname } = useLocation();
  if (pathname.startsWith("/s/")) {
    return (
      <Routes>
        <Route path="/s/:token" element={<SharePage />} />
      </Routes>
    );
  }
  return <LoggedApp />;
}

function LoggedApp() {
  const me = useMe();
  if (me.isPending) {
    return (
      <div className="flex h-dvh items-center justify-center text-accent">
        <Spinner className="size-6" />
      </div>
    );
  }
  // offline and never logged in on this device: show the downloaded songs
  // (with stored data the app starts normally, the failed refresh keeps the stored user)
  if (me.isError && !me.data) {
    return (
      <Routes>
        <Route element={<Layout />}>
          <Route path="*" element={<OfflinePage standalone />} />
        </Route>
      </Routes>
    );
  }
  if (!me.data) {
    return (
      <Routes>
        <Route path="*" element={<Login />} />
      </Routes>
    );
  }
  const admin = me.data.user.isAdmin;
  return (
    <Routes>
      <Route path="/login" element={<Navigate to="/" replace />} />
      <Route element={<Layout />}>
        <Route index element={<Home />} />
        <Route path="library" element={<LibraryPage />} />
        <Route path="liked" element={<Liked />} />
        <Route path="stats" element={<StatsPage />} />
        <Route path="stats/calendar" element={<StatsCalendarPage />} />
        <Route path="stats/day/:date" element={<StatsDayPage />} />
        <Route path="stats/artist" element={<StatsArtistPage />} />
        <Route path="playlists" element={<Navigate to="/library?tab=playlists" replace />} />
        <Route path="playlist/:id" element={<PlaylistPage />} />
        <Route path="album" element={<Collection kind="album" />} />
        <Route path="artist" element={<Collection kind="artist" />} />
        <Route path="search" element={<SearchPage />} />
        <Route path="catalog/artist/:service/:id" element={<CatalogArtistPage />} />
        <Route path="catalog/album/:service/:id" element={<CatalogAlbumPage />} />
        <Route path="catalog/playlist/:service/:id" element={<CatalogPlaylistPage />} />
        <Route path="import" element={<ImportPage />} />
        <Route path="downloads" element={<Downloads />} />
        <Route path="upload" element={<UploadPage />} />
        <Route path="offline" element={<OfflinePage />} />
        <Route path="settings" element={<SettingsPage />} />
        {admin && <Route path="admin" element={<Admin />} />}
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}
