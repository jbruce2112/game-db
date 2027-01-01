import Foundation
import GRDB
import Observation
import UIKit

@MainActor
@Observable
final class LibraryStore {
    var items: [LibraryItem] = []
    var platformFilter: String = ""
    /// A region to show, "" for items without one, or nil for all.
    var regionFilter: String?
    /// The library on screen.
    var library: MediaLibrary = MediaLibrary(rawValue: UserDefaults.standard.string(forKey: "library") ?? "") ?? .game {
        didSet {
            guard library != oldValue else { return }
            UserDefaults.standard.set(library.rawValue, forKey: "library")
            platformFilter = ""
            regionFilter = nil
        }
    }
    /// What the paired server supported at the last sync.
    private var serverKinds: [String] = UserDefaults.standard.stringArray(forKey: "serverKinds") ?? [MediaLibrary.game.rawValue]
    var sort: String = LibraryStore.loadSort() {
        didSet { UserDefaults.standard.set(sort, forKey: "librarySort") }
    }
    /// Albums have an order of their own, by artist until another is picked.
    private var musicSort: String = UserDefaults.standard.string(forKey: "librarySort.music") ?? "artist" {
        didSet { UserDefaults.standard.set(musicSort, forKey: "librarySort.music") }
    }
    /// The order of the library on screen: "artist" (albums only), "title", or "added".
    var order: String {
        get { library == .music ? musicSort : sort }
        set { if library == .music { musicSort = newValue } else { sort = newValue } }
    }
    var serverURL: String = UserDefaults.standard.string(forKey: "serverURL") ?? ""
    var lastSync: Date? = UserDefaults.standard.object(forKey: "lastSync") as? Date
    var online: Bool = false
    var syncMessage: String = ""
    var igdbConfigured: Bool = false
    var pricechartingConfigured: Bool = false
    var boxArtConfigured: Bool = false
    /// The server can look albums up.
    var albumSearch: Bool = false
    var albumSuggestions: Bool = false
    /// The server can look movies up, by title only with a TMDB key.
    var movieSearch: Bool = false
    var tmdbConfigured: Bool = false
    var coverArt: CoverArtStyle = CoverArtStyle(rawValue: UserDefaults.standard.string(forKey: "coverArt") ?? "") ?? .box {
        didSet { UserDefaults.standard.set(coverArt.rawValue, forKey: "coverArt") }
    }
    var accent: Accent = Accent(rawValue: UserDefaults.standard.string(forKey: "accent") ?? "") ?? .gold {
        didSet { UserDefaults.standard.set(accent.rawValue, forKey: "accent") }
    }
    var quotes: [String: PriceQuote] = [:]
    /// `gameKey`s of games on the shelf in more than one version.
    private(set) var multipleVersions: Set<String> = []
    var errorMessage: String?

    /// The details of each album, read once per change.
    @ObservationIgnored private var albums: [String: (json: String, album: AlbumDetails)] = [:]
    @ObservationIgnored private var movies: [String: (json: String, movie: MovieDetails)] = [:]
    @ObservationIgnored private var lookupSync: Task<Void, Never>?
    @ObservationIgnored private var db: DatabaseQueue!
    @ObservationIgnored let api = APIClient()
    @ObservationIgnored let sync = SyncService()
    @ObservationIgnored private var coverCache = CoverCache()
    @ObservationIgnored private var syncTask: Task<Void, Never>?
    @ObservationIgnored private var syncAgain = false
    @ObservationIgnored private var coverTask: Task<Void, Never>?

    var filtered: [LibraryItem] {
        var list = shelf
        if !platformFilter.isEmpty {
            list = list.filter { $0.platform == platformFilter }
        }
        if let regionFilter {
            list = list.filter { ($0.region ?? "") == regionFilter }
        }
        if order == "added" {
            list.sort { $0.createdAt > $1.createdAt }
        } else {
            let byArtist = order == "artist"
            list.sort {
                if byArtist, let before = album(of: $0).isBefore(album(of: $1)) { return before }
                let order = $0.title.localizedCaseInsensitiveCompare($1.title)
                if order != .orderedSame { return order == .orderedAscending }
                return ($0.platform, $0.edition ?? "", $0.region ?? "", $0.id) < ($1.platform, $1.edition ?? "", $1.region ?? "", $1.id)
            }
        }
        return list
    }

