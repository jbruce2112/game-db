import SwiftUI
import UIKit

/// Adds albums one after another: scan or search, then tap the pressing. The
/// server gets its tracks and cover afterwards.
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
                resultSection
                Section {
                    Button("Enter by hand") { enteringByHand = true }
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
            .sheet(isPresented: $enteringByHand) {
                AddItemView(library: .music, barcode: found?.barcode ?? "")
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
                if let found, found.barcode.isEmpty { search() }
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
                Button("Try again") { search() }
            }
        } else if let found {
            if found.releases.isEmpty {
                Section {
                    Text(found.barcode.isEmpty
                        ? "Nothing found. Try fewer words, or enter it by hand."
                        : "MusicBrainz doesn't have this barcode. Try the artist and album, or enter it by hand to keep the barcode.")
                        .foregroundStyle(.secondary)
                }
            } else {
                Section(found.releases.count == 1 ? "Tap it to add it" : "\(found.releases.count) pressings. Tap yours to add it") {
                    ForEach(found.releases) { release in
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

    private func search() {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        lookup?.cancel()
        found = nil
        message = nil
        searching = true
        lookup = Task {
            do {
                let answer = try await store.api.searchAlbums(words, format: format)
                if Task.isCancelled { return }
                found = answer
            } catch {
                if Task.isCancelled { return }
                message = error.localizedDescription
            }
            searching = false
        }
    }

    private func pick(_ release: AlbumRelease) {
        let item = release.item(scanned: found?.barcode ?? "", fallbackFormat: format)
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
        text = ""
        found = nil
        picked = nil
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        if keepScanning, BarcodeScannerView.isAvailable {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.55) { showScanner = true }
        }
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
