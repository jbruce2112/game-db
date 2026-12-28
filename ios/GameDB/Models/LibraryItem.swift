import Foundation
import GRDB

struct LibraryItem: Identifiable, Equatable, Hashable {
    var id: String
    var title: String
    var platform: String
    var igdbPlatformId: Int64?
    var region: String?
    var completeness: String
    var notes: String
    var igdbGameId: Int64?
    var coverId: String?
    var boxCoverId: String?
    var barcode: String?
    /// Entered by hand; replaces the market price.
    var manualPriceCents: Int?
    var createdAt: String
    var updatedAt: String
    var deletedAt: String?
    var syncSeq: Int64
    var dirty: Bool
    var value: PriceQuote?

    static func newLocal(title: String, platform: String, region: String?, completeness: String, notes: String, barcode: String? = nil) -> LibraryItem {
        let now = Self.now()
        return LibraryItem(
            id: UUID().uuidString.lowercased(),
            title: title,
            platform: platform,
            igdbPlatformId: nil,
            region: region,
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

    static func now() -> String {
        RFC3339.string(Date())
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
        case id, title, platform, region, completeness, notes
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
        title = try c.decode(String.self, forKey: .title)
        platform = try c.decode(String.self, forKey: .platform)
        igdbPlatformId = try c.decodeIfPresent(Int64.self, forKey: .igdbPlatformId)
        region = try c.decodeIfPresent(String.self, forKey: .region)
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
        // Always sent: the server keeps its price when the key is missing.
        if let manualPriceCents {
            try c.encode(manualPriceCents, forKey: .manualPriceCents)
        } else {
            try c.encodeNil(forKey: .manualPriceCents)
        }
        try c.encode(createdAt, forKey: .createdAt)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encodeIfPresent(deletedAt, forKey: .deletedAt)
        try c.encode(syncSeq, forKey: .syncSeq)
    }
}

extension LibraryItem: FetchableRecord, PersistableRecord {
    static let databaseTableName = "library_items"

    init(row: Row) {
        id = row["id"]
        title = row["title"]
        platform = row["platform"]
        igdbPlatformId = row["igdb_platform_id"]
        region = row["region"]
        completeness = row["completeness"]
        notes = row["notes"]
        igdbGameId = row["igdb_game_id"]
        coverId = row["cover_id"]
        boxCoverId = row["box_cover_id"]
        barcode = row["barcode"]
        manualPriceCents = row["manual_price_cents"]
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
        container["title"] = title
        container["platform"] = platform
        container["igdb_platform_id"] = igdbPlatformId
        container["region"] = region
        container["completeness"] = completeness
        container["notes"] = notes
        container["igdb_game_id"] = igdbGameId
        container["cover_id"] = coverId
        container["box_cover_id"] = boxCoverId
        container["barcode"] = barcode
        container["manual_price_cents"] = manualPriceCents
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
    var lookupError: String?
    var games: [SearchGame]
    var owned: [OwnedCopy]

    enum CodingKeys: String, CodingKey {
        case barcode, query, source, games, owned
        case productTitle = "product_title"
        case platformHint = "platform_hint"
        case platform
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
        lookupError = try c.decodeIfPresent(String.self, forKey: .lookupError)
        games = try c.decodeIfPresent([SearchGame].self, forKey: .games) ?? []
        owned = try c.decodeIfPresent([OwnedCopy].self, forKey: .owned) ?? []
    }
}

struct OwnedCopy: Codable, Identifiable {
    var id: String
    var title: String
    var platform: String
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
