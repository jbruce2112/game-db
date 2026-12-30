import CoreGraphics

/// The libraries in the app. The raw value is an item's `kind`, as on the server.
enum MediaLibrary: String, CaseIterable, Identifiable {
    case game, music, movie

    var id: String { rawValue }

    var title: String {
        switch self {
        case .game: "Games"
        case .music: "Music"
        case .movie: "Movies"
        }
    }

    var item: String { self == .music ? "album" : rawValue }
    var items: String { item + "s" }
    var itemTitle: String { item.capitalized }
    var itemsTitle: String { items.capitalized }
    var itemWithArticle: String { self == .music ? "an album" : "a \(item)" }

    /// What an item's `platform` means here.
    var formatLabel: String { self == .game ? "Platform" : "Format" }
    var formatsLabel: String { formatLabel + "s" }

    /// Offered next to the format field; anything else can be typed.
    var commonFormats: [String] {
        switch self {
        case .game: []
        case .music: ["CD", "Vinyl", "Cassette"]
        case .movie: ["4K Ultra HD", "Blu-ray", "DVD", "VHS"]
        }
    }

    var commonEditions: [String] {
        switch self {
        case .game: [
            "Collector's Edition", "Limited Edition", "Special Edition", "Deluxe Edition", "Game of the Year Edition",
            "Launch Edition", "Steelbook", "Foil cover", "Greatest Hits", "PlayStation Hits", "Platinum", "Platinum Hits",
            "Player's Choice", "Nintendo Selects",
        ]
        case .music: ["Deluxe Edition", "Remastered", "Limited Edition", "Anniversary Edition", "Colored vinyl"]
        case .movie: ["Steelbook", "Collector's Edition", "Limited Edition", "Director's Cut", "Criterion Collection"]
        }
    }

    /// The shape of a cover that isn't there yet, width to height.
    var coverRatio: CGFloat {
        switch self {
        case .game: 3 / 4
        case .music: 1
        case .movie: 2 / 3
        }
    }

    /// How an exported CSV's name starts.
    var fileName: String { self == .game ? "game-db" : title.lowercased() }
}

/// Names short enough for a row of buttons.
enum PlatformName {
    private static let short = [
        "nintendo entertainment system": "NES", "super nintendo entertainment system": "SNES", "super nintendo": "SNES",
        "nintendo 64": "N64", "nintendo gamecube": "GameCube", "nintendo wii": "Wii", "nintendo wii u": "Wii U",
        "nintendo switch": "Switch", "nintendo switch 2": "Switch 2", "nintendo ds": "DS", "nintendo 3ds": "3DS",
        "nintendo game boy": "Game Boy", "game boy color": "GBC", "nintendo game boy color": "GBC",
        "game boy advance": "GBA", "nintendo game boy advance": "GBA", "nintendo virtual boy": "Virtual Boy",
        "playstation": "PS1", "playstation 2": "PS2", "playstation 3": "PS3", "playstation 4": "PS4", "playstation 5": "PS5",
        "playstation portable": "PSP", "playstation vita": "PS Vita", "xbox series x|s": "Series X|S",
        "sega genesis": "Genesis", "sega mega drive/genesis": "Genesis", "sega dreamcast": "Dreamcast",
        "sega saturn": "Saturn", "sega game gear": "Game Gear", "sega master system": "Master System",
        "sega master system/mark iii": "Master System", "pc (microsoft windows)": "PC", "4k ultra hd": "4K",
    ]

    /// Short names for platforms shown together. Two that would look the same keep
    /// their full names.
    static func labels(for names: [String]) -> [String: String] {
        var uses: [String: Int] = [:]
        let pairs = names.map { ($0, short[$0.lowercased()] ?? $0) }
        for (_, label) in pairs { uses[label, default: 0] += 1 }
        return Dictionary(pairs.map { ($0, uses[$1] == 1 ? $1 : $0) }, uniquingKeysWith: { a, _ in a })
    }
}