    /// What matches in each library, starting with the one on screen.
    func search(_ text: String) -> [(library: MediaLibrary, items: [LibraryItem])] {
        let text = text.trimmingCharacters(in: .whitespaces)
        guard !text.isEmpty else { return [] }
        return ([library] + libraries.filter { $0 != library }).compactMap { lib in
            let found = shelf(of: lib).filter {
                "\($0.title) \($0.edition ?? "")\n\(album(of: $0).searchText)\n\(movie(of: $0).searchText)".localizedCaseInsensitiveContains(text)
            }
            guard !found.isEmpty else { return nil }
            return (lib, found.sorted {
                let order = $0.title.localizedCaseInsensitiveCompare($1.title)
                return order == .orderedSame ? ($0.platform, $0.id) < ($1.platform, $1.id) : order == .orderedAscending
            })
        }
    }

    /// Empty for anything but an album.
    func album(of item: LibraryItem) -> AlbumDetails {
        guard item.library == .music, let json = item.details else { return AlbumDetails() }
        if let known = albums[item.id], known.json == json { return known.album }
        let album = AlbumDetails(json: json)
        albums[item.id] = (json, album)
        return album
    }

    /// Empty for anything but a movie.
    func movie(of item: LibraryItem) -> MovieDetails {
        guard item.library == .movie, let json = item.details else { return MovieDetails() }
        if let known = movies[item.id], known.json == json { return known.movie }
        let movie = MovieDetails(json: json)
        movies[item.id] = (json, movie)
        return movie
    }

    var platforms: [String] {
        platformCounts.map(\.name)
    }

    /// Everything in the library on screen.
    var shelf: [LibraryItem] { shelf(of: library) }

    func shelf(of library: MediaLibrary) -> [LibraryItem] {
        items.filter { $0.kind == library.rawValue && ($0.deletedAt ?? "").isEmpty }
    }

    var shelfCount: Int { shelf.count }

    /// The libraries to offer. One that a paired server doesn't know yet is left
    /// out, unless it already has something in it.
    var libraries: [MediaLibrary] {
        MediaLibrary.allCases.filter { lib in
            !isPaired || serverKinds.contains(lib.rawValue)
                || items.contains { $0.kind == lib.rawValue && ($0.deletedAt ?? "").isEmpty }
        }
    }

    var stats: ShelfStats {
        ShelfStats(items: shelf, quotes: quotes)
    }

    var platformCounts: [(name: String, count: Int)] {
        var map: [String: Int] = [:]
        for item in shelf {
            map[item.platform, default: 0] += 1
        }
        return map.keys.sorted().map { (name: $0, count: map[$0] ?? 0) }
    }

    /// How many items on screen's shelf each region has, "" being those without one.
    var regionCounts: [String: Int] {
        Dictionary(grouping: shelf) { $0.region ?? "" }.mapValues(\.count)
    }

    var gamesWithoutRegion: [LibraryItem] {
        shelf(of: .game).filter { ($0.region ?? "").isEmpty }
            .sorted { $0.title.localizedCaseInsensitiveCompare($1.title) == .orderedAscending }
    }

    func valueCents(of list: [LibraryItem]) -> Int? {
        var sum = 0
        var n = 0
        for item in list {
            if let cents = item.priceCents(quote: quotes[item.id]) {
                sum += cents
                n += 1
            }
        }
        return n > 0 ? sum : nil
    }

    var isPaired: Bool { KeychainStore.token() != nil && !serverURL.isEmpty }

    /// The server turned down the saved sign-in, so nothing syncs until the next one.
    var needsSignIn: Bool {
        // The keychain isn't observed. This changes along with it.
        _ = online
        return !serverURL.isEmpty && KeychainStore.token() == nil
    }

