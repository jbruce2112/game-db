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
