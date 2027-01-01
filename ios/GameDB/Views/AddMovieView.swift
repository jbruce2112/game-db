import SwiftUI
import UIKit

/// Adds movies one after another: scan or type a title, then tap the film. The
/// server gets its details and cover afterwards.
struct AddMovieView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss

    @State private var text = ""
    /// The text that `found` is for, or will be.
    @State private var lookedUp = ""
    @State private var found: MovieSearch?
    @State private var searching = false
    @State private var message: String?
    @State private var lookup: Task<Void, Never>?
    // These describe the copy. The shop's name for a barcode fills them in.
    // Format and region stay for the next one.
    @State private var format = ""
    @State private var edition = ""
    @State private var region = "us"
    /// Looked up, and kept while the film is searched for by name.
    @State private var barcode = ""
    @State private var box: MovieBox?
    /// Typed over the suggested one.
    @State private var boxTitle: String?
    /// Filled in by hand before a set or show was picked in that form.
    @State private var typedCopy: LibraryItem?
    @State private var opening = false
    @State private var addedCount = 0
    @State private var lastAdded = ""
    @State private var showScanner = false
    /// The camera opens again after each movie that was found with it.
    @State private var keepScanning = false
    @State private var enteringByHand = false
    @State private var picked: LibraryItem?
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false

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
                copySection
                if let box { boxSection(box) }
                resultSection
                Section {
                    Button("Enter by hand") { enteringByHand = true }
                } footer: {
                    TMDBCredit()
                }
            }
            .navigationTitle("Add movie")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(addedCount > 0 ? "Done" : "Close") { dismiss() }
                }
            }
            .ownedAlert(ownedCopies, isPresented: $askingAboutOwned) {
                if let picked { save(picked) }
            }
            .sheet(isPresented: $enteringByHand) {
                AddItemView(
                    library: .movie, title: found?.title ?? "", format: format, barcode: barcode,
                    edition: edition, region: region,
                    onPickBox: store.tmdbConfigured ? pickFromForm : nil, onAdded: clear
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
            TextField("Barcode, film, or TV show", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.search)
                .onChange(of: text) { typed() }
                .onSubmit {
                    keepScanning = false
                    search(text)
                }
            if !store.tmdbConfigured {
                Text("Films can't be looked up until the server has a TMDB_API_KEY. A barcode still fills in what shops call the disc.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var copySection: some View {
        Section {
            Picker("Format", selection: $format) {
                Text("Pick one").tag("")
                ForEach(formats, id: \.self) { Text($0).tag($0) }
            }
            EditionFields(edition: $edition, versions: .constant(nil), library: .movie)
            RegionPicker(region: $region)
        } header: {
            Text("Your copy")
        } footer: {
            if !barcode.isEmpty {
                HStack {
                    Text((found?.productTitle).flatMap { $0.isEmpty ? nil : "Shops call this “\($0)”. " } ?? "")
                        + Text("Barcode \(barcode) will be saved with the movie you add.")
                    Spacer()
                    Button("Leave out") { barcode = "" }
                        .font(.caption)
                        .buttonStyle(.borderless)
                }
            }
        }
    }

    private var formats: [String] {
        let usual = MediaLibrary.movie.commonFormats
        return format.isEmpty || usual.contains(format) ? usual : usual + [format]
    }

    private func boxSection(_ box: MovieBox) -> some View {
        Section {
            ForEach(box.parts) { part in
                Toggle(isOn: Binding(
                    get: { box.picked.contains(part.number) },
                    set: { on in
                        if on { self.box?.picked.insert(part.number) } else { self.box?.picked.remove(part.number) }
                    }
                )) {
                    VStack(alignment: .leading) {
                        Text(part.title)
                        Text([String(part.released.prefix(4)), part.episodes.map { "\($0) episodes" } ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
            }
            LabeledContent("Title") {
                TextField("Title", text: Binding(get: { boxTitle ?? box.suggestedTitle }, set: { boxTitle = $0 }), axis: .vertical)
                    .multilineTextAlignment(.trailing)
            }
            Button("Add to library") { add(title: boxTitle ?? box.suggestedTitle, catalogId: box.catalogId) }
                .disabled(box.picked.isEmpty || format.isEmpty || (boxTitle ?? box.suggestedTitle).trimmingCharacters(in: .whitespaces).isEmpty)
            Button("Cancel", role: .cancel) { closeBox() }
        } header: {
            Text("What's in the box?")
        } footer: {
            Text([format.isEmpty ? "Pick a format above first." : "", typedCopy == nil ? "" : "What else you typed is saved too.", box.isFilms ? "Search for another film to put it in this box too." : ""]
                .filter { !$0.isEmpty }.joined(separator: " "))
        }
    }

    @ViewBuilder
    private var resultSection: some View {
        if searching || opening {
            Section {
                HStack(spacing: 12) {
                    ProgressView()
                    Text("Looking it up…").foregroundStyle(.secondary)
                }
            }
        }
        if let message {
            Section {
                Text(message).foregroundStyle(.red)
                if !lookedUp.isEmpty { Button("Try again") { search(lookedUp) } }
            }
        } else if let found {
            if !found.matches.isEmpty {
                Section(hint) {
                    ForEach(found.matches) { row($0) }
                }
            } else if !searching {
                Section {
                    Text(nothingFound(found)).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var hint: String {
        if box?.isFilms == true { return "Tap a film to put it in the box" }
        return format.isEmpty ? "Pick a format above first, then the film" : "Tap yours to add it"
    }

    private func row(_ match: MovieMatch) -> some View {
        let copies = store.shelf(of: .movie).filter(match.isIn)
        return HStack(spacing: 8) {
            Button { pick(match) } label: { MatchRow(match: match, owned: copies.map(\.platform)) }
                .buttonStyle(.plain)
                .disabled(opening || (match.kind == "movie" && format.isEmpty && box?.isFilms != true))
            if match.kind == "movie" {
                Button("Put in a box set", systemImage: "plus.rectangle.on.rectangle") { putInBox(match) }
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
            }
        }
    }

    private var scanner: some View {
        NavigationStack {
            BarcodeScannerView { code in
                keepScanning = true
                showScanner = false
                text = code.filter(\.isNumber)
                search(text)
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

    private func nothingFound(_ found: MovieSearch) -> String {
        if found.barcode.isEmpty { return "Nothing found. Try fewer words, or enter it by hand." }
        let why = found.lookupError.map { "\($0)." }
            ?? (found.productTitle.isEmpty ? "No shop listing has this barcode." : "No film matches that name.")
        return why + " Type the title above, or enter it by hand. The barcode is kept."
    }

    /// Searches once typing pauses. A barcode uses up one of the day's lookups, so
    /// it waits for Search.
    private func typed() {
        guard text != lookedUp else { return }
        if box == nil { typedCopy = nil }
        lookup?.cancel()
        searching = false
        message = nil
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if words.isEmpty || MovieSearch.isCode(words) {
            lookedUp = ""
            found = nil
            return
        }
        guard store.tmdbConfigured, words.count >= 2 else { return }
        run(words, after: .milliseconds(350))
    }

    private func search(_ typed: String) {
        let words = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        found = nil
        if MovieSearch.isCode(words) {
            closeBox()
            // Kept if the lookup fails, and never the last disc's.
            barcode = words.filter(\.isNumber)
        } else if box?.isFilms != true {
            closeBox()
        }
        run(words, after: .zero)
    }

    private func run(_ words: String, after pause: Duration) {
        lookup?.cancel()
        lookedUp = text
        message = nil
        searching = true
        lookup = Task {
            do {
                if pause > .zero { try await Task.sleep(for: pause) }
                let answer = try await store.api.searchMovies(words)
                if Task.isCancelled { return }
                found = answer
                if !answer.barcode.isEmpty { useListing(answer) }
            } catch {
                if Task.isCancelled { return }
                found = nil
                message = error.localizedDescription
            }
            searching = false
        }
    }

    /// Takes over what the shop's name for a barcode says about the copy.
    private func useListing(_ answer: MovieSearch) {
        barcode = answer.barcode
        edition = answer.edition
        if !answer.format.isEmpty { format = answer.format }
        if !answer.region.isEmpty { region = answer.region }
    }

    private func pick(_ match: MovieMatch) {
        if match.kind == "movie" {
            if box?.isFilms == true { putInBox(match) } else { add(title: match.title, catalogId: match.id) }
            return
        }
        let seasons = found?.seasons ?? [], all = found?.allSeasons ?? false
        opening = true
        message = nil
        Task {
            defer { opening = false }
            do {
                let parts = try await store.api.movieParts(match.id)
                boxTitle = nil
                box = MovieBox(parts, kind: match.kind, seasons: seasons, allSeasons: all)
            } catch {
                message = error.localizedDescription
            }
        }
    }

    /// Goes on with a set or show that was picked in the form, where its films or
    /// seasons can't be.
    private func pickFromForm(_ match: MovieMatch, from search: MovieSearch, copy: LibraryItem) {
        clear()
        format = copy.platform
        edition = copy.edition ?? ""
        region = copy.region ?? ""
        barcode = copy.barcode ?? ""
        typedCopy = copy
        text = match.title
        lookedUp = text
        found = search
        pick(match)
    }

    private func putInBox(_ match: MovieMatch) {
        if box?.isFilms == true {
            box?.put(match)
        } else {
            box = MovieBox(film: match)
            boxTitle = nil
        }
        text = ""
    }

    private func closeBox() {
        box = nil
        boxTitle = nil
        typedCopy = nil
    }

    private func add(title: String, catalogId: String) {
        var item = LibraryItem.newLocal(
            title: title.trimmingCharacters(in: .whitespaces),
            platform: format,
            region: region.isEmpty ? nil : region,
            completeness: "unknown",
            notes: typedCopy?.notes ?? "",
            barcode: barcode.isEmpty ? nil : barcode,
            edition: edition,
            library: .movie
        )
        item.details = typedCopy?.details
        item.catalog = "tmdb"
        item.catalogId = catalogId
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
        lastAdded = item.title
        clear()
        picked = nil
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        if keepScanning, BarcodeScannerView.isAvailable {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.55) { showScanner = true }
        }
    }

    /// Makes room for the next movie.
    private func clear() {
        lookup?.cancel()
        searching = false
        text = ""
        lookedUp = ""
        found = nil
        message = nil
        barcode = ""
        edition = ""
        closeBox()
    }
}

struct MatchRow: View {
    var match: MovieMatch
    /// The formats it is on the shelf in.
    var owned: [String]

    var body: some View {
        HStack(spacing: 12) {
            AsyncImage(url: URL(string: match.posterUrl)) { phase in
                if let image = phase.image {
                    image.resizable().scaledToFill()
                } else {
                    Color(white: 0.12)
                }
            }
            .frame(width: 48, height: 72)
            .clipShape(RoundedRectangle(cornerRadius: 5))
            VStack(alignment: .leading, spacing: 2) {
                Text([match.title, match.year].filter { !$0.isEmpty }.joined(separator: " · ")).font(.headline)
                if match.kind != "movie" {
                    Text(match.kind == "set" ? "Set of films: choose which" : "TV show: choose the seasons")
                        .font(.caption)
                        .foregroundStyle(Color.accentColor)
                }
                Text(match.overview)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
                if !owned.isEmpty {
                    Text("You have this on \(owned.formatted())").font(.caption).foregroundStyle(.yellow)
                }
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }
}

/// Films and shows that match the title typed in the form.
struct MovieSuggestionSection: View {
    @Environment(LibraryStore.self) private var store
    var title: String
    var released: String
    var onPick: (MovieMatch, MovieSearch) -> Void

    private struct Query: Equatable {
        var title: String
        var year: String
    }

    @State private var found: MovieSearch?
    @State private var status = "Looking for films…"
    /// What `found` is for.
    @State private var loaded: Query?

    private var query: Query {
        Query(title: title.split(whereSeparator: \.isWhitespace).joined(separator: " "), year: MovieSearch.year(in: released))
    }

    var body: some View {
        if query.title.count >= 2, !MovieSearch.isCode(query.title) {
            Section {
                Text(status)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .task(id: query) { await load() }
                if let found {
                    ForEach(found.matches) { match in
                        Button { onPick(match, found) } label: {
                            MatchRow(match: match, owned: store.shelf(of: .movie).filter(match.isIn).map(\.platform))
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private func load() async {
        let wanted = query
        // Typed back to what is shown, or scrolled out of sight and back.
        if wanted == loaded { return showCount() }
        status = "Looking for films…"
        do {
            try await Task.sleep(for: .milliseconds(350))
            let answer = try await store.api.searchMovies(wanted.title, year: wanted.year)
            if Task.isCancelled { return }
            found = answer
            loaded = wanted
            showCount()
        } catch {
            if Task.isCancelled { return }
            found = nil
            loaded = nil
            status = "No suggestions right now: \(error.localizedDescription)"
        }
    }

    private func showCount() {
        status = found?.matches.isEmpty == false ? "Tap yours to fill in its details and poster" : "No films match so far"
    }
}

/// TMDB asks for this sentence wherever its data is used.
struct TMDBCredit: View {
    var body: some View {
        Text("Film data and posters from [TMDB](https://www.themoviedb.org/). This product uses the TMDB API but is not endorsed or certified by TMDB.")
    }
}

/// The films or TV seasons in a movie's box.
struct FilmList: View {
    @Environment(LibraryStore.self) private var store
    var item: LibraryItem

    var body: some View {
        let films = store.movie(of: item).films ?? []
        if let id = item.catalogId {
            Section {
                if films.isEmpty { Text("No details from TMDB yet.").foregroundStyle(.secondary) }
                ForEach(films, id: \.id) { film in
                    VStack(alignment: .leading, spacing: 4) {
                        if let page = MovieDetails.page(catalogId: id, film: film.id) {
                            Link(film.title, destination: page)
                        }
                        if !film.summary.isEmpty {
                            Text(film.summary).font(.subheadline).foregroundStyle(.secondary)
                        }
                        if let overview = film.overview { Text(overview).font(.subheadline) }
                    }
                }
            } header: {
                Text(films.contains { $0.season != nil } ? "Seasons" : films.count > 1 ? "Films in this set" : "About the film")
            } footer: {
                TMDBCredit()
            }
        }
    }
}

/// Which players a disc works in.
struct DiscRegionPicker: View {
    @Binding var region: String

    var body: some View {
        Picker("Disc region", selection: $region) {
            Text("Not set").tag("")
            if !region.isEmpty, !MovieDetails.discRegions.contains(where: { $0.code == region }) {
                Text(region).tag(region)
            }
            ForEach(MovieDetails.discRegions, id: \.code) { Text($0.name).tag($0.code) }
        }
    }
}
