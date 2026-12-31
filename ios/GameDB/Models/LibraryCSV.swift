import Foundation

enum LibraryCSV {
    static let header = [
        "id", "title", "platform", "region", "completeness", "notes",
        "igdb_game_id", "igdb_platform_id", "barcode", "created_at", "updated_at", "manual_price", "edition",
    ]

    /// These follow in a CSV of albums or movies. The server gets the rest from the catalog.
    static let musicHeader = ["artist", "label", "catalog_number", "released", "catalog", "catalog_id"]
    static let movieHeader = ["released", "director", "disc_region", "catalog", "catalog_id"]

    private static func extraHeader(_ library: MediaLibrary) -> [String] {
        switch library {
        case .game: []
        case .music: musicHeader
        case .movie: movieHeader
        }
    }

    static func string(from items: [LibraryItem]) -> String {
        let library = items.first?.library ?? .game
        var lines = [(header + extraHeader(library)).map(escape).joined(separator: ",")]
        for it in items {
            var row = [
                it.id,
                it.title,
                it.platform,
                it.region ?? "",
                it.completeness,
                it.notes,
                it.igdbGameId.map(String.init) ?? "",
                it.igdbPlatformId.map(String.init) ?? "",
                it.barcode ?? "",
                it.createdAt,
                it.updatedAt,
                it.manualPriceCents.map { String(format: "%d.%02d", $0 / 100, $0 % 100) } ?? "",
                it.edition ?? "",
            ]
            switch library {
            case .game: break
            case .music:
                let d = AlbumDetails(json: it.details)
                row += [d.artist, d.label, d.catalogNumber, d.released, it.catalog, it.catalogId].map { $0 ?? "" }
            case .movie:
                let d = MovieDetails(json: it.details)
                row += [d.released, d.director, d.discRegion, it.catalog, it.catalogId].map { $0 ?? "" }
            }
            lines.append(row.map(escape).joined(separator: ","))
        }
        return "\u{FEFF}" + lines.joined(separator: "\r\n") + "\r\n"
    }

    static func fileURL(from items: [LibraryItem], library: MediaLibrary) throws -> URL {
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone(secondsFromGMT: 0)
        let name = "\(library.fileName)-\(formatter.string(from: Date())).csv"
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        try string(from: items).data(using: .utf8)!.write(to: url, options: .atomic)
        return url
    }

