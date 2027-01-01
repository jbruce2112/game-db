import Foundation

enum APIError: LocalizedError {
    case unauthorized
    case server(String)
    case badURL

    var errorDescription: String? {
        switch self {
        case .unauthorized: "Unauthorized"
        case .server(let s): s
        case .badURL: "Invalid server URL"
        }
    }
}

struct SyncResponse: Codable {
    var cursor: Int64
    var changes: [LibraryItem]
}

final class APIClient {
    private var baseURL: URL?
    private var token: String?
    private let session: URLSession = {
        let c = URLSessionConfiguration.default
        c.timeoutIntervalForRequest = 20
        return URLSession(configuration: c)
    }()

    func configure(baseURL: URL, token: String?) {
        self.baseURL = baseURL
        self.token = token
    }

    func login(baseURL: URL, password: String) async throws -> String {
        self.baseURL = baseURL
        let body = try JSONEncoder().encode(["password": password])
        var req = URLRequest(url: baseURL.appending(path: "v1/auth/login"))
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = body
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        let parsed = try JSONDecoder().decode(TokenResponse.self, from: data)
        self.token = parsed.token
        return parsed.token
    }

    func logout() async throws {
        var req = try request(path: "/v1/auth/logout", method: "POST")
        req.httpBody = Data("{}".utf8)
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let (data, resp) = try await session.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode == 204 { return }
        try throwIfNeeded(resp, data: data)
    }

    func me() async throws -> MeResponse {
        let (data, resp) = try await session.data(for: try request(path: "/v1/auth/me", method: "GET"))
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(MeResponse.self, from: data)
    }

    func importCSV(_ data: Data, library: MediaLibrary) async throws -> Int {
        var req = try request(url: try url("/v1/library/import", kind: library.rawValue), method: "POST")
        req.setValue("text/csv", forHTTPHeaderField: "Content-Type")
        req.httpBody = data
        let (body, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: body)
        return try JSONDecoder().decode(ImportResponse.self, from: body).imported
    }

    func libraryItems(kind: String) async throws -> [LibraryItem] {
        let (data, resp) = try await session.data(for: try request(url: try url("/v1/library", kind: kind), method: "GET"))
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(LibraryEnvelope.self, from: data).items
    }

    func sync(cursor: Int64, changes: [LibraryItem], kinds: [String]) async throws -> SyncResponse {
        struct Body: Codable { var cursor: Int64; var changes: [LibraryItem]; var kinds: [String] }
        var req = try request(path: "/v1/sync", method: "POST")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(Body(cursor: cursor, changes: changes, kinds: kinds))
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(SyncResponse.self, from: data)
    }

    func searchBarcode(_ q: String) async throws -> BarcodeSearch {
        var comps = URLComponents(url: try url("/v1/search/barcode"), resolvingAgainstBaseURL: false)!
        comps.queryItems = [URLQueryItem(name: "q", value: q)]
        let req = try request(url: comps.url!, method: "GET")
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(BarcodeSearch.self, from: data)
    }

    func search(q: String) async throws -> [SearchGame] {
        var comps = URLComponents(url: try url("/v1/search/games"), resolvingAgainstBaseURL: false)!
        comps.queryItems = [URLQueryItem(name: "q", value: q)]
        let req = try request(url: comps.url!, method: "GET")
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(SearchEnvelope.self, from: data).games
    }

    /// Pressings by barcode, catalog number, or artist and album.
    func searchAlbums(_ text: String, format: String) async throws -> AlbumSearch {
        try await lookup("/v1/search/albums", ["q": text, "format": format])
    }

    /// The pressings of an album that `suggestAlbums` gave.
    func albumPressings(_ albumId: String, format: String) async throws -> AlbumSearch {
        try await lookup("/v1/search/albums", ["album": albumId, "format": format])
    }

    /// Albums whose title or artist is being typed.
    func suggestAlbums(_ text: String) async throws -> [SuggestedAlbum] {
        try await lookup("/v1/suggest/albums", ["q": text], as: AlbumSuggestions.self).albums
    }

    /// Films, sets and shows by barcode or title. Those from about the year come first.
    func searchMovies(_ text: String, year: String = "") async throws -> MovieSearch {
        try await lookup("/v1/search/movies", year.isEmpty ? ["q": text] : ["q": text, "year": year])
    }

