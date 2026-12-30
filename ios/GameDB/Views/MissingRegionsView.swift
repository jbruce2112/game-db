import SwiftUI

/// Sets the region of games that have none, many at once. Nothing changes until Save.
struct MissingRegionsView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    /// Choices made here, by item id. Games without one keep the guess.
    @State private var picks: [String: String] = [:]
    @State private var platform = ""
    @State private var error: String?

    var body: some View {
        let all = store.gamesWithoutRegion
        let platforms = Dictionary(grouping: all, by: \.platform).mapValues(\.count)
        // Saving the last game of a platform takes it off the list.
        let selected = platforms[platform] == nil ? "" : platform
        let shown = selected.isEmpty ? all : all.filter { $0.platform == selected }
        let ready = shown.filter { !choice($0).isEmpty }
        NavigationStack {
            Group {
                if all.isEmpty {
                    ContentUnavailableView("Every game has a region", systemImage: "checkmark.circle")
                } else {
                    List {
                        Section {
                            Picker("Platform", selection: Binding(get: { selected }, set: { platform = $0 })) {
                                Text("All (\(all.count))").tag("")
                                ForEach(platforms.keys.sorted(), id: \.self) { name in
                                    Text("\(name) (\(platforms[name] ?? 0))").tag(name)
                                }
                            }
                        } footer: {
                            if let error {
                                Text(error).foregroundStyle(.red)
                            } else {
                                Text("Nothing changes until you save.")
                            }
                        }
                        group("Guessed from the barcode", shown.filter { $0.barcodeRegion != nil })
                        group("No guess", shown.filter { $0.barcodeRegion == nil })
                    }
                }
            }
            .navigationTitle("Missing regions")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
                if !all.isEmpty {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Save \(ready.count)") { save(ready) }
                            .disabled(ready.isEmpty)
                    }
                }
            }
            .interactiveDismissDisabled(!picks.isEmpty)
        }
    }

    @ViewBuilder
    private func group(_ title: String, _ items: [LibraryItem]) -> some View {
        if !items.isEmpty {
            Section {
                Menu("Set all \(items.count) to…") {
                    ForEach(LibraryItem.regions, id: \.self) { code in
                        Button(LibraryItem.regionName(code)) { pick(code, for: items) }
                    }
                    Button("Not set") { pick("", for: items) }
                }
                ForEach(items) { item in
                    Picker(selection: Binding(get: { choice(item) }, set: { pick($0, for: [item]) })) {
                        Text("Not set").tag("")
                        ForEach(LibraryItem.regions, id: \.self) { code in
                            Text(LibraryItem.regionName(code)).tag(code)
                        }
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.title)
                            Text([item.platform, item.edition].compactMap { $0 }.joined(separator: " · "))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            } header: {
                Text("\(title) (\(items.count))")
            }
        }
    }

    private func choice(_ item: LibraryItem) -> String {
        picks[item.id] ?? item.barcodeRegion ?? ""
    }

    private func pick(_ region: String, for items: [LibraryItem]) {
        for item in items { picks[item.id] = region }
    }

    private func save(_ items: [LibraryItem]) {
        error = nil
        do {
            try store.fillRegions(Dictionary(items.map { ($0.id, choice($0)) }, uniquingKeysWith: { first, _ in first }))
            for item in items { picks[item.id] = nil }
            if store.gamesWithoutRegion.isEmpty { dismiss() }
        } catch {
            self.error = error.localizedDescription
        }
    }
}