    private static func escape(_ field: String) -> String {
        if field.contains(where: { $0 == "," || $0 == "\"" || $0 == "\n" || $0 == "\r" }) {
            return "\"\(field.replacingOccurrences(of: "\"", with: "\"\""))\""
        }
        return field
    }

    static func parse(_ raw: String, library: MediaLibrary = .game) throws -> [LibraryItem] {
        var text = raw
        if text.hasPrefix("\u{FEFF}") {
            text.removeFirst()
        }
        let rows = try records(from: text)
        guard let header = rows.first else { throw CSVError.empty }
        var idx: [String: Int] = [:]
        for (i, name) in header.enumerated() {
            idx[name.lowercased().trimmingCharacters(in: .whitespaces)] = i
        }
        // Albums and movies have a format, which is stored as the platform.
        idx["platform"] = idx["platform"] ?? idx["format"]
        guard idx["title"] != nil, idx["platform"] != nil else {
            throw CSVError.missingColumns
        }
        func get(_ row: [String], _ key: String) -> String {
            guard let i = idx[key], i < row.count else { return "" }
            return row[i].trimmingCharacters(in: .whitespaces)
        }
        var seen = Set<String>()
        var items: [LibraryItem] = []
        let now = LibraryItem.now()
        for row in rows.dropFirst() {
            let title = get(row, "title")
            let platform = get(row, "platform")
            if title.isEmpty && platform.isEmpty && get(row, "id").isEmpty { continue }
            if title.isEmpty || platform.isEmpty { throw CSVError.missingTitlePlatform }
            var id = get(row, "id").lowercased()
            if id.count != 36 { id = UUID().uuidString.lowercased() }
            if seen.contains(id) { throw CSVError.duplicateID }
            seen.insert(id)
            let createdRaw = [get(row, "created_at"), get(row, "added date"), get(row, "date added")].first { !$0.isEmpty } ?? ""
            let created = RFC3339.date(createdRaw).map(RFC3339.string) ?? (createdRaw.isEmpty ? now : createdRaw)
            let updatedRaw = get(row, "updated_at")
            let updated = RFC3339.date(updatedRaw).map(RFC3339.string) ?? (updatedRaw.isEmpty ? created : updatedRaw)
            var item = LibraryItem(
                id: id,
                kind: library.rawValue,
                title: title,
                platform: platform,
                igdbPlatformId: Int64(get(row, "igdb_platform_id")),
                region: {
                    let r = get(row, "region").lowercased()
                    return ["us", "eu", "jp", "au", "other"].contains(r) ? r : nil
                }(),
                edition: LibraryItem.normalizedEdition(get(row, "edition")),
                completeness: {
                    let c = get(row, "completeness").lowercased()
                    return ["loose", "cib", "new"].contains(c) ? c : "unknown"
                }(),
                notes: get(row, "notes"),
                igdbGameId: Int64(get(row, "igdb_game_id")),
                coverId: nil,
                boxCoverId: nil,
                barcode: {
                    let b = get(row, "barcode").filter(\.isNumber)
                    return b.isEmpty ? nil : b
                }(),
                manualPriceCents: PriceQuote.parseUSD(get(row, "manual_price")),
                createdAt: created,
                updatedAt: updated,
                deletedAt: nil,
                syncSeq: 0,
                dirty: true,
                value: nil
            )
            if library != .game {
                let typed = extraHeader(library).filter { !$0.hasPrefix("catalog") || $0 == "catalog_number" }
                item.setDetails(Dictionary(uniqueKeysWithValues: typed.map { ($0, get(row, $0)) }))
                if !get(row, "catalog").isEmpty, !get(row, "catalog_id").isEmpty {
                    item.catalog = get(row, "catalog")
                    item.catalogId = get(row, "catalog_id")
                }
            }
            items.append(item)
        }
        if items.isEmpty { throw CSVError.empty }
        return items
    }

    enum CSVError: LocalizedError {
        case empty, missingColumns, missingTitlePlatform, duplicateID, malformed, otherLibrary
        var errorDescription: String? {
            switch self {
            case .empty: "CSV has no rows"
            case .missingColumns: "CSV must include title and platform columns"
            case .missingTitlePlatform: "Each row needs a title and platform"
            case .duplicateID: "CSV contains duplicate ids"
            case .malformed: "Could not parse CSV"
            case .otherLibrary: "This CSV belongs to another library"
            }
        }
    }

    private static func records(from text: String) throws -> [[String]] {
        var rows: [[String]] = []
        var row: [String] = []
        var field = ""
        var inQuotes = false
        var i = text.startIndex
        while i < text.endIndex {
            let ch = text[i]
            if inQuotes {
                if ch == "\"" {
                    let next = text.index(after: i)
                    if next < text.endIndex, text[next] == "\"" {
                        field.append("\"")
                        i = next
                    } else {
                        inQuotes = false
                    }
                } else {
                    field.append(ch)
                }
            } else {
                switch ch {
                case "\"":
                    inQuotes = true
                case ",":
                    row.append(field)
                    field = ""
                // Swift reads CRLF, which our own export writes, as one character.
                case "\n", "\r\n":
                    row.append(field)
                    rows.append(row)
                    row = []
                    field = ""
                case "\r":
                    break
                default:
                    field.append(ch)
                }
            }
            i = text.index(after: i)
        }
        if inQuotes { throw CSVError.malformed }
        if !field.isEmpty || !row.isEmpty {
            row.append(field)
            rows.append(row)
        }
        return rows
    }
}
