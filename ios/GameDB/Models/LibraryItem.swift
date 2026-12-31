import Foundation
import GRDB

struct LibraryItem: Identifiable, Equatable, Hashable {
    var id: String
    /// Which library the item is in; fixed when it is added.
    var kind: String = MediaLibrary.game.rawValue
    var title: String
    var platform: String
    var igdbPlatformId: Int64?
    var region: String?
    /// Names the release when it isn't the standard one.
    var edition: String? = nil
    var completeness: String
    var notes: String
    var igdbGameId: Int64?
    var coverId: String?
    var boxCoverId: String?
    var barcode: String?
    /// Entered by hand; replaces the market price.
    var manualPriceCents: Int?
    /// Where an album was looked up, and its id there.
    var catalog: String? = nil
    var catalogId: String? = nil
    /// What only this kind of item has, as JSON. See `AlbumDetails`.
    var details: String? = nil
    var createdAt: String
    var updatedAt: String
    var deletedAt: String?
    var syncSeq: Int64
    var dirty: Bool
    var value: PriceQuote?

    static func newLocal(title: String, platform: String, region: String?, completeness: String, notes: String, barcode: String? = nil, edition: String = "", library: MediaLibrary = .game) -> LibraryItem {
        let now = Self.now()
        return LibraryItem(
            id: UUID().uuidString.lowercased(),
            kind: library.rawValue,
            title: title,
            platform: platform,
            igdbPlatformId: nil,
            region: region,
            edition: normalizedEdition(edition),
            completeness: completeness,
            notes: notes,
            igdbGameId: nil,
            coverId: nil,
            boxCoverId: nil,
            barcode: barcode,
            manualPriceCents: nil,
            createdAt: now,
            updatedAt: now,
            deletedAt: nil,
            syncSeq: 0,
            dirty: true,
            value: nil
        )
    }

    var library: MediaLibrary { MediaLibrary(rawValue: kind) ?? .game }

    /// Changes some details and leaves the others. Empty text removes one.
    mutating func setDetails(_ changes: [String: String]) {
        var all: [String: JSONValue] = [:]
        if case .object(let old) = JSONValue(text: details) { all = old }
        for (key, value) in changes {
            all[key] = value.isEmpty ? nil : .string(value)
        }
        details = all.isEmpty ? nil : JSONValue.object(all).text
    }

    static func now() -> String {
        RFC3339.string(Date())
    }

    /// The standard release is nil, as on the server.
    static func normalizedEdition(_ raw: String) -> String? {
        let s = raw.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return ["", "standard", "standard edition", "standard release", "regular edition"].contains(s.lowercased()) ? nil : s
    }

    /// "Game of the Year Edition · EU / UK", or "" for a plain copy.
    func versionLabel(showRegion: Bool) -> String {
        [edition, showRegion ? region.map(Self.regionName) : nil].compactMap { $0 }.joined(separator: " · ")
    }

    static let regions = ["us", "eu", "jp", "au", "other"]

    static func regionName(_ code: String) -> String {
        switch code {
        case "eu": "EU / UK"
        case "other": "Other"
        default: code.uppercased()
        }
    }

    /// Where the barcode's number says the copy was probably sold. Matches
    /// `barcode.Region` on the server.
    var barcodeRegion: String? {
        let code = Self.barcodeKey(barcode ?? "")
        guard code.allSatisfy(\.isNumber) else { return nil }
        if code.count == 12 { return "us" }
        guard code.count == 13, let prefix = Int(code.prefix(2)) else { return nil }
        switch prefix {
        case 45, 49: return "jp"
        case 93: return "au"
        case 30...44, 50, 54, 57, 64, 73, 80...84, 87: return "eu"
        default: return nil
        }
    }

    /// The same for copies that differ only by version.
    var gameKey: String { "\(title.lowercased())|\(platform.lowercased())" }

