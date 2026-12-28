import SwiftUI

struct GameDetailView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var itemID: String

    @State private var title = ""
    @State private var platform = ""
    @State private var region = ""
    @State private var completeness = "unknown"
    @State private var notes = ""
    @State private var barcode = ""
    @State private var price = ""

    private var item: LibraryItem? {
        store.items.first(where: { $0.id == itemID && ($0.deletedAt ?? "").isEmpty })
    }

    var body: some View {
        Form {
            if let item {
                Section {
                    CoverView(item: item)
                        .frame(maxWidth: 220, maxHeight: 360)
                        .frame(maxWidth: .infinity)
                        .listRowBackground(Color.clear)
                }
                Section("Details") {
                    TextField("Title", text: $title)
                    TextField("Platform", text: $platform)
                    Picker("Region", selection: $region) {
                        Text("—").tag("")
                        Text("US").tag("us")
                        Text("EU").tag("eu")
                        Text("JP").tag("jp")
                        Text("AU").tag("au")
                        Text("Other").tag("other")
                    }
                    Picker("Completeness", selection: $completeness) {
                        Text("Unknown").tag("unknown")
                        Text("Loose").tag("loose")
                        Text("CIB").tag("cib")
                        Text("New / sealed").tag("new")
                    }
                    TextField("Barcode", text: $barcode)
                        .keyboardType(.numberPad)
                    TextField("My price (blank uses market price)", text: $price)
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
                    Button("Delete", role: .destructive) {
                        try? store.delete(item)
                        dismiss()
                    }
                }
            } else {
                Text("Not found")
            }
        }
        .navigationTitle("Game")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { load() }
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
        completeness = item.completeness
        notes = item.notes
        barcode = item.barcode ?? ""
        price = item.manualPriceCents.map { String(format: "%d.%02d", $0 / 100, $0 % 100) } ?? ""
    }

    private func save(_ item: LibraryItem) {
        var next = item.touching()
        next.title = title
        next.platform = platform
        next.region = region.isEmpty ? nil : region
        next.completeness = completeness
        next.notes = notes
        let code = barcode.filter(\.isNumber)
        next.barcode = code.isEmpty ? nil : code
        next.manualPriceCents = PriceQuote.parseUSD(price)
        try? store.upsert(next)
        dismiss()
    }
}
