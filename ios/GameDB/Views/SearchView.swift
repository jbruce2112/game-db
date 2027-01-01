import SwiftUI

/// Looks through every library at once.
struct SearchView: View {
    @Environment(LibraryStore.self) private var store
    @State private var text = ""

    var body: some View {
        let results = store.search(text)
        NavigationStack {
            List {
                ForEach(results, id: \.library) { group in
                    Section("\(group.library.title) · \(group.items.count)") {
                        ForEach(group.items) { item in
                            NavigationLink(value: item) { row(item) }
                        }
                    }
                }
            }
            .overlay {
                if text.trimmingCharacters(in: .whitespaces).isEmpty {
                    ContentUnavailableView(
                        "Search your library",
                        systemImage: "magnifyingglass",
                        description: Text("Find anything by title or edition, albums by artist, label, or song, and movies by director.")
                    )
                } else if results.isEmpty {
                    ContentUnavailableView.search(text: text)
                }
            }
            .navigationTitle("Search")
            .navigationDestination(for: LibraryItem.self) { GameDetailView(itemID: $0.id) }
            .searchable(text: $text, prompt: store.libraries.count > 1 ? "Games, music and movies" : "Games")
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
        }
    }

    private func row(_ item: LibraryItem) -> some View {
        HStack(spacing: 12) {
            CoverView(item: item)
                .frame(width: 44, height: 56)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title).lineLimit(2)
                Text([store.album(of: item).artist, item.platform, item.edition].compactMap { $0 }.joined(separator: " · "))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
    }
}
