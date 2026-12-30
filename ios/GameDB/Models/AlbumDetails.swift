import Foundation

/// What an album has besides the fields that every item has. The item keeps it as
/// JSON text, so that fields a newer server adds aren't lost.
struct AlbumDetails: Decodable, Equatable {
    struct Disc: Decodable, Equatable {
        var format: String?
        var title: String?
        var tracks: [Track]
    }

    struct Track: Decodable, Equatable {
        /// As printed, such as "A1" on a record.
        var number: String
        var title: String
        var seconds: Int?
        /// Set when it isn't the album's.
        var artist: String?

        var length: String? {
            seconds.map { String(format: "%d:%02d", $0 / 60, $0 % 60) }
        }
    }

    var artist: String?
    /// To sort under, such as "Bowie, David".
    var artistSort: String?
    /// A year, a month, or a day, such as "1977-02-04".
    var released: String?
    var firstReleased: String?
    var country: String?
    var label: String?
    var catalogNumber: String?
    /// What is in the package, such as "2 × 12\" Vinyl".
    var media: String?
    /// Tells this pressing from others like it.
    var pressing: String?
    var discs: [Disc]?

    /// Everything a search looks through.
    var searchText: String {
        let songs = (discs ?? []).flatMap(\.tracks).flatMap { [$0.title, $0.artist] }
        return ([artist, label, catalogNumber] + songs).compactMap { $0 }.joined(separator: "\n")
    }

    /// Orders albums by artist, then by when they first came out. Those without an
    /// artist come last.
    func isBefore(_ other: AlbumDetails) -> Bool? {
        let a = artistSort ?? artist ?? "", b = other.artistSort ?? other.artist ?? ""
        if a.isEmpty != b.isEmpty { return b.isEmpty }
        let order = a.localizedCaseInsensitiveCompare(b)
        if order != .orderedSame { return order == .orderedAscending }
        let x = firstReleased ?? released ?? "9999", y = other.firstReleased ?? other.released ?? "9999"
        return x == y ? nil : x < y
    }

    /// MusicBrainz has codes of its own for Europe and for everywhere.
    static func countryName(_ code: String) -> String {
        switch code {
        case "XE": "Europe"
        case "XW": "Worldwide"
        default: Locale(identifier: "en_US").localizedString(forRegionCode: code) ?? code
        }
    }

    init() {}

    init(json: String?) {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        self = json.flatMap { try? decoder.decode(AlbumDetails.self, from: Data($0.utf8)) } ?? AlbumDetails()
    }
}

/// One pressing of an album in the catalog.
struct AlbumRelease: Decodable, Identifiable {
    var id: String
    var title: String
    var artist: String
    var artistSort: String
    var date: String
    var country: String
    var label: String
    var catalogNumber: String
    var barcode: String
    /// The library's name for it, such as "Vinyl".
    var format: String
    var media: String
    var note: String
    var tracks: Int
    var edition: String
    var region: String
    var coverUrl: String
    var albumCoverUrl: String

    /// "United States · 1977 · 12\" Vinyl · BSK 3010"
    var summary: String {
        [country.isEmpty ? "" : AlbumDetails.countryName(country), String(date.prefix(4)), media, catalogNumber]
            .filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// Whether every word typed is somewhere in what tells this pressing from
    /// others. A catalog number may be typed without its spaces.
    func matches(_ typed: String) -> Bool {
        let squeezed = catalogNumber.filter { $0.isLetter || $0.isNumber }
        let all = [title, artist, country, summary, date, label, squeezed, note].joined(separator: " ")
        return typed.split(whereSeparator: \.isWhitespace).allSatisfy { all.localizedCaseInsensitiveContains($0) }
    }

    /// The album as it is saved. The server adds the tracks and the cover.
    func item(scanned: String, fallbackFormat: String) -> LibraryItem {
        let code = scanned.isEmpty ? barcode.filter(\.isNumber) : scanned
        var item = LibraryItem.newLocal(
            title: title,
            platform: [format, fallbackFormat].first { !$0.isEmpty } ?? "CD",
            region: region.isEmpty ? nil : region,
            completeness: "unknown",
            notes: "",
            barcode: [8, 12, 13].contains(code.count) ? code : nil,
            edition: edition,
            library: .music
        )
        item.catalog = "musicbrainz"
        item.catalogId = id
        item.setDetails([
            "artist": artist, "artist_sort": artistSort, "released": date, "country": country, "label": label,
            "catalog_number": catalogNumber, "media": media, "pressing": note,
        ])
        return item
    }
}

/// An album in general, whatever its pressings.
struct SuggestedAlbum: Decodable, Identifiable, Equatable {
    var id: String
    var title: String
    var artist: String
    /// When it first came out: a year, a month, or a day.
    var released: String
    /// Such as "Album", "Single" or "Live".
    var type: String
    var coverUrl: String

    /// "Fleetwood Mac · 1977"
    var summary: String {
        [artist, String(released.prefix(4)), type == "Album" ? "" : type].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// Whether there is enough to complete. A barcode isn't a name, but "1984" is.
    static func canSuggest(_ text: String) -> Bool {
        let letters = text.filter { $0.isLetter || $0.isNumber }
        return letters.count >= 3 && !(letters.count >= 6 && letters.allSatisfy(\.isNumber))
    }
}

struct AlbumSuggestions: Decodable {
    var albums: [SuggestedAlbum]
}

struct AlbumSearch: Decodable {
    /// Empty when the search wasn't for a barcode.
    var barcode: String
    var releases: [AlbumRelease]
}

/// Any JSON, to pass on what this version of the app doesn't know.
enum JSONValue: Codable, Equatable {
    case null, bool(Bool), int(Int), double(Double), string(String), array([JSONValue]), object([String: JSONValue])

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let v = try? c.decode(String.self) {
            self = .string(v)
        } else if let v = try? c.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? c.decode(Int.self) {
            self = .int(v)
        } else if let v = try? c.decode(Double.self) {
            self = .double(v)
        } else if let v = try? c.decode([JSONValue].self) {
            self = .array(v)
        } else {
            self = .object(try c.decode([String: JSONValue].self))
        }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let v): try c.encode(v)
        case .int(let v): try c.encode(v)
        case .double(let v): try c.encode(v)
        case .string(let v): try c.encode(v)
        case .array(let v): try c.encode(v)
        case .object(let v): try c.encode(v)
        }
    }

    init?(text: String?) {
        guard let text, let value = try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8)) else { return nil }
        self = value
    }

    /// The same value always gives the same text.
    var text: String? {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return (try? encoder.encode(self)).flatMap { String(data: $0, encoding: .utf8) }
    }
}
