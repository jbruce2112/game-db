import Foundation

/// Says what an add button waits for.
enum StillNeeded {
    static func note(_ fields: KeyValuePairs<String, Bool>) -> String? {
        let missing = fields.filter { !$0.value }.map(\.key)
        return missing.isEmpty ? nil : "Still needed: " + missing.joined(separator: ", ")
    }
}

/// An item's fields while they are edited, as typed.
struct ItemDraft: Equatable {
    var title: String
    var platform: String
    var region: String
    var edition: String
    var completeness: String
    var notes: String
    var barcode: String
    var price: String
    var artist: String
    var released: String
    var label: String
    var catalogNumber: String
    var director: String
    var discRegion: String

    init(item: LibraryItem) {
        title = item.title
        platform = item.platform
        region = item.region ?? ""
        edition = item.edition ?? ""
        completeness = item.completeness
        notes = item.notes
        barcode = item.barcode ?? ""
        price = item.manualPriceCents.map { String(format: "%d.%02d", $0 / 100, $0 % 100) } ?? ""
        let album = item.library == .music ? AlbumDetails(json: item.details) : AlbumDetails()
        artist = album.artist ?? ""
        let movie = item.library == .movie ? MovieDetails(json: item.details) : MovieDetails()
        released = album.released ?? movie.released ?? ""
        director = movie.director ?? ""
        discRegion = movie.discRegion ?? ""
        label = album.label ?? ""
        catalogNumber = album.catalogNumber ?? ""
    }

    var priceIsValid: Bool { Self.trimmed(price).isEmpty || PriceQuote.parseUSD(price) != nil }

    var canSave: Bool { !Self.trimmed(title).isEmpty && !Self.trimmed(platform).isEmpty && priceIsValid }

    /// The item with these fields. The details that aren't here stay.
    func applied(to item: LibraryItem, versions: GameVersions? = nil) -> LibraryItem {
        var next = item.touching()
        next.title = Self.trimmed(title)
        next.platform = Self.trimmed(platform)
        next.region = region.isEmpty ? nil : region
        next.edition = LibraryItem.normalizedEdition(edition)
        if next.edition != item.edition, let id = versions?.igdbId(for: edition) {
            // Moves the copy to that edition's IGDB entry, and so to its cover.
            next.igdbGameId = id
        }
        next.completeness = completeness
        next.notes = notes
        let code = barcode.filter(\.isNumber)
        next.barcode = code.isEmpty ? nil : code
        next.manualPriceCents = PriceQuote.parseUSD(price)
        if item.library == .music {
            let album = AlbumDetails(json: item.details)
            var changes: [String: String] = [:]
            for (key, value, old) in [
                ("artist", artist, album.artist), ("released", released, album.released),
                ("label", label, album.label), ("catalog_number", catalogNumber, album.catalogNumber),
            ] {
                let text = Self.trimmed(value)
                if text != old ?? "" { changes[key] = text }
            }
            // The name to sort under belonged to the old artist.
            if changes["artist"] != nil { changes["artist_sort"] = "" }
            if !changes.isEmpty { next.setDetails(changes) }
        }
        if item.library == .movie {
            let movie = MovieDetails(json: item.details)
            var changes: [String: String] = [:]
            for (key, value, old) in [
                ("released", released, movie.released), ("director", director, movie.director), ("disc_region", discRegion, movie.discRegion),
            ] {
                let text = Self.trimmed(value)
                if text != old ?? "" { changes[key] = text }
            }
            if !changes.isEmpty { next.setDetails(changes) }
        }
        return next
    }

    private static func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespaces) }
}
