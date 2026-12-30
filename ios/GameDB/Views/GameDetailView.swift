import SwiftUI

struct GameDetailView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var itemID: String

    @State private var title = ""
    @State private var platform = ""
    @State private var region = ""
    @State private var edition = ""
    @State private var versions: GameVersions?
    @State private var addingVersion = false
    @State private var changingArtwork = false
    @State private var completeness = "unknown"
    @State private var notes = ""
    @State private var barcode = ""
    @State private var price = ""
    @State private var artist = ""
    @State private var released = ""
    @State private var label = ""
    @State private var catalogNumber = ""

    private var item: LibraryItem? {
        store.items.first(where: { $0.id == itemID && ($0.deletedAt ?? "").isEmpty })
    }

    var body: some View {
        Form {
            if let item {
                Section {
                    VStack(spacing: 12) {
                        CoverView(item: item)
                            .frame(maxWidth: 220, maxHeight: 360)
                        if store.isPaired {
                            Button(item.library == .game ? "Change artwork" : (item.coverId ?? "").isEmpty ? "Add a picture" : "Change picture") { changingArtwork = true }
                                .buttonStyle(.borderless)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Color.clear)
                }
                Section("Details") {
                    TextField("Title", text: $title)
                    if item.library == .music { TextField("Artist", text: $artist) }
                    if item.library == .game {
                        TextField("Platform", text: $platform)
                    } else {
                        FormatField(format: $platform, library: item.library)
                    }
                    EditionFields(edition: $edition, versions: $versions, gameId: item.igdbGameId, platformId: item.igdbPlatformId, library: item.library)
                    RegionPicker(region: $region)
                    if item.library == .game {
                        Picker("Completeness", selection: $completeness) {
                            Text("Unknown").tag("unknown")
                            Text("Loose").tag("loose")
                            Text("CIB").tag("cib")
                            Text("New / sealed").tag("new")
                        }
                    }
                    if item.library == .music {
                        TextField("Released", text: $released)
                        TextField("Label", text: $label)
                        TextField("Catalog number", text: $catalogNumber)
                    }
                    TextField("Barcode", text: $barcode)
                        .keyboardType(.numberPad)
                    TextField(item.library == .game ? "My price (blank uses market price)" : "My price", text: $price)
                        .keyboardType(.decimalPad)
                    if !priceIsValid {
                        Text("Enter an amount like 24.99.")
                            .font(.caption)
                            .foregroundStyle(.red)
                    }
                    TextField("Notes", text: $notes, axis: .vertical)
                        .lineLimit(3...6)
                    LabeledContent("Added to collection", value: RFC3339.addedLabel(item.createdAt))
                }
                if item.library == .music { AlbumTracks(item: item) }
                if let quote = store.quotes[item.id] {
                    Section(quote.source == "ebay" ? "eBay asking" : "PriceCharting") {
                        LabeledContent("Match", value: quote.productName)
                        if !quote.consoleName.isEmpty {
                            LabeledContent("Console", value: quote.consoleName)
                        }
                        if let n = quote.listings, n > 0 {
                            LabeledContent("Listings", value: String(n))
                        }
                        LabeledContent("Loose", value: marketPrice(quote.looseCents))
                        LabeledContent("CIB", value: marketPrice(quote.cibCents))
                        LabeledContent("New", value: marketPrice(quote.newCents))
                        if let url = URL(string: quote.url), !quote.url.isEmpty {
                            Link(quote.source == "ebay" ? "See listings on eBay" : "Open on PriceCharting", destination: url)
                        }
                    }
                }
                Section {
                    Button("Save") { save(item) }
                        .disabled(!priceIsValid)
                    if item.library == .game {
                        Button("Add another version") { addingVersion = true }
                    }
                    Button("Delete", role: .destructive) {
                        try? store.delete(item)
                        dismiss()
                    }
                }
            } else {
                Text("Not found")
            }
        }
        .navigationTitle(item?.library.itemTitle ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { load() }
        .sheet(isPresented: $addingVersion) {
            if let item { AddVersionView(item: item) }
        }
        .sheet(isPresented: $changingArtwork) {
            if let item { ArtworkPickerView(item: item) }
        }
    }

    private var priceIsValid: Bool {
        price.trimmingCharacters(in: .whitespaces).isEmpty || PriceQuote.parseUSD(price) != nil
    }

    private func marketPrice(_ cents: Int?) -> String {
        cents.map(PriceQuote.usd) ?? "Not enough data"
    }

    private func load() {
        guard let item else { return }
        title = item.title
        platform = item.platform
        region = item.region ?? ""
        edition = item.edition ?? ""
        completeness = item.completeness
        notes = item.notes
        barcode = item.barcode ?? ""
        let album = store.album(of: item)
        artist = album.artist ?? ""
        released = album.released ?? ""
        label = album.label ?? ""
        catalogNumber = album.catalogNumber ?? ""
        price = item.manualPriceCents.map { String(format: "%d.%02d", $0 / 100, $0 % 100) } ?? ""
    }

    private func save(_ item: LibraryItem) {
        var next = item.touching()
        next.title = title
        next.platform = platform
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
            let album = store.album(of: item)
            var changes: [String: String] = [:]
            for (key, value, old) in [
                ("artist", artist, album.artist), ("released", released, album.released),
                ("label", label, album.label), ("catalog_number", catalogNumber, album.catalogNumber),
            ] {
                let text = value.trimmingCharacters(in: .whitespaces)
                if text != old ?? "" { changes[key] = text }
            }
            // The name to sort under belonged to the old artist.
            if changes["artist"] != nil { changes["artist_sort"] = "" }
            if !changes.isEmpty { next.setDetails(changes) }
        }
        try? store.upsert(next)
        dismiss()
    }
}
