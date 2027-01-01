import Foundation

/// What a movie has besides the fields that every item has. The item keeps it as
/// JSON text, so that fields a newer server adds aren't lost.
struct MovieDetails: Decodable, Equatable {
    /// A film, or a season of a show.
    struct Film: Decodable, Equatable {
        /// The film's in TMDB, or the season's number.
        var id: Int
        var title: String
        var released: String?
        var minutes: Int?
        var director: String?
        /// Only for a season of a show, where 0 is the specials.
        var season: Int?
        var episodes: Int?
        var creator: String?
        var overview: String?

        /// "1999 · Lana Wachowski · 2 h 16 min"
        var summary: String {
            [released.map { String($0.prefix(4)) }, director ?? creator, minutes.map(Self.duration), episodes.map { "\($0) episodes" }]
                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        }

        private static func duration(_ minutes: Int) -> String {
            minutes < 60 ? "\(minutes) min" : "\(minutes / 60) h \(minutes % 60) min"
        }
    }

    /// Typed by hand. What TMDB says is only in `films`.
    var released: String?
    var director: String?
    /// Which players the disc works in, such as "1" or "B".
    var discRegion: String?
    /// What is in the box. The server gets it.
    var films: [Film]?

    /// Everything a search looks through.
    var searchText: String {
        let names = (films ?? []).flatMap { [$0.title, $0.director, $0.creator] }
        return ([director] + names).compactMap { $0 }.joined(separator: "\n")
    }

    static let discRegions: [(code: String, name: String)] = [
        ("1", "DVD 1: US, Canada"), ("2", "DVD 2: Europe, Japan"), ("3", "DVD 3: Southeast Asia"),
        ("4", "DVD 4: Australia, Latin America"), ("5", "DVD 5: Africa, Russia, India"), ("6", "DVD 6: China"),
        ("A", "Blu-ray A: Americas, Japan"), ("B", "Blu-ray B: Europe, Australia"), ("C", "Blu-ray C: Asia"),
        ("free", "Region free"),
    ]

    static func discRegionName(_ code: String) -> String {
        discRegions.first { $0.code == code }?.name ?? code
    }

    /// TMDB's page for a film or season of an item.
    static func page(catalogId: String, film: Int) -> URL? {
        let parts = catalogId.split(separator: "/")
        let path = parts.count > 1 && parts[0] == "tv" ? "tv/\(parts[1])/season/\(film)" : "movie/\(film)"
        return URL(string: "https://www.themoviedb.org/\(path)")
    }

    init() {}

    init(json: String?) {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        self = json.flatMap { try? decoder.decode(MovieDetails.self, from: Data($0.utf8)) } ?? MovieDetails()
    }
}

struct MovieSearch: Decodable {
    /// Empty when the search wasn't for a barcode.
    var barcode: String
    /// What shops call the disc.
    var productTitle: String
    /// The name without what the shop added. The next three come from it too.
    var title: String
    var format: String
    var edition: String
    var region: String
    var seasons: [Int]?
    var allSeasons: Bool
    var lookupError: String?
    var matches: [MovieMatch]

    /// Digits, with the spaces a barcode is printed with. "1917" is a film.
    static func isCode(_ text: String) -> Bool {
        text.count >= 6 && text.allSatisfy { $0.isNumber || $0 == " " || $0 == "-" }
    }

    /// The year that a typed release date starts with, or empty.
    static func year(in released: String) -> String {
        let digits = released.trimmingCharacters(in: .whitespaces).prefix { $0.isASCII && $0.isNumber }
        return digits.count == 4 ? String(digits) : ""
    }
}

/// A film, a set of films, or a show in TMDB.
struct MovieMatch: Decodable, Identifiable, Equatable {
    /// Such as "movie/603", "collection/2344" or "tv/1396".
    var id: String
    /// "movie", "set" or "tv".
    var kind: String
    var title: String
    var released: String
    var overview: String
    var posterUrl: String

    var year: String { String(released.prefix(4)) }

    /// Whether an item has this film, or any season of this show.
    func isIn(_ item: LibraryItem) -> Bool {
        guard item.catalog == "tmdb", let owned = item.catalogId else { return false }
        if kind == "tv" { return owned.hasPrefix(id + "/") }
        guard kind == "movie", owned.hasPrefix("movie/") else { return false }
        return owned.dropFirst(6).split(separator: ",").contains(id.dropFirst(6))
    }
}

/// The films of a set, or the seasons of a show.
struct MovieParts: Decodable {
    struct Part: Decodable, Identifiable, Equatable {
        var number: Int
        var title: String
        var released: String
        var episodes: Int?

        var id: Int { number }
    }

    /// What goes before the numbers in the id to save: "movie/" or "tv/1396/".
    var prefix: String
    var title: String
    var parts: [Part]
}

/// Several films or seasons that are one item on the shelf.
struct MovieBox: Equatable {
    var prefix: String
    var name: String
    var parts: [MovieParts.Part]
    var picked: Set<Int>

    var isFilms: Bool { prefix == "movie/" }

    /// A box that starts with one film.
    init(film: MovieMatch) {
        prefix = "movie/"
        name = ""
        parts = []
        picked = []
        put(film)
    }

    /// Everything in a set, or the seasons that the shop's name says.
    init(_ found: MovieParts, kind: String, seasons: [Int], allSeasons: Bool) {
        prefix = found.prefix
        name = found.title
        parts = found.parts
        let numbers = found.parts.map(\.number)
        if kind == "set" {
            picked = Set(numbers)
        } else {
            picked = Set(numbers.filter { allSeasons ? $0 > 0 : seasons.contains($0) })
        }
    }

    mutating func put(_ film: MovieMatch) {
        guard let number = Int(film.id.dropFirst(6)) else { return }
        if !parts.contains(where: { $0.number == number }) {
            parts.append(.init(number: number, title: film.title, released: film.released))
        }
        picked.insert(number)
    }

    private var inOrder: [MovieParts.Part] { parts.filter { picked.contains($0.number) } }

    /// The same for the same box, in the order the parts are listed.
    var catalogId: String { prefix + inOrder.map { String($0.number) }.joined(separator: ",") }

    var suggestedTitle: String {
        let chosen = inOrder
        if isFilms { return name.isEmpty ? chosen.map(\.title).joined(separator: " / ") : name }
        guard let first = chosen.first, let last = chosen.last else { return name }
        if chosen.count == 1 { return "\(name): \(first.title)" }
        if parts.allSatisfy({ $0.number <= 0 || picked.contains($0.number) }) { return "\(name): The Complete Series" }
        let numbers = chosen.map(\.number)
        let inARow = zip(numbers, numbers.dropFirst()).allSatisfy { $1 == $0 + 1 }
        return "\(name): Seasons " + (inARow ? "\(first.number)–\(last.number)" : numbers.map(String.init).joined(separator: ", "))
    }
}