    /// The films of a set or the seasons of a show that `searchMovies` gave.
    func movieParts(_ id: String) async throws -> MovieParts {
        try await lookup("/v1/movies/parts", ["id": id])
    }

    private func lookup<T: Decodable>(_ path: String, _ query: [String: String], as type: T.Type = T.self) async throws -> T {
        var comps = URLComponents(url: try url(path), resolvingAgainstBaseURL: false)!
        comps.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) }
        let (data, resp) = try await session.data(for: try request(url: comps.url!, method: "GET"))
        try throwIfNeeded(resp, data: data)
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return try decoder.decode(T.self, from: data)
    }

    func versions(gameId: Int64, platformId: Int64?) async throws -> GameVersions {
        var comps = URLComponents(url: try url("/v1/games/\(gameId)/versions"), resolvingAgainstBaseURL: false)!
        if let platformId {
            comps.queryItems = [URLQueryItem(name: "platform", value: String(platformId))]
        }
        let (data, resp) = try await session.data(for: try request(url: comps.url!, method: "GET"))
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(GameVersions.self, from: data)
    }

    func checkPrice(title: String, platform: String, barcode: String?, edition: String? = nil) async throws -> PriceCheckResult {
        var comps = URLComponents(url: try url("/v1/prices/check"), resolvingAgainstBaseURL: false)!
        var items: [URLQueryItem] = []
        if !title.isEmpty { items.append(URLQueryItem(name: "title", value: title)) }
        if !platform.isEmpty { items.append(URLQueryItem(name: "platform", value: platform)) }
        if let barcode, !barcode.isEmpty { items.append(URLQueryItem(name: "barcode", value: barcode)) }
        if let edition, !edition.isEmpty { items.append(URLQueryItem(name: "edition", value: edition)) }
        comps.queryItems = items
        let req = try request(url: comps.url!, method: "GET")
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try PriceCheckResult.decode(from: data)
    }

    func createFromIGDB(gameId: Int64, platformId: Int64?, region: String?, completeness: String, barcode: String? = nil, notes: String = "", title: String? = nil, platform: String? = nil, edition: String? = nil, id: String) async throws -> LibraryItem {
        struct Body: Codable {
            var id: String
            var notes: String
            var igdbGameId: Int64
            var igdbPlatformId: Int64?
            var region: String?
            var completeness: String
            var barcode: String?
            var title: String?
            var platform: String?
            var edition: String?
            enum CodingKeys: String, CodingKey {
                case igdbGameId = "igdb_game_id"
                case igdbPlatformId = "igdb_platform_id"
                case id, notes, region, completeness, barcode, title, platform, edition
            }
        }
        var req = try request(path: "/v1/library", method: "POST")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(Body(
            id: id, notes: notes, igdbGameId: gameId, igdbPlatformId: platformId, region: region, completeness: completeness, barcode: barcode,
            title: title, platform: platform, edition: edition
        ))
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(LibraryItem.self, from: data)
    }

    func clearCache() async throws {
        let req = try request(path: "/v1/cache/clear", method: "POST")
        let (data, resp) = try await session.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode == 204 { return }
        try throwIfNeeded(resp, data: data)
    }

    func cover(id: String) async throws -> Data {
        let req = try request(path: "/v1/covers/\(id)", method: "GET")
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return data
    }

    func libraryBoxCover(id: String) async throws -> Data {
        let req = try request(path: "/v1/library/\(id)/box-cover", method: "GET")
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return data
    }

    func artwork(id: String, query: String) async throws -> ArtworkChoices {
        var comps = URLComponents(url: try url("/v1/library/\(id)/artwork"), resolvingAgainstBaseURL: false)!
        if !query.isEmpty {
            comps.queryItems = [URLQueryItem(name: "q", value: query)]
        }
        let (data, resp) = try await session.data(for: try request(url: comps.url!, method: "GET"))
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(ArtworkChoices.self, from: data)
    }

    func chooseArtwork(id: String, option: String) async throws -> LibraryItem {
        try await changeArtwork(id: id, method: "PUT", type: "application/json", body: JSONEncoder().encode(["option": option]))
    }

    func uploadArtwork(id: String, jpeg: Data) async throws -> LibraryItem {
        try await changeArtwork(id: id, method: "PUT", type: "image/jpeg", body: jpeg)
    }

    func resetArtwork(id: String) async throws -> LibraryItem {
        try await changeArtwork(id: id, method: "DELETE", type: nil, body: nil)
    }

    private func changeArtwork(id: String, method: String, type: String?, body: Data?) async throws -> LibraryItem {
        var req = try request(path: "/v1/library/\(id)/artwork", method: method)
        req.setValue(type, forHTTPHeaderField: "Content-Type")
        req.httpBody = body
        let (data, resp) = try await session.data(for: req)
        try throwIfNeeded(resp, data: data)
        return try JSONDecoder().decode(LibraryItem.self, from: data)
    }

    private func request(path: String, method: String) throws -> URLRequest {
        try request(url: try url(path), method: method)
    }

    private func request(url: URL, method: String) throws -> URLRequest {
        var req = URLRequest(url: url)
        req.httpMethod = method
        if let token {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        return req
    }

    private func url(_ path: String) throws -> URL {
        guard let baseURL else { throw APIError.badURL }
        let trimmed = path.hasPrefix("/") ? String(path.dropFirst()) : path
        return baseURL.appending(path: trimmed)
    }

    private func url(_ path: String, kind: String) throws -> URL {
        try url(path).appending(queryItems: [URLQueryItem(name: "kind", value: kind)])
    }

    private func throwIfNeeded(_ resp: URLResponse, data: Data) throws {
        guard let http = resp as? HTTPURLResponse else { return }
        if http.statusCode == 401 { throw APIError.unauthorized }
        if (200..<300).contains(http.statusCode) { return }
        if let obj = try? JSONDecoder().decode(ErrorBody.self, from: data) {
            throw APIError.server(obj.error)
        }
        throw APIError.server("HTTP \(http.statusCode)")
    }
}