    /// Whether another copy is the same thing: the same barcode, or the same
    /// game, platform, edition, and region. A copy without a region may be.
    func isSameCopy(as other: LibraryItem) -> Bool {
        guard kind == other.kind else { return false }
        if let code = barcode, !code.isEmpty, Self.barcodeKey(code) == Self.barcodeKey(other.barcode ?? "") { return true }
        let sameGame = Self.nameKey(title) == Self.nameKey(other.title) || (igdbGameId != nil && igdbGameId == other.igdbGameId)
        if library == .movie, let catalogId, let id = other.catalogId {
            // Remakes share a name, and a box may have been renamed.
            guard catalogId == id else { return false }
        } else {
            guard sameGame else { return false }
        }
        if library == .music {
            // Two pressings are different things to own, and so are albums of one
            // name by different artists.
            if let catalogId, let id = other.catalogId {
                guard catalogId == id else { return false }
            } else {
                let artists = [self, other].map { Self.nameKey(AlbumDetails(json: $0.details).artist ?? "") }
                guard artists.contains("") || artists[0] == artists[1] else { return false }
            }
        }
        return Self.nameKey(platform) == Self.nameKey(other.platform)
            && Self.nameKey(edition ?? "") == Self.nameKey(other.edition ?? "")
            && (region == nil || other.region == nil || region == other.region)
    }

    private static func nameKey(_ name: String) -> String {
        name.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: nil).filter { $0.isLetter || $0.isNumber }
    }

    /// The server drops the zero that turns a UPC into an EAN.
    private static func barcodeKey(_ code: String) -> String {
        code.count == 13 && code.hasPrefix("0") ? String(code.dropFirst()) : code
    }

    var copyLabel: String {
        [title, library == .music ? AlbumDetails(json: details).artist : nil, platform, edition ?? "Standard", region.map(Self.regionName)]
            .compactMap { $0 }.joined(separator: " · ")
    }

    func priceCents(quote: PriceQuote?) -> Int? {
        manualPriceCents ?? quote?.cents(for: completeness)
    }

    func touching() -> LibraryItem {
        var copy = self
        // Always later than the version being replaced, or the server, which
        // compares whole seconds, would ignore the edit.
        let previous = RFC3339.date(updatedAt)?.addingTimeInterval(1) ?? .distantPast
        copy.updatedAt = RFC3339.string(max(Date(), previous))
        copy.dirty = true
        return copy
    }
}

extension LibraryItem: Codable {
    enum CodingKeys: String, CodingKey {
        case id, kind, title, platform, region, edition, completeness, notes, catalog, details
        case catalogId = "catalog_id"
        case igdbPlatformId = "igdb_platform_id"
        case igdbGameId = "igdb_game_id"
        case coverId = "cover_id"
        case boxCoverId = "box_cover_id"
        case barcode
        case manualPriceCents = "manual_price_cents"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case deletedAt = "deleted_at"
        case syncSeq = "sync_seq"
        case value
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "game"
        title = try c.decode(String.self, forKey: .title)
        platform = try c.decode(String.self, forKey: .platform)
        igdbPlatformId = try c.decodeIfPresent(Int64.self, forKey: .igdbPlatformId)
        region = try c.decodeIfPresent(String.self, forKey: .region)
        edition = try c.decodeIfPresent(String.self, forKey: .edition)
        completeness = try c.decodeIfPresent(String.self, forKey: .completeness) ?? "unknown"
        notes = try c.decodeIfPresent(String.self, forKey: .notes) ?? ""
        igdbGameId = try c.decodeIfPresent(Int64.self, forKey: .igdbGameId)
        coverId = try c.decodeIfPresent(String.self, forKey: .coverId)
        boxCoverId = try c.decodeIfPresent(String.self, forKey: .boxCoverId)
        if let raw = try c.decodeIfPresent(String.self, forKey: .barcode), !raw.isEmpty {
            barcode = raw
        } else {
            barcode = nil
        }
        manualPriceCents = try c.decodeIfPresent(Int.self, forKey: .manualPriceCents)
        catalog = try c.decodeIfPresent(String.self, forKey: .catalog)
        catalogId = try c.decodeIfPresent(String.self, forKey: .catalogId)
        details = try c.decodeIfPresent(JSONValue.self, forKey: .details)?.text
        createdAt = try c.decode(String.self, forKey: .createdAt)
        updatedAt = try c.decode(String.self, forKey: .updatedAt)
        if let deleted = try c.decodeIfPresent(String.self, forKey: .deletedAt), !deleted.isEmpty {
            deletedAt = deleted
        } else {
            deletedAt = nil
        }
        syncSeq = try c.decodeIfPresent(Int64.self, forKey: .syncSeq) ?? 0
        dirty = false
        value = try c.decodeIfPresent(PriceQuote.self, forKey: .value)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(kind, forKey: .kind)
        try c.encode(title, forKey: .title)
        try c.encode(platform, forKey: .platform)
        try c.encodeIfPresent(igdbPlatformId, forKey: .igdbPlatformId)
        try c.encodeIfPresent(region, forKey: .region)
        try c.encode(completeness, forKey: .completeness)
        try c.encode(notes, forKey: .notes)
        try c.encodeIfPresent(igdbGameId, forKey: .igdbGameId)
        try c.encodeIfPresent(coverId, forKey: .coverId)
        try c.encodeIfPresent(boxCoverId, forKey: .boxCoverId)
        if let barcode {
            try c.encode(barcode, forKey: .barcode)
        } else {
            try c.encodeNil(forKey: .barcode)
        }
        // These two are always sent: the server keeps its own when the key is missing.
        if let edition {
            try c.encode(edition, forKey: .edition)
        } else {
            try c.encodeNil(forKey: .edition)
        }
        if let manualPriceCents {
            try c.encode(manualPriceCents, forKey: .manualPriceCents)
        } else {
            try c.encodeNil(forKey: .manualPriceCents)
        }
        // The server keeps its own when these are missing.
        try c.encodeIfPresent(catalog, forKey: .catalog)
        try c.encodeIfPresent(catalogId, forKey: .catalogId)
        try c.encodeIfPresent(JSONValue(text: details), forKey: .details)
        try c.encode(createdAt, forKey: .createdAt)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encodeIfPresent(deletedAt, forKey: .deletedAt)
        try c.encode(syncSeq, forKey: .syncSeq)
    }
}

