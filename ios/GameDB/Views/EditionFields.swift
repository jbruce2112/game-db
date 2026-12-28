import SwiftUI

/// The edition of a copy: free text, common names, and the editions IGDB lists
/// for the game with their covers.
struct EditionFields: View {
    @Environment(LibraryStore.self) private var store
    @Binding var edition: String
    @Binding var versions: GameVersions?
    var gameId: Int64?
    var platformId: Int64?
    /// Start from the edition that `gameId` itself stands for.
    var adoptSelected = false

    private static let common = [
        "Collector's Edition", "Limited Edition", "Special Edition", "Deluxe Edition", "Game of the Year Edition",
        "Launch Edition", "Steelbook", "Foil cover", "Greatest Hits", "PlayStation Hits", "Platinum", "Platinum Hits",
        "Player's Choice", "Nintendo Selects",
    ]

    var body: some View {
        HStack {
            TextField("Edition (blank for standard)", text: $edition)
            Menu {
                Button("Standard") { edition = "" }
                ForEach(Self.common, id: \.self) { name in
                    Button(name) { edition = name }
                }
            } label: {
                Image(systemName: "chevron.up.chevron.down")
            }
            .accessibilityLabel("Common editions")
        }
        .task(id: [gameId, platformId]) { await load() }
        if let list = versions?.versions, list.count > 1 {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(alignment: .top, spacing: 10) {
                    ForEach(list) { tile($0) }
                }
            }
        }
    }

    private func tile(_ version: GameVersions.Version) -> some View {
        let active = (LibraryItem.normalizedEdition(edition) ?? "").lowercased() == version.edition.lowercased()
        return Button {
            edition = version.edition
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                RoundedRectangle(cornerRadius: 6)
                    .fill(Color(white: 0.12))
                    .frame(width: 78, height: 104)
                    .overlay {
                        AsyncImage(url: version.coverUrl.flatMap(URL.init(string:))) { phase in
                            if case .success(let image) = phase {
                                image.resizable().scaledToFill()
                            }
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 6))
                    .overlay {
                        RoundedRectangle(cornerRadius: 6)
                            .strokeBorder(active ? Color.accentColor : .clear, lineWidth: 2)
                    }
                Text(version.edition.isEmpty ? "Standard" : version.edition)
                    .font(.caption2)
                    .foregroundStyle(active ? .primary : .secondary)
                    .lineLimit(2)
                    .frame(width: 78, alignment: .leading)
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    private func load() async {
        versions = nil
        guard let gameId, store.isPaired, store.igdbConfigured else { return }
        let found = try? await store.api.versions(gameId: gameId, platformId: platformId)
        if Task.isCancelled { return }
        versions = found
        if adoptSelected, edition.isEmpty, let found {
            edition = found.selected
        }
    }
}

/// Adds a copy of a game already on the shelf, with only the version to fill in.
struct AddVersionView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var item: LibraryItem

    @State private var edition = ""
    @State private var versions: GameVersions?
    @State private var region = ""
    @State private var completeness = ""
    @State private var barcode = ""
    @State private var notes = ""
    @State private var saving = false
    @State private var error: String?

    private var siblings: [LibraryItem] {
        store.items.filter { ($0.deletedAt ?? "").isEmpty && $0.gameKey == item.gameKey }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Title", value: item.title)
                    LabeledContent("Platform", value: item.platform)
                }
                Section("On the shelf") {
                    ForEach(siblings) { copy in
                        Text([copy.edition ?? "Standard", copy.region.map(LibraryItem.regionName)].compactMap { $0 }.joined(separator: " · "))
                    }
                }
                Section("New version") {
                    EditionFields(edition: $edition, versions: $versions, gameId: item.igdbGameId, platformId: item.igdbPlatformId)
                    RegionPicker(region: $region)
                    Picker("Completeness", selection: $completeness) {
                        Text("Select…").tag("")
                        Text("Loose").tag("loose")
                        Text("CIB").tag("cib")
                        Text("New / sealed").tag("new")
                    }
                    TextField("Barcode", text: $barcode)
                        .keyboardType(.numberPad)
                    TextField("Notes", text: $notes, axis: .vertical)
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
            }
            .navigationTitle("Add version")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Add") { Task { await save() } }
                        .disabled(saving || !AddGameView.completenessChosen(completeness))
                }
            }
            .onAppear { region = item.region ?? "" }
        }
    }

    private func save() async {
        saving = true
        defer { saving = false }
        let code = barcode.filter(\.isNumber)
        var copy = LibraryItem.newLocal(
            title: item.title,
            platform: item.platform,
            region: region.isEmpty ? nil : region,
            completeness: completeness,
            notes: notes,
            barcode: code.isEmpty ? nil : code,
            edition: edition
        )
        copy.igdbPlatformId = item.igdbPlatformId
        copy.igdbGameId = versions?.igdbId(for: edition) ?? item.igdbGameId
        // The server fetches the cover while adding. If it can't be reached, the
        // copy is kept here and synced later; the shared id prevents a duplicate.
        if let gameId = copy.igdbGameId, store.isPaired, store.igdbConfigured,
           let saved = try? await store.api.createFromIGDB(
               gameId: gameId,
               platformId: copy.igdbPlatformId,
               region: copy.region,
               completeness: copy.completeness,
               barcode: copy.barcode,
               notes: copy.notes,
               title: copy.title,
               platform: copy.platform,
               edition: copy.edition,
               id: copy.id
           ) {
            copy = saved
        }
        do {
            try store.add(copy)
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

struct RegionPicker: View {
    @Binding var region: String

    var body: some View {
        Picker("Region", selection: $region) {
            Text("—").tag("")
            ForEach(["us", "eu", "jp", "au", "other"], id: \.self) { code in
                Text(LibraryItem.regionName(code)).tag(code)
            }
        }
    }
}