private struct TokenResponse: Codable { var token: String }
struct MeResponse: Decodable {
    var igdbConfigured: Bool
    var pricechartingConfigured: Bool
    var boxArtConfigured: Bool
    var albumSearch: Bool
    var albumSuggestions: Bool
    var movieSearch: Bool
    var tmdbConfigured: Bool
    /// The libraries both this app and the server know. Older servers list none
    /// and would save an album as a game.
    var kinds: [String]
    enum CodingKeys: String, CodingKey {
        case igdbConfigured = "igdb_configured"
        case pricechartingConfigured = "pricecharting_configured"
        case pricesConfigured = "prices_configured"
        case ebayConfigured = "ebay_configured"
        case tgdbConfigured = "tgdb_configured"
        case boxArtConfigured = "box_art_configured"
        case albumSearch = "album_search"
        case albumSuggestions = "album_suggestions"
        case movieSearch = "movie_search"
        case tmdbConfigured = "tmdb_configured"
        case kinds
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        igdbConfigured = try c.decodeIfPresent(Bool.self, forKey: .igdbConfigured) ?? false
        let prices = try c.decodeIfPresent(Bool.self, forKey: .pricesConfigured) ?? false
        let ebay = try c.decodeIfPresent(Bool.self, forKey: .ebayConfigured) ?? false
        let pc = try c.decodeIfPresent(Bool.self, forKey: .pricechartingConfigured) ?? false
        pricechartingConfigured = prices || ebay || pc
        // Servers from before LaunchBox art only report TheGamesDB.
        let tgdb = try c.decodeIfPresent(Bool.self, forKey: .tgdbConfigured) ?? false
        boxArtConfigured = try c.decodeIfPresent(Bool.self, forKey: .boxArtConfigured) ?? tgdb
        albumSearch = try c.decodeIfPresent(Bool.self, forKey: .albumSearch) ?? false
        albumSuggestions = try c.decodeIfPresent(Bool.self, forKey: .albumSuggestions) ?? false
        movieSearch = try c.decodeIfPresent(Bool.self, forKey: .movieSearch) ?? false
        tmdbConfigured = try c.decodeIfPresent(Bool.self, forKey: .tmdbConfigured) ?? false
        let known = try c.decodeIfPresent([String].self, forKey: .kinds) ?? []
        kinds = MediaLibrary.allCases.filter { $0 == .game || known.contains($0.rawValue) }.map(\.rawValue)
    }
}
private struct SearchEnvelope: Codable { var games: [SearchGame] }
private struct LibraryEnvelope: Codable { var items: [LibraryItem] }
private struct ImportResponse: Codable { var imported: Int }
private struct ErrorBody: Codable { var error: String }