extension LibraryItem: FetchableRecord, PersistableRecord {
    static let databaseTableName = "library_items"

    /// Makes room for a CSV of one library. The others aren't in it, so they stay.
    static func deleteAll(in library: MediaLibrary, _ db: Database) throws {
        try db.execute(sql: "DELETE FROM library_items WHERE kind = ?", arguments: [library.rawValue])
    }

    init(row: Row) {
        id = row["id"]
        kind = row["kind"]
        title = row["title"]
        platform = row["platform"]
        igdbPlatformId = row["igdb_platform_id"]
        region = row["region"]
        edition = row["edition"]
        completeness = row["completeness"]
        notes = row["notes"]
        igdbGameId = row["igdb_game_id"]
        coverId = row["cover_id"]
        boxCoverId = row["box_cover_id"]
        barcode = row["barcode"]
        manualPriceCents = row["manual_price_cents"]
        catalog = row["catalog"]
        catalogId = row["catalog_id"]
        details = row["details"]
        createdAt = row["created_at"]
        updatedAt = row["updated_at"]
        deletedAt = row["deleted_at"]
        syncSeq = row["sync_seq"]
        let flag: Int64 = row["dirty"]
        dirty = flag != 0
        value = nil
    }

    func encode(to container: inout PersistenceContainer) {
        container["id"] = id
        container["kind"] = kind
        container["title"] = title
        container["platform"] = platform
        container["igdb_platform_id"] = igdbPlatformId
        container["region"] = region
        container["edition"] = edition
        container["completeness"] = completeness
        container["notes"] = notes
        container["igdb_game_id"] = igdbGameId
        container["cover_id"] = coverId
        container["box_cover_id"] = boxCoverId
        container["barcode"] = barcode
        container["manual_price_cents"] = manualPriceCents
        container["catalog"] = catalog
        container["catalog_id"] = catalogId
        container["details"] = details
        container["created_at"] = createdAt
        container["updated_at"] = updatedAt
        container["deleted_at"] = deletedAt
        container["sync_seq"] = syncSeq
        container["dirty"] = dirty ? 1 : 0
    }
}

struct SearchGame: Codable, Identifiable {
    var id: Int64 { igdbId }
    var igdbId: Int64
    var name: String
    var summary: String?
    var coverUrl: String?
    var firstReleaseDate: String?
    var platforms: [SearchPlatform] = []

    enum CodingKeys: String, CodingKey {
        case igdbId = "igdb_id"
        case name, summary
        case coverUrl = "cover_url"
        case firstReleaseDate = "first_release_date"
        case platforms
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        igdbId = try c.decode(Int64.self, forKey: .igdbId)
        name = try c.decode(String.self, forKey: .name)
        summary = try c.decodeIfPresent(String.self, forKey: .summary)
        coverUrl = try c.decodeIfPresent(String.self, forKey: .coverUrl)
        firstReleaseDate = try c.decodeIfPresent(String.self, forKey: .firstReleaseDate)
        platforms = try c.decodeIfPresent([SearchPlatform].self, forKey: .platforms) ?? []
    }
}

