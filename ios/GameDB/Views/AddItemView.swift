import SwiftUI
import UIKit

/// Adds an album or movie by hand. Works without a server.
struct AddItemView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var library: MediaLibrary
    /// Offers albums while the title is typed, and closes once one is tapped. Gets
    /// what is in the barcode field too.
    var onPickAlbum: ((SuggestedAlbum, String) -> Void)?
    /// Offers films while the title is typed. Called for a set or show, whose films
    /// or seasons are picked outside the form, with what the form holds.
    var onPickBox: ((MovieMatch, MovieSearch, LibraryItem) -> Void)?
    var onAdded: () -> Void

    @State private var title: String
    // Format and region stay for the next one, since shelves are usually added in order.
    @State private var format: String
    @State private var region: String
    @State private var edition: String
    @State private var barcode: String
    @State private var artist: String
    @State private var released = ""
    @State private var label = ""
    @State private var catalogNumber = ""
    @State private var director = ""
    @State private var discRegion = ""
    @State private var notes = ""
    @State private var addedCount = 0
    @State private var lastAdded = ""
    @State private var error: String?
    @State private var showScanner = false
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false
    /// Which field was typed in last. Text that came filled in was already looked up.
    @State private var lastTyped: NameField?
    /// The film in TMDB that this is.
    @State private var film: MovieMatch?
    @FocusState private var focus: NameField?

    private enum NameField { case title, artist, released }

    init(
        library: MediaLibrary, title: String = "", artist: String = "", format: String = "", barcode: String = "",
        edition: String = "", region: String = "us",
        onPickAlbum: ((SuggestedAlbum, String) -> Void)? = nil,
        onPickBox: ((MovieMatch, MovieSearch, LibraryItem) -> Void)? = nil, onAdded: @escaping () -> Void = {}
    ) {
        self.library = library
        self.onPickAlbum = onPickAlbum
        self.onPickBox = onPickBox
        self.onAdded = onAdded
        _title = State(initialValue: title)
        _artist = State(initialValue: artist)
        _format = State(initialValue: format)
        _barcode = State(initialValue: barcode)
        _edition = State(initialValue: edition)
        _region = State(initialValue: region)
    }

    private var draft: LibraryItem {
        let code = barcode.filter(\.isNumber)
        var item = LibraryItem.newLocal(
            title: title.trimmingCharacters(in: .whitespaces),
            platform: format.trimmingCharacters(in: .whitespaces),
            region: region.isEmpty ? nil : region,
            completeness: "unknown",
            notes: notes,
            barcode: code.isEmpty ? nil : code,
            edition: edition,
            library: library
        )
        if library == .music {
            item.setDetails([
                "artist": artist, "released": released, "label": label, "catalog_number": catalogNumber,
            ].mapValues { $0.trimmingCharacters(in: .whitespaces) })
        }
        if library == .movie {
            if let film {
                item.catalog = "tmdb"
                item.catalogId = film.id
            }
            item.setDetails([
                "released": released, "director": director, "disc_region": discRegion,
            ].mapValues { $0.trimmingCharacters(in: .whitespaces) })
        }
        return item
    }

    var body: some View {
        NavigationStack {
            Form {
                if addedCount > 0 {
                    Section {
                        Label("Added \(lastAdded)", systemImage: "checkmark.circle.fill")
                            .foregroundStyle(.green)
                        if addedCount > 1 {
                            Text("\(addedCount) added this session")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                Section {
                    TextField("Title", text: $title)
                        .focused($focus, equals: .title)
                        .onChange(of: title) { if focus == .title { lastTyped = .title } }
                    if library == .music {
                        TextField("Artist", text: $artist)
                            .focused($focus, equals: .artist)
                            .onChange(of: artist) { if focus == .artist { lastTyped = .artist } }
                    }
                }
                if let onPickAlbum, let lastTyped {
                    // The last word may be unfinished, so the field being typed in goes last.
                    AlbumSuggestionSection(text: lastTyped == .artist ? "\(title) \(artist)" : "\(artist) \(title)") { album in
                        onPickAlbum(album, barcode.filter(\.isNumber))
                        dismiss()
                    }
                }
                if let film {
                    Section {
                        MatchRow(match: film, owned: [])
                        Button("Not this one") {
                            self.film = nil
                            lastTyped = .title
                        }
                    } footer: {
                        Text("The other details and the poster arrive a few seconds after you add it.")
                    }
                } else if onPickBox != nil, lastTyped != nil {
                    MovieSuggestionSection(title: title, released: released, onPick: pick)
                }
                Section {
                    FormatField(format: $format, library: library)
                    EditionFields(edition: $edition, versions: .constant(nil), library: library)
                    RegionPicker(region: $region)
                    if library == .music {
                        TextField("Released, such as 1977", text: $released)
                        TextField("Label", text: $label)
                        TextField("Catalog number", text: $catalogNumber)
                    }
                    if library == .movie {
                        TextField("Released, such as 1999", text: $released)
                            .focused($focus, equals: .released)
                            .onChange(of: released) { if focus == .released { lastTyped = .released } }
                        TextField("Director", text: $director)
                        DiscRegionPicker(region: $discRegion)
                    }
                    HStack {
                        TextField("Barcode", text: $barcode)
                            .keyboardType(.numberPad)
                        if BarcodeScannerView.isAvailable {
                            Button { showScanner = true } label: {
                                Image(systemName: "barcode.viewfinder")
                            }
                            .accessibilityLabel("Scan barcode")
                        }
                    }
                    TextField("Notes", text: $notes, axis: .vertical)
                } footer: {
                    Text("To add a picture, open the \(library.item) after adding it.")
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
                Section {
                    if !draft.title.isEmpty, draft.platform.isEmpty {
                        // Asks for the one thing that is missing instead of greying out.
                        Menu {
                            Section("Which format? Or type another one above.") {
                                ForEach(library.commonFormats, id: \.self) { name in
                                    Button(name) {
                                        format = name
                                        add()
                                    }
                                }
                            }
                        } label: {
                            Text("Add to library")
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                        }
                    } else {
                        Button("Add to library", action: add)
                            .disabled(draft.title.isEmpty)
                    }
                } footer: {
                    if let note = StillNeeded.note(["title": !draft.title.isEmpty, "format": !draft.platform.isEmpty]) {
                        Text(note)
                    }
                }
            }
            .navigationTitle("Add \(library.item)")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(addedCount > 0 ? "Done" : "Close") { dismiss() }
                }
            }
            .ownedAlert(ownedCopies, isPresented: $askingAboutOwned) { save() }
            .sheet(isPresented: $showScanner) {
                NavigationStack {
                    BarcodeScannerView { code in
                        showScanner = false
                        barcode = code.filter(\.isNumber)
                    }
                    .ignoresSafeArea()
                    .navigationTitle("Scan barcode")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Cancel") { showScanner = false }
                        }
                    }
                }
            }
        }
    }

    private func pick(_ match: MovieMatch, from search: MovieSearch) {
        guard match.kind == "movie" else {
            onPickBox?(match, search, draft)
            dismiss()
            return
        }
        focus = nil
        film = match
        title = match.title
        if released.trimmingCharacters(in: .whitespaces).isEmpty { released = match.year }
    }

    private func add() {
        let item = draft
        ownedCopies = store.items.filter { ($0.deletedAt ?? "").isEmpty && item.isSameCopy(as: $0) }
        if ownedCopies.isEmpty {
            save()
        } else {
            askingAboutOwned = true
        }
    }

    private func save() {
        let item = draft
        do {
            try store.add(item)
        } catch {
            self.error = error.localizedDescription
            return
        }
        error = nil
        if item.catalogId != nil { store.syncAfterLookup() }
        addedCount += 1
        lastAdded = item.title
        lastTyped = nil
        title = ""
        edition = ""
        barcode = ""
        artist = ""
        released = ""
        label = ""
        catalogNumber = ""
        director = ""
        film = nil
        notes = ""
        onAdded()
        UINotificationFeedbackGenerator().notificationOccurred(.success)
    }
}