    func bootstrap() async {
        do {
            db = try AppDatabase.open()
            try reload()
            if !libraries.contains(library) { library = .game }
            if let token = KeychainStore.token(), let url = URL(string: serverURL), !serverURL.isEmpty {
                api.configure(baseURL: url, token: token)
                await runSync()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    func reload() throws {
        items = try db.read { db in
            try LibraryItem.fetchAll(db)
        }
        var seen = Set<String>()
        multipleVersions = Set(items.lazy.filter { ($0.deletedAt ?? "").isEmpty }.map(\.gameKey).filter { !seen.insert($0).inserted })
        quotes = try db.read { db in
            let rows = try Row.fetchAll(db, sql: "SELECT * FROM price_quotes")
            var map: [String: PriceQuote] = [:]
            for row in rows {
                let id: String = row["item_id"]
                map[id] = PriceQuote(
                    pcId: row["pc_id"],
                    productName: row["product_name"],
                    consoleName: row["console_name"],
                    url: row["url"],
                    source: row["source"],
                    listings: row["listings"],
                    looseCents: row["loose_cents"],
                    cibCents: row["cib_cents"],
                    newCents: row["new_cents"]
                )
            }
            return map
        }
    }

    func upsert(_ item: LibraryItem) throws {
        try db.write { db in
            try item.save(db)
        }
        try reload()
        Task { await runSync() }
    }

    /// Sets regions by item id. Games that have one by now keep it.
    func fillRegions(_ regions: [String: String]) throws {
        let changed = Self.fillingRegions(regions, in: items)
        guard !changed.isEmpty else { return }
        try db.write { db in
            for item in changed { try item.save(db) }
        }
        try reload()
        Task { await runSync() }
    }

    /// The items that `regions` changes, ready to save.
    nonisolated static func fillingRegions(_ regions: [String: String], in items: [LibraryItem]) -> [LibraryItem] {
        items.compactMap { item in
            guard let region = regions[item.id], LibraryItem.regions.contains(region),
                  (item.region ?? "").isEmpty, (item.deletedAt ?? "").isEmpty else { return nil }
            var copy = item.touching()
            copy.region = region
            return copy
        }
    }

    func add(_ item: LibraryItem) throws {
        try upsert(item)
    }

    func importCSV(_ data: Data, into library: MediaLibrary) async {
        errorMessage = nil
        do {
            // An older server would replace the games with it.
            var onServer = isPaired
            if onServer, library != .game {
                onServer = try await api.me().kinds.contains(library.rawValue)
            }
            if onServer {
                _ = try await api.importCSV(data, library: library)
                try await db.write { db in
                    try LibraryItem.deleteAll(in: library, db)
                    try db.execute(sql: "DELETE FROM meta")
                }
                coverCache.removeAll()
                await runSync()
            } else {
                guard let text = String(data: data, encoding: .utf8) else {
                    errorMessage = "CSV must be UTF-8"
                    return
                }
                let parsed = try LibraryCSV.parse(text, library: library)
                try await db.write { db in
                    try LibraryItem.deleteAll(in: library, db)
                    try db.execute(sql: "DELETE FROM meta")
                    for item in parsed {
                        if try item.exists(db) { throw LibraryCSV.CSVError.otherLibrary }
                        try item.insert(db)
                    }
                }
                coverCache.removeAll()
                try reload()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    func delete(_ item: LibraryItem) throws {
        var copy = item.touching()
        copy.deletedAt = LibraryItem.now()
        try upsert(copy)
    }

    func pair(urlString: String, password: String) async {
        errorMessage = nil
        let trimmed = Self.normalizedServerURL(urlString)
        guard let url = URL(string: trimmed), let scheme = url.scheme, scheme == "http" || scheme == "https" else {
            errorMessage = "Enter a URL like http://192.168.1.10:8080"
            return
        }
        do {
            let token = try await api.login(baseURL: url, password: password)
            try KeychainStore.setToken(token)
            serverURL = trimmed
            UserDefaults.standard.set(trimmed, forKey: "serverURL")
            api.configure(baseURL: url, token: token)
            await runSync()
        } catch APIError.unauthorized {
            errorMessage = "Wrong password."
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    func clearCache() async {
        errorMessage = nil
        if isPaired {
            do {
                try await api.clearCache()
            } catch {
                errorMessage = error.localizedDescription
                return
            }
        }
        do {
            try await db.write { db in
                try db.execute(sql: "DELETE FROM price_quotes")
            }
            quotes = [:]
            coverCache.removeAll()
            let files = (try? FileManager.default.contentsOfDirectory(
                at: AppDatabase.coversDir,
                includingPropertiesForKeys: nil
            )) ?? []
            for url in files {
                try? FileManager.default.removeItem(at: url)
            }
            try reload()
            if isPaired {
                await runSync()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    func forgetServer() {
        if let token = KeychainStore.token(), let url = URL(string: serverURL) {
            api.configure(baseURL: url, token: token)
            Task { try? await api.logout() }
        }
        KeychainStore.deleteToken()
        serverURL = ""
        UserDefaults.standard.removeObject(forKey: "serverURL")
        lastSync = nil
        UserDefaults.standard.removeObject(forKey: "lastSync")
        online = false
        igdbConfigured = false
        pricechartingConfigured = false
        boxArtConfigured = false
        albumSearch = false
        albumSuggestions = false
        movieSearch = false
        tmdbConfigured = false
        setServerKinds([MediaLibrary.game.rawValue])
        syncMessage = "Local only"
    }

    /// Syncs now. Called during a sync, it runs one more afterwards, so a
    /// change made meanwhile is sent too.
    func runSync() async {
        if let syncTask {
            syncAgain = true
            await syncTask.value
            return
        }
        let task = Task {
            repeat {
                syncAgain = false
                await syncOnce()
            } while syncAgain
            syncTask = nil
        }
        syncTask = task
        await task.value
    }

    /// Syncs again once the server has had time to get the details and cover of an
    /// album or movie just added.
    func syncAfterLookup() {
        lookupSync?.cancel()
        lookupSync = Task {
            for seconds in [6, 20] {
                try? await Task.sleep(for: .seconds(seconds))
                if Task.isCancelled { return }
                await runSync()
            }
        }
    }

    /// For opening the app, where startup may already be syncing.
    func syncIfIdle() async {
        if syncTask == nil { await runSync() }
    }

    private func syncOnce() async {
        guard isPaired, let db else { return }
        do {
            let result = try await sync.sync(db: db, api: api)
            igdbConfigured = result.igdbConfigured
            pricechartingConfigured = result.pricechartingConfigured
            boxArtConfigured = result.boxArtConfigured
            albumSearch = result.albumSearch
            albumSuggestions = result.albumSuggestions
            movieSearch = result.movieSearch
            tmdbConfigured = result.tmdbConfigured
            setServerKinds(result.kinds)
            online = true
            lastSync = Date()
            UserDefaults.standard.set(lastSync, forKey: "lastSync")
            syncMessage = "Synced"
            await savePrices(result.library)
            try reload()
            if !libraries.contains(library) { library = .game }
            downloadCovers()
        } catch APIError.unauthorized {
            KeychainStore.deleteToken()
            online = false
            syncMessage = "Sign in again"
            errorMessage = "The server no longer accepts this sign-in. Enter the password again."
        } catch {
            online = false
            syncMessage = "Offline"
        }
    }

    private func setServerKinds(_ kinds: [String]) {
        serverKinds = kinds
        UserDefaults.standard.set(kinds, forKey: "serverKinds")
    }

    func cachedCoverImage(for coverId: String?) -> UIImage? {
        guard let coverId, !coverId.isEmpty else { return nil }
        if let cached = coverCache[coverId] {
            return cached
        }
        if let img = CoverFile.image(for: coverId) {
            coverCache[coverId] = img
            return img
        }
        return nil
    }

    func cachedDisplayCover(for item: LibraryItem) -> UIImage? {
        if coverArt == .box {
            if let img = cachedCoverImage(for: item.boxCoverId) { return img }
            if let img = coverCache["box:\(item.id)"] { return img }
        }
        return cachedCoverImage(for: item.coverId)
    }

    func coverImage(for coverId: String?) async -> UIImage? {
        guard let coverId, !coverId.isEmpty else { return nil }
        if let cached = coverCache[coverId] {
            return cached
        }
        // Read and decode off the main thread, so scrolling doesn't wait.
        if let img = await Task.detached(operation: { CoverFile.image(for: coverId)?.preparingForDisplay() }).value {
            coverCache[coverId] = img
            return img
        }
        guard isPaired, let data = try? await api.cover(id: coverId), let img = UIImage(data: data) else {
            return nil
        }
        try? data.write(to: AppDatabase.coverURL(id: coverId), options: .atomic)
        coverCache[coverId] = img
        return img
    }

    func displayCover(for item: LibraryItem) async -> UIImage? {
        if coverArt == .box, item.library == .game {
            if let img = await coverImage(for: item.boxCoverId) {
                return img
            }
            if let cached = coverCache["box:\(item.id)"] {
                return cached
            }
            if isPaired, let data = try? await api.libraryBoxCover(id: item.id), let img = UIImage(data: data) {
                if let id = item.boxCoverId, !id.isEmpty {
                    try? data.write(to: AppDatabase.coverURL(id: id), options: .atomic)
                    coverCache[id] = img
                } else {
                    coverCache["box:\(item.id)"] = img
                }
                return img
            }
        }
        return await coverImage(for: item.coverId)
    }

    func chooseArtwork(_ option: String, for item: LibraryItem) async throws {
        try useArtwork(of: await api.chooseArtwork(id: item.id, option: option))
    }

    func uploadArtwork(_ jpeg: Data, for item: LibraryItem) async throws {
        try useArtwork(of: await api.uploadArtwork(id: item.id, jpeg: jpeg))
    }

    func resetArtwork(for item: LibraryItem) async throws {
        try useArtwork(of: await api.resetArtwork(id: item.id))
    }

    /// Takes only the art from the server's reply, so an unsent edit stays.
    private func useArtwork(of saved: LibraryItem) throws {
        coverCache["box:\(saved.id)"] = nil
        try db.write { db in
            try db.execute(
                sql: "UPDATE library_items SET cover_id = ?, box_cover_id = ? WHERE id = ?",
                arguments: [saved.coverId, saved.boxCoverId, saved.id]
            )
        }
        try reload()
    }

    private func savePrices(_ remote: [LibraryItem]) async {
        guard let db else { return }
        do {
            try await db.write { db in
                for item in remote {
                    guard let q = item.value else {
                        // The server no longer trusts its old price, so drop ours too.
                        try db.execute(sql: "DELETE FROM price_quotes WHERE item_id = ?", arguments: [item.id])
                        continue
                    }
                    try db.execute(sql: """
                        INSERT INTO price_quotes (item_id, pc_id, product_name, console_name, url, source, listings, loose_cents, cib_cents, new_cents)
                        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                        ON CONFLICT(item_id) DO UPDATE SET
                            pc_id=excluded.pc_id,
                            product_name=excluded.product_name,
                            console_name=excluded.console_name,
                            url=excluded.url,
                            source=excluded.source,
                            listings=excluded.listings,
                            loose_cents=excluded.loose_cents,
                            cib_cents=excluded.cib_cents,
                            new_cents=excluded.new_cents
                        """, arguments: [
                        item.id, q.pcId, q.productName, q.consoleName, q.url,
                        q.source, q.listings, q.looseCents, q.cibCents, q.newCents,
                    ])
                }
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    /// Saves missing covers for offline use, without loading them into memory.
    private func downloadCovers() {
        guard coverTask == nil else { return }
        let ids = items.filter { $0.deletedAt == nil }.flatMap { [$0.coverId, $0.boxCoverId] }
            .compactMap { $0 }.filter { !$0.isEmpty }
        coverTask = Task {
            for id in ids where isPaired && !CoverFile.exists(id) {
                if let data = try? await api.cover(id: id), UIImage(data: data) != nil {
                    try? data.write(to: AppDatabase.coverURL(id: id), options: .atomic)
                }
            }
            coverTask = nil
        }
    }

    static func loadSort() -> String {
        UserDefaults.standard.string(forKey: "librarySort") == "added" ? "added" : "title"
    }

    static func normalizedServerURL(_ raw: String) -> String {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        if s.hasPrefix("http://") || s.hasPrefix("https://") {
            return s
        }
        return "http://\(s)"
    }
}

enum CoverArtStyle: String {
    case poster
    case box
}

/// Decoded covers, dropped when memory runs short.
private final class CoverCache {
    private let cache = NSCache<NSString, UIImage>()

    init() { cache.totalCostLimit = 100_000_000 }

    subscript(id: String) -> UIImage? {
        get { cache.object(forKey: id as NSString) }
        set {
            guard let img = newValue else { return cache.removeObject(forKey: id as NSString) }
            let pixels = img.size.width * img.scale * img.size.height * img.scale
            cache.setObject(img, forKey: id as NSString, cost: Int(pixels) * 4)
        }
    }

    func removeAll() { cache.removeAllObjects() }
}