struct SearchPlatform: Codable, Identifiable, Hashable {
    var id: Int64
    var name: String
}

struct BarcodeSearch: Codable {
    var barcode: String
    var productTitle: String?
    var query: String?
    var source: String?
    var platformHint: String?
    var platform: String?
    var edition: String?
    var region: String?
    var lookupError: String?
    var games: [SearchGame]
    var owned: [OwnedCopy]

    enum CodingKeys: String, CodingKey {
        case barcode, query, source, games, owned
        case productTitle = "product_title"
        case platformHint = "platform_hint"
        case platform, edition, region
        case lookupError = "lookup_error"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        barcode = try c.decode(String.self, forKey: .barcode)
        productTitle = try c.decodeIfPresent(String.self, forKey: .productTitle)
        query = try c.decodeIfPresent(String.self, forKey: .query)
        source = try c.decodeIfPresent(String.self, forKey: .source)
        platformHint = try c.decodeIfPresent(String.self, forKey: .platformHint)
        platform = try c.decodeIfPresent(String.self, forKey: .platform)
        edition = try c.decodeIfPresent(String.self, forKey: .edition)
        region = try c.decodeIfPresent(String.self, forKey: .region)
        lookupError = try c.decodeIfPresent(String.self, forKey: .lookupError)
        games = try c.decodeIfPresent([SearchGame].self, forKey: .games) ?? []
        owned = try c.decodeIfPresent([OwnedCopy].self, forKey: .owned) ?? []
    }

    /// The region a new copy starts with: US when the barcode doesn't tell.
    var startingRegion: String {
        region.flatMap { LibraryItem.regions.contains($0) ? $0 : nil } ?? "us"
    }
}

struct OwnedCopy: Codable, Identifiable {
    var id: String
    var title: String
    var platform: String
    var region: String?
    var edition: String?

    var label: String {
        [title, platform, edition ?? "Standard", region.map(LibraryItem.regionName)].compactMap { $0 }.joined(separator: " · ")
    }
}

/// The releases of one game to choose from, and the copies already owned.
struct GameVersions: Codable {
    struct Version: Codable, Identifiable {
        var id: String { edition }
        var igdbId: Int64
        /// Empty for the standard release.
        var edition: String
        var coverUrl: String?

        enum CodingKeys: String, CodingKey {
            case igdbId = "igdb_id"
            case edition
            case coverUrl = "cover_url"
        }
    }

    var title: String
    /// The edition that the requested IGDB id stands for.
    var selected: String
    var versions: [Version]
    var owned: [OwnedCopy]

    /// The IGDB entry for an edition, or the game's own when IGDB has none.
    func igdbId(for edition: String) -> Int64? {
        let wanted = (LibraryItem.normalizedEdition(edition) ?? "").lowercased()
        return (versions.first { $0.edition.lowercased() == wanted } ?? versions.first { $0.edition.isEmpty })?.igdbId
    }
}

enum RFC3339 {
    static func string(_ date: Date) -> String {
        internet.string(from: date)
    }

    // Formatters are slow to make, and the grid formats a date in every cell.
    private static let internet = ISO8601DateFormatter()
    private static let label: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(secondsFromGMT: 0)
        f.dateFormat = "MMM d, yyyy"
        return f
    }()

    static func date(_ raw: String) -> Date? {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return nil }
        if let d = internet.date(from: s) { return d }
        let iso = ISO8601DateFormatter()
        iso.formatOptions = [.withFullDate]
        if let d = iso.date(from: s) { return d }
        let df = DateFormatter()
        df.locale = Locale(identifier: "en_US_POSIX")
        df.timeZone = TimeZone(secondsFromGMT: 0)
        for format in ["MMM d, yyyy", "MMMM d, yyyy", "yyyy-MM-dd", "M/d/yyyy"] {
            df.dateFormat = format
            if let d = df.date(from: s) { return d }
        }
        return nil
    }

    /// CLZ added dates are stored as UTC midnight; show that calendar day.
    static func addedLabel(_ raw: String) -> String {
        guard let d = date(raw) else { return raw }
        return label.string(from: d)
    }
}
