import SwiftUI
import UIKit

/// Adds albums one after another: scan, search or tap a suggestion, then tap the
/// pressing. The server gets its tracks and cover afterwards.
struct AddAlbumView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss

    @State private var text = ""
    @State private var format = ""
    @State private var found: AlbumSearch?
    @State private var searching = false
    @State private var message: String?
    @State private var addedCount = 0
    @State private var lastAdded = ""
    @State private var showScanner = false
    /// The camera opens again after each album that was found with it.
    @State private var keepScanning = false
    @State private var enteringByHand = false
    @State private var picked: LibraryItem?
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false
    @State private var lookup: Task<Void, Never>?
    /// What the shown pressings belong to, when a suggestion was tapped.
    @State private var album: SuggestedAlbum?
    /// The text that was last looked up. It gets no suggestions until it changes.
    @State private var lookedUp = ""
    @State private var narrow = ""
    /// Scanned or typed, but not in MusicBrainz. The album picked by name gets it.
    @State private var spareBarcode = ""
    /// Tapped in the form for entering by hand, which has to close first.
    @State private var tappedInForm: SuggestedAlbum?
    /// More pressings than this get a field to narrow them down.
    private let manyPressings = 6

    var body: some View {
        NavigationStack {
            List {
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
                searchSection
                if store.albumSuggestions, !searching, text != lookedUp {
                    AlbumSuggestionSection(text: text) { show($0) }
                }
                resultSection
                Section {
                    Button(found?.releases.isEmpty == false ? "Mine isn't listed: enter by hand" : "Enter by hand") { enteringByHand = true }
                }
            }
            .navigationTitle("Add album")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(addedCount > 0 ? "Done" : "Close") { dismiss() }
                }
            }
            .ownedAlert(ownedCopies, isPresented: $askingAboutOwned) {
                if let picked { save(picked) }
            }
            .sheet(isPresented: $enteringByHand, onDismiss: {
                guard let tapped = tappedInForm else { return }
                tappedInForm = nil
                show(tapped)
            }) {
                AddItemView(
                    library: .music, title: album?.title ?? "", artist: album?.artist ?? "", format: format,
                    barcode: spareBarcode.isEmpty ? found?.barcode ?? "" : spareBarcode,
                    onPickAlbum: store.albumSuggestions ? tapInForm : nil,
                    onAdded: clear
                )
            }
            .sheet(isPresented: $showScanner) { scanner }
            .onDisappear { lookup?.cancel() }
        }
    }

    private var searchSection: some View {
        Section {
            if BarcodeScannerView.isAvailable {
                Button("Scan barcode", systemImage: "barcode.viewfinder") { showScanner = true }
            }
            TextField("Barcode, catalog number, or artist and album", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.search)
                .onSubmit {
                    keepScanning = false
                    search()
                }
            Picker("Format", selection: $format) {
                Text("Any").tag("")
                ForEach(MediaLibrary.music.commonFormats, id: \.self) { Text($0).tag($0) }
            }
            .pickerStyle(.segmented)
            .onChange(of: format) {
                // A barcode already says which format it is.
                guard let found, found.barcode.isEmpty else { return }
                if let album { show(album) } else { search() }
            }
            if !spareBarcode.isEmpty {
                HStack {
                    Text("Barcode \(spareBarcode) will be saved with the album you pick.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button("Leave out") { spareBarcode = "" }
                        .font(.caption)
                        .buttonStyle(.borderless)
                }
            }
        }
    }

    @ViewBuilder
    private var resultSection: some View {
        if searching {
            Section {
                HStack(spacing: 12) {
                    ProgressView()
                    Text("Looking it up. This takes a few seconds when MusicBrainz is busy.")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
        } else if let message {
            Section {
                Text(message).foregroundStyle(.red)
                Button("Try again") {
                    if let album { show(album) } else { search() }
                }
            }
        } else if let found {
            if found.releases.isEmpty {
                Section {
                    Text(nothingFound(found))
                        .foregroundStyle(.secondary)
                }
            } else {
                Section(found.releases.count == 1 ? "Tap it to add it" : "\(found.releases.count) pressings. Tap yours to add it") {
                    if found.releases.count > manyPressings {
                        TextField("Catalog number, year, country, or label", text: $narrow)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    let shown = found.releases.filter { $0.matches(narrow) }
                    if shown.isEmpty {
                        Text("No pressing matches that.").foregroundStyle(.secondary)
                    }
                    ForEach(shown) { release in
                        Button { pick(release) } label: { ReleaseRow(release: release, owned: owns(release)) }
                            .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private var scanner: some View {
        NavigationStack {
            BarcodeScannerView { code in
                keepScanning = true
                showScanner = false
                text = code.filter(\.isNumber)
                search()
            }
            .ignoresSafeArea()
            .navigationTitle("Scan barcode")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        keepScanning = false
                        showScanner = false
                    }
                }
            }
        }
    }

    private func owns(_ release: AlbumRelease) -> Bool {
        store.items.contains { $0.catalogId == release.id && ($0.deletedAt ?? "").isEmpty }
    }

    /// Makes room for the next album.
    private func clear() {
        text = ""
        lookedUp = ""
        found = nil
        album = nil
        spareBarcode = ""
    }

    private func tapInForm(_ suggested: SuggestedAlbum, barcode: String) {
        spareBarcode = barcode
        tappedInForm = suggested
    }

    private func nothingFound(_ found: AlbumSearch) -> String {
        if !found.barcode.isEmpty {
            return "MusicBrainz doesn't have this barcode. Try the artist and album, or enter it by hand. The barcode is kept."
        }
        if let album, !format.isEmpty {
            return "MusicBrainz lists no \(format) pressing of \(album.title). Try any format, or enter it by hand."
        }
        return "Nothing found. Try fewer words, or enter it by hand."
    }

    private func search() {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        album = nil
        run { try await store.api.searchAlbums(words, format: format) }
    }

    /// Lists the pressings of a suggested album.
    private func show(_ suggested: SuggestedAlbum) {
        album = suggested
        run { try await store.api.albumPressings(suggested.id, format: format) }
    }

    private func run(_ request: @escaping () async throws -> AlbumSearch) {
        lookup?.cancel()
        lookedUp = text
        found = nil
        message = nil
        narrow = ""
        searching = true
        lookup = Task {
            do {
                let answer = try await request()
                if Task.isCancelled { return }
                found = answer
                if !answer.barcode.isEmpty {
                    spareBarcode = answer.releases.isEmpty ? answer.barcode : ""
                }
            } catch {
                if Task.isCancelled { return }
                message = error.localizedDescription
            }
            searching = false
        }
    }

    private func pick(_ release: AlbumRelease) {
        let scanned = [found?.barcode ?? "", spareBarcode].first { !$0.isEmpty } ?? ""
        let item = release.item(scanned: scanned, fallbackFormat: format)
        ownedCopies = store.items.filter { ($0.deletedAt ?? "").isEmpty && item.isSameCopy(as: $0) }
        if ownedCopies.isEmpty {
            save(item)
        } else {
            picked = item
            askingAboutOwned = true
        }
    }

    private func save(_ item: LibraryItem) {
        do {
            try store.add(item)
        } catch {
            message = error.localizedDescription
            return
        }
        store.syncAfterLookup()
        addedCount += 1
        lastAdded = [item.title, AlbumDetails(json: item.details).artist].compactMap { $0 }.joined(separator: " · ")
        clear()
        picked = nil
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        if keepScanning, BarcodeScannerView.isAvailable {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.55) { showScanner = true }
        }
    }
}

/// Albums that match what is being typed.
struct AlbumSuggestionSection: View {
    @Environment(LibraryStore.self) private var store
    var text: String
    var onPick: (SuggestedAlbum) -> Void

    @State private var albums: [SuggestedAlbum] = []
    @State private var status = "Looking for albums…"
    /// What `albums` are for.
    @State private var loaded = ""

    private var typed: String { text.split(whereSeparator: \.isWhitespace).joined(separator: " ") }

    var body: some View {
        if SuggestedAlbum.canSuggest(typed) {
            Section {
                Text(status)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .task(id: typed) { await load() }
                ForEach(albums) { album in
                    Button { onPick(album) } label: { row(album) }
                        .buttonStyle(.plain)
                }
            }
        }
    }

    private func load() async {
        let words = typed
        // Typed back to what is shown, or scrolled out of sight and back.
        if words == loaded { return showCount() }
        status = "Looking for albums…"
        // MusicBrainz takes a request a second, so it is asked once typing pauses.
        // It is often busy for a moment.
        for attempt in 1...3 {
            do {
                try await Task.sleep(for: .milliseconds(attempt == 1 ? 450 : 1500))
                let found = try await store.api.suggestAlbums(words)
                if Task.isCancelled { return }
                albums = found
                loaded = words
                return showCount()
            } catch {
                if Task.isCancelled { return }
            }
        }
        albums = []
        loaded = ""
        status = "No suggestions right now. MusicBrainz may be busy."
    }

    private func showCount() {
        status = albums.isEmpty ? "No albums match so far" : "Tap an album to see its pressings"
    }

    private func row(_ album: SuggestedAlbum) -> some View {
        HStack(spacing: 12) {
            AsyncImage(url: URL(string: album.coverUrl)) { phase in
                if let image = phase.image {
                    image.resizable().scaledToFill()
                } else {
                    Color(white: 0.12)
                }
            }
            .frame(width: 40, height: 40)
            .clipShape(RoundedRectangle(cornerRadius: 5))
            VStack(alignment: .leading, spacing: 2) {
                Text(album.title).font(.subheadline.weight(.semibold))
                Text(album.summary).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }
}

private struct ReleaseRow: View {
    var release: AlbumRelease
    var owned: Bool

    var body: some View {
        HStack(spacing: 12) {
            // The pressing's own cover, or else the album's.
            cover(release.coverUrl) { cover(release.albumCoverUrl) { Color(white: 0.12) } }
                .frame(width: 56, height: 56)
                .clipShape(RoundedRectangle(cornerRadius: 6))
            VStack(alignment: .leading, spacing: 2) {
                Text(release.title).font(.headline)
                Text(release.artist).font(.subheadline)
                Text(release.summary).font(.caption)
                Text([release.label, "\(release.tracks) tracks", release.note].filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if owned {
                    Text("You have this pressing").font(.caption).foregroundStyle(.yellow)
                }
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }

    private func cover<Other: View>(_ link: String, @ViewBuilder otherwise: @escaping () -> Other) -> some View {
        AsyncImage(url: URL(string: link)) { phase in
            if let image = phase.image {
                image.resizable().scaledToFill()
            } else if phase.error != nil {
                otherwise()
            } else {
                Color(white: 0.12)
            }
        }
    }
}

/// The tracks of an album by disc, and which pressing it is.
struct AlbumTracks: View {
    @Environment(LibraryStore.self) private var store
    var item: LibraryItem

    var body: some View {
        let album = store.album(of: item)
        let discs = album.discs ?? []
        let facts = [album.media, album.country.map(AlbumDetails.countryName), album.pressing].compactMap { $0 }
        if !facts.isEmpty || item.catalogId != nil {
            Section("Pressing") {
                if !facts.isEmpty { Text(facts.joined(separator: " · ")) }
                if let id = item.catalogId, let url = URL(string: "https://musicbrainz.org/release/\(id)") {
                    Link("See this pressing on MusicBrainz", destination: url)
                }
            }
        }
        ForEach(discs.indices, id: \.self) { i in
            Section(discTitle(discs[i], number: i + 1, of: discs.count)) {
                ForEach(discs[i].tracks.indices, id: \.self) { j in
                    row(discs[i].tracks[j])
                }
            }
        }
    }

    private func discTitle(_ disc: AlbumDetails.Disc, number: Int, of count: Int) -> String {
        let name = count > 1 ? "\(disc.format ?? "Disc") \(number)" : "Tracks"
        return [name, disc.title].compactMap { $0 }.joined(separator: ": ")
    }

    private func row(_ track: AlbumDetails.Track) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(track.number)
                .foregroundStyle(.secondary)
                .frame(minWidth: 28, alignment: .leading)
            VStack(alignment: .leading) {
                Text(track.title)
                if let artist = track.artist {
                    Text(artist).font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            if let length = track.length {
                Text(length).monospacedDigit().foregroundStyle(.secondary)
            }
        }
        .font(.subheadline)
    }
}
