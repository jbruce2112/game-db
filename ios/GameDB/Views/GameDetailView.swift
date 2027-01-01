import SwiftUI

/// One item, to read. Edit opens the form.
struct GameDetailView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var itemID: String

    @State private var editing: LibraryItem?
    @State private var addingVersion = false
    @State private var changingArtwork = false
    @State private var askingToDelete = false
    @State private var error: String?

    private var item: LibraryItem? {
        store.items.first(where: { $0.id == itemID && ($0.deletedAt ?? "").isEmpty })
    }

    var body: some View {
        List {
            if let item {
                header(item)
                value(item)
                details(item)
                if item.library == .music { AlbumTracks(item: item) }
                if item.library == .movie { FilmList(item: item) }
                if let quote = store.quotes[item.id] { market(quote) }
                if item.library == .game {
                    Section {
                        Button("Add another version", systemImage: "plus.square.on.square") { addingVersion = true }
                    }
                }
            } else {
                Text("Not found")
            }
        }
        .navigationTitle(item?.library.itemTitle ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if item != nil {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button("Edit") { editing = item }
                    Menu("More", systemImage: "ellipsis") {
                        if let item, store.isPaired {
                            Button(item.library == .game ? "Change artwork" : "Change picture", systemImage: "photo") { changingArtwork = true }
                        }
                        Button("Delete", systemImage: "trash", role: .destructive) { askingToDelete = true }
                    }
                }
            }
        }
        .sheet(item: $editing) { EditItemView(item: $0) }
        .sheet(isPresented: $addingVersion) {
            if let item { AddVersionView(item: item) }
        }
        .sheet(isPresented: $changingArtwork) {
            if let item { ArtworkPickerView(item: item) }
        }
        .alert("Delete \(item?.title ?? "")?", isPresented: $askingToDelete) {
            Button("Delete", role: .destructive) {
                guard let item else { return }
                do {
                    try store.delete(item)
                    dismiss()
                } catch {
                    self.error = error.localizedDescription
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(store.isPaired ? "It is removed from this phone and the server." : "It is removed from your library.")
        }
        .alert("Couldn't delete it", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK") {}
        } message: {
            Text(error ?? "")
        }
    }

    private func header(_ item: LibraryItem) -> some View {
        Section {
            VStack(spacing: 8) {
                CoverView(item: item)
                    .frame(maxWidth: 220, maxHeight: 300)
                    .padding(.bottom, 8)
                if store.isPaired, (item.coverId ?? "").isEmpty, (item.boxCoverId ?? "").isEmpty {
                    Button("Add a picture") { changingArtwork = true }
                        .buttonStyle(.borderless)
                        .font(.subheadline)
                }
                Text(item.title)
                    .font(.title2.bold())
                    .multilineTextAlignment(.center)
                if let artist = store.album(of: item).artist {
                    Text(artist)
                }
                Text([item.platform, item.edition ?? (item.library == .game ? "Standard" : nil)].compactMap { $0 }.joined(separator: " · "))
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity)
            .listRowBackground(Color.clear)
        }
    }

    @ViewBuilder
    private func value(_ item: LibraryItem) -> some View {
        if let cents = item.priceCents(quote: store.quotes[item.id]) {
            Section {
                LabeledContent(item.manualPriceCents == nil ? "Market price" : "My price") {
                    Text(PriceQuote.usd(cents))
                        .fontWeight(.semibold)
                        .foregroundStyle(.tint)
                }
            }
        }
    }

    private func details(_ item: LibraryItem) -> some View {
        let album = store.album(of: item)
        let movie = store.movie(of: item)
        return Section("Details") {
            if let region = item.region { LabeledContent("Region", value: LibraryItem.regionName(region)) }
            if item.library == .game { LabeledContent("Completeness", value: completeness(item.completeness)) }
            row("Released", album.released ?? movie.released)
            row("Director", movie.director)
            row("Disc region", movie.discRegion.map(MovieDetails.discRegionName))
            row("Label", album.label)
            row("Catalog number", album.catalogNumber)
            row("Barcode", item.barcode)
            LabeledContent("Added to collection", value: RFC3339.addedLabel(item.createdAt))
            if !item.notes.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Notes")
                    Text(item.notes).foregroundStyle(.secondary)
                }
                .textSelection(.enabled)
            }
        }
    }

    @ViewBuilder
    private func row(_ label: String, _ text: String?) -> some View {
        if let text, !text.isEmpty {
            LabeledContent(label, value: text).textSelection(.enabled)
        }
    }

    private func completeness(_ code: String) -> String {
        ["loose": "Loose", "cib": "CIB", "new": "New / sealed"][code] ?? "Unknown"
    }

    private func market(_ quote: PriceQuote) -> some View {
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

    private func marketPrice(_ cents: Int?) -> String {
        cents.map(PriceQuote.usd) ?? "Not enough data"
    }
}
