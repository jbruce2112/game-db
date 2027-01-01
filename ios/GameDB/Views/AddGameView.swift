import SwiftUI
import UIKit

struct AddGameView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var tab = 0
    @State private var title = ""
    @State private var platform = ""
    @State private var region = "us"
    @State private var edition = ""
    @State private var versions: GameVersions?
    @State private var completeness = ""
    @State private var notes = ""
    @State private var barcode = ""
    @State private var search = ""
    @State private var results: [SearchGame] = []
    @State private var picked: SearchGame?
    @State private var pickPlatform: String = ""
    @State private var searching = false
    @State private var error: String?
    @State private var showScanner = false
    @State private var barcodeResult: BarcodeSearch?
    @State private var lookupFailure: String?
    @State private var addedCount = 0
    @State private var lastAdded: String?
    @State private var keepScanning = false
    @State private var showReview = false
    @State private var addedFromReview = false
    /// The last add that got no reply. Repeating it reuses its id, so the
    /// server doesn't store a second copy.
    @State private var unconfirmedAdd: (id: String, request: [String])?
    /// Copies already on the shelf, shown before adding another one.
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false

    var body: some View {
        NavigationStack {
            Form {
                Picker("Mode", selection: $tab) {
                    Text("Scan").tag(0)
                    Text("Search").tag(1)
                    Text("Manual").tag(2)
                }
                .pickerStyle(.segmented)

                if let lastAdded {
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

                if tab == 0 {
                    scanSection
                    if searching {
                        Section { ProgressView("Looking up…") }
                    }
                } else if tab == 1 {
                    searchSection
                } else {
                    manualSection
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
            }
            .navigationTitle("Add game")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(addedCount > 0 ? "Done" : "Close") { dismiss() }
                }
            }
            .ownedAlert(ownedCopies, isPresented: $askingAboutOwned) {
                if tab == 1 {
                    Task { await addFromIGDBPicked() }
                } else {
                    addManual(title: title, platform: platform, notes: notes)
                }
            }
            .sheet(isPresented: $showReview, onDismiss: {
                if addedFromReview {
                    addedFromReview = false
                    return
                }
                keepScanning = false
                clearScanState()
            }) {
                ScanReviewSheet(
                    barcode: digits(barcode),
                    productTitle: barcodeResult?.productTitle ?? "",
                    owned: barcodeResult?.owned ?? [],
                    games: results,
                    platformHint: barcodeResult?.platformHint,
                    lookupError: lookupFailure ?? barcodeResult?.lookupError,
                    coverBase: store.serverURL,
                    region: $region,
                    completeness: $completeness,
                    initialPicked: picked,
                    initialTitle: title,
                    initialPlatform: platform,
                    hintedEdition: barcodeResult?.edition ?? "",
                    findOwned: { title, platform, gameId, edition in
                        copiesOwned(title: title, platform: platform, gameId: gameId, edition: edition)
                    },
                    onCancel: {
                        keepScanning = false
                        showReview = false
                    },
                    onSaveIGDB: { game, platformId, notes, edition, versions in
                        try await addFromIGDB(game, platformId: platformId, notes: notes, edition: edition, versions: versions)
                    },
                    onSaveManual: { title, platform, notes, edition in
                        persistManual(title: title, platform: platform, notes: notes, edition: edition)
                    },
                    onSaved: { name in
                        addedFromReview = true
                        showReview = false
                        didAdd(name)
                    }
                )
            }
            .sheet(isPresented: $showScanner) {
                NavigationStack {
                    BarcodeScannerView { code in
                        keepScanning = true
                        showScanner = false
                        barcode = digits(code)
                        Task { await lookupBarcode() }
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
        }
    }

    @ViewBuilder
    private var searchSection: some View {
        if !store.isPaired || !store.igdbConfigured {
            Section {
                Text("IGDB search needs a reachable server with IGDB keys. Use Scan or Manual, or pair in Settings.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        Section {
            HStack {
                TextField("Title", text: $search)
                Button("Go") { Task { await runSearch() } }
                    .disabled(search.trimmingCharacters(in: .whitespaces).isEmpty || searching)
            }
        }
        resultSections
    }

    @ViewBuilder
    private var scanSection: some View {
        if !store.isPaired {
            Section {
                Text("Looking up a barcode needs a paired server. You can still scan or type the digits and add the game manually.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        Section {
            Text("Scan a box, then confirm the details before it is saved.")
                .font(.caption)
                .foregroundStyle(.secondary)
            if BarcodeScannerView.isAvailable {
                Button("Scan box") { showScanner = true }
            } else {
                Text("Camera scanning needs a real iPhone. Type the digits below.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            TextField("UPC / EAN", text: $barcode)
                .keyboardType(.numberPad)
                .textInputAutocapitalization(.never)
            Button("Lookup") { Task { await lookupBarcode() } }
                .disabled(digits(barcode).count < 8 || searching || !store.isPaired)
        }
    }

    @ViewBuilder
    private var resultSections: some View {
        if let picked {
            Section {
                Text(picked.name).font(.headline)
                if picked.platforms.isEmpty {
                    TextField("Platform", text: $platform)
                } else {
                    Picker("Platform", selection: $pickPlatform) {
                        ForEach(picked.platforms) { p in
                            Text(p.name).tag(String(p.id))
                        }
                    }
                    .onAppear { selectPlatform(picked) }
                }
                EditionFields(
                    edition: $edition, versions: $versions, gameId: picked.igdbId,
                    platformId: resolvedPlatformId(picked), adoptSelected: true
                )
                if let owned = versions?.owned, !owned.isEmpty {
                    Text("On the shelf: " + owned.map(\.label).joined(separator: ", "))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                regionCompleteness
                Button("Add to library") {
                    ownedCopies = copiesOwned(
                        title: versions?.title ?? picked.name,
                        platform: Self.platformName(picked, id: resolvedPlatformId(picked)) ?? platform,
                        gameId: versions?.igdbId(for: edition) ?? picked.igdbId,
                        edition: edition
                    )
                    if ownedCopies.isEmpty {
                        Task { await addFromIGDBPicked() }
                    } else {
                        askingAboutOwned = true
                    }
                }
                    .disabled(!Self.completenessChosen(completeness))
            } footer: {
                if let note = StillNeeded.note(["completeness": Self.completenessChosen(completeness)]) { Text(note) }
            }
            .onChange(of: picked.igdbId) { _, _ in
                selectPlatform(picked)
            }
        }
        if !results.isEmpty {
            Section(picked == nil ? "Matches" : "Other matches") {
                ForEach(results) { game in
                    Button {
                        picked = game
                        edition = ""
                        selectPlatform(game)
                    } label: {
                        HStack {
                            VStack(alignment: .leading) {
                                Text(game.name)
                                Text(game.platforms.map(\.name).joined(separator: ", "))
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            if picked?.igdbId == game.igdbId {
                                Image(systemName: "checkmark")
                                    .foregroundStyle(.tint)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    .contentShape(Rectangle())
                }
            }
        }
    }

    private var manualSection: some View {
        Section {
            TextField("Title", text: $title)
            TextField("Platform", text: $platform)
            TextField("Barcode", text: $barcode)
                .keyboardType(.numberPad)
            EditionFields(edition: $edition, versions: .constant(nil))
            regionCompleteness
            TextField("Notes", text: $notes, axis: .vertical)
            Button("Add to library") {
                ownedCopies = copiesOwned(title: title, platform: platform, gameId: nil, edition: edition)
                if ownedCopies.isEmpty {
                    addManual(title: title, platform: platform, notes: notes)
                } else {
                    askingAboutOwned = true
                }
            }
                .disabled(title.trimmingCharacters(in: .whitespaces).isEmpty || platform.trimmingCharacters(in: .whitespaces).isEmpty || !Self.completenessChosen(completeness))
        } footer: {
            if let note = StillNeeded.note([
                "title": !title.trimmingCharacters(in: .whitespaces).isEmpty,
                "platform": !platform.trimmingCharacters(in: .whitespaces).isEmpty,
                "completeness": Self.completenessChosen(completeness),
            ]) { Text(note) }
        }
    }

    private var regionCompleteness: some View {
        Group {
            RegionPicker(region: $region)
            Picker("Completeness", selection: $completeness) {
                Text("Select…").tag("")
                Text("Loose").tag("loose")
                Text("CIB").tag("cib")
                Text("New / sealed").tag("new")
            }
        }
    }

    static func addedName(_ name: String, edition: String) -> String {
        LibraryItem.normalizedEdition(edition).map { "\(name) (\($0))" } ?? name
    }

    static func completenessChosen(_ value: String) -> Bool {
        value == "loose" || value == "cib" || value == "new"
    }

    static func platformName(_ game: SearchGame, id: Int64?) -> String? {
        game.platforms.first { $0.id == id }?.name
    }

    private func copiesOwned(title: String, platform: String, gameId: Int64?, edition: String) -> [LibraryItem] {
        let code = tab == 1 ? "" : digits(barcode)
        var copy = LibraryItem.newLocal(
            title: title, platform: platform, region: region.isEmpty ? nil : region, completeness: completeness,
            notes: "", barcode: code.isEmpty ? nil : code, edition: edition
        )
        copy.igdbGameId = gameId
        return store.items.filter { ($0.deletedAt ?? "").isEmpty && copy.isSameCopy(as: $0) }
    }

    private func digits(_ raw: String) -> String {
        raw.filter(\.isNumber)
    }

    private func preferredPlatform(_ game: SearchGame, hint: String? = nil) -> Int64 {
        let hint = (hint ?? barcodeResult?.platformHint)?.lowercased() ?? ""
        if !hint.isEmpty {
            if let match = game.platforms.first(where: { $0.name.lowercased() == hint }) {
                return match.id
            }
            if let match = game.platforms.first(where: { $0.name.lowercased().contains(hint) }) {
                return match.id
            }
        }
        return game.platforms.first?.id ?? 0
    }

    private func selectPlatform(_ game: SearchGame, hint: String? = nil) {
        let id = preferredPlatform(game, hint: hint)
        pickPlatform = id == 0 ? "" : String(id)
    }

    private func resolvedPlatformId(_ game: SearchGame) -> Int64? {
        if let id = Int64(pickPlatform), game.platforms.contains(where: { $0.id == id }) {
            return id
        }
        return game.platforms.first?.id
    }

    private func runSearch() async {
        error = nil
        searching = true
        defer { searching = false }
        do {
            results = try await store.api.search(q: search)
            picked = nil
            edition = ""
            pickPlatform = ""
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func lookupBarcode() async {
        error = nil
        let code = digits(barcode)
        guard code.count >= 8 else { return }
        lookupFailure = nil
        barcode = code
        searching = true
        defer { searching = false }
        do {
            let found = try await store.api.searchBarcode(code)
            barcodeResult = found
            barcode = found.barcode
            region = found.startingRegion
            results = found.games
            if let first = found.games.first {
                picked = first
                selectPlatform(first, hint: found.platformHint)
            } else {
                picked = nil
                pickPlatform = ""
            }
            if let err = found.lookupError, !err.isEmpty, found.games.isEmpty {
                error = err
            }
            if found.games.isEmpty {
                if let q = found.query, !q.isEmpty {
                    title = q
                } else if let product = found.productTitle, !product.isEmpty {
                    title = product
                }
                if platform.isEmpty {
                    if let p = found.platform, !p.isEmpty {
                        platform = p
                    } else if let hint = found.platformHint, !hint.isEmpty {
                        platform = hint
                    }
                }
            }
            showReview = true
        } catch {
            // Still open the review, so the game can be typed in with its barcode.
            barcodeResult = nil
            results = []
            picked = nil
            pickPlatform = ""
            lookupFailure = "Couldn't look up this barcode. You can still enter the game by hand. (\(error.localizedDescription))"
            // Offline this fails at once, while the scanner is still closing,
            // and a sheet can't open until it has.
            try? await Task.sleep(for: .milliseconds(600))
            showReview = true
        }
    }

    private func addManual(title: String, platform: String, notes: String) {
        persistManual(title: title, platform: platform, notes: notes, edition: edition)
        didAdd(title)
    }

    private func persistManual(title: String, platform: String, notes: String, edition: String) {
        guard Self.completenessChosen(completeness) else { return }
        let code = digits(barcode)
        let item = LibraryItem.newLocal(
            title: title,
            platform: platform,
            region: region.isEmpty ? nil : region,
            completeness: completeness,
            notes: notes,
            barcode: code.isEmpty ? nil : code,
            edition: edition
        )
        try? store.add(item)
    }

    private func addFromIGDBPicked() async {
        guard let picked else { return }
        do {
            try await addFromIGDB(picked, platformId: resolvedPlatformId(picked), notes: notes, edition: edition, versions: versions)
            didAdd(Self.addedName(versions?.title ?? picked.name, edition: edition))
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func addFromIGDB(_ game: SearchGame, platformId: Int64?, notes: String, edition: String, versions: GameVersions?) async throws {
        let code = tab == 1 ? "" : digits(barcode)
        let request = [String(game.igdbId), platformId.map(String.init) ?? "", region, completeness, code, edition]
        let id = unconfirmedAdd?.request == request ? unconfirmedAdd!.id : UUID().uuidString.lowercased()
        unconfirmedAdd = (id, request)
        var item = try await store.api.createFromIGDB(
            gameId: versions?.igdbId(for: edition) ?? game.igdbId,
            platformId: platformId,
            region: region.isEmpty ? nil : region,
            completeness: completeness,
            barcode: code.isEmpty ? nil : code,
            notes: notes,
            title: versions?.title,
            edition: LibraryItem.normalizedEdition(edition),
            id: id
        )
        unconfirmedAdd = nil
        item.dirty = false
        if item.notes != notes {
            // The first try was saved, and the notes changed before this one.
            item = item.touching()
            item.notes = notes
        }
        try store.add(item)
    }

    private func clearScanState() {
        // One scanned import shouldn't make the next game an import too.
        if tab == 0 { region = "us" }
        barcode = ""
        barcodeResult = nil
        results = []
        picked = nil
        pickPlatform = ""
        title = ""
        platform = ""
        notes = ""
        edition = ""
        versions = nil
    }

    private func didAdd(_ name: String) {
        addedCount += 1
        lastAdded = name
        error = nil
        search = ""
        notes = ""
        clearScanState()
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        if tab == 0, keepScanning, BarcodeScannerView.isAvailable {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.55) {
                showScanner = true
            }
        }
    }
}

private struct ScanReviewSheet: View {
    let barcode: String
    let productTitle: String
    let owned: [OwnedCopy]
    let games: [SearchGame]
    let platformHint: String?
    let lookupError: String?
    let coverBase: String
    let hintedEdition: String
    @Binding var region: String
    @Binding var completeness: String
    @State private var picked: SearchGame?
    @State private var pickPlatform: String = ""
    @State private var title: String
    @State private var platform: String
    @State private var notes: String = ""
    @State private var edition: String
    @State private var versions: GameVersions?
    @State private var saving = false
    @State private var error: String?
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false

    var findOwned: (String, String, Int64?, String) -> [LibraryItem]
    var onCancel: () -> Void
    var onSaveIGDB: (SearchGame, Int64?, String, String, GameVersions?) async throws -> Void
    var onSaveManual: (String, String, String, String) -> Void
    var onSaved: (String) -> Void

    init(
        barcode: String,
        productTitle: String,
        owned: [OwnedCopy],
        games: [SearchGame],
        platformHint: String?,
        lookupError: String?,
        coverBase: String,
        region: Binding<String>,
        completeness: Binding<String>,
        initialPicked: SearchGame?,
        initialTitle: String,
        initialPlatform: String,
        hintedEdition: String,
        findOwned: @escaping (String, String, Int64?, String) -> [LibraryItem],
        onCancel: @escaping () -> Void,
        onSaveIGDB: @escaping (SearchGame, Int64?, String, String, GameVersions?) async throws -> Void,
        onSaveManual: @escaping (String, String, String, String) -> Void,
        onSaved: @escaping (String) -> Void
    ) {
        self.barcode = barcode
        self.productTitle = productTitle
        self.owned = owned
        self.games = games
        self.platformHint = platformHint
        self.lookupError = lookupError
        self.coverBase = coverBase
        self._region = region
        self._completeness = completeness
        self.findOwned = findOwned
        self.onCancel = onCancel
        self.onSaveIGDB = onSaveIGDB
        self.onSaveManual = onSaveManual
        self.onSaved = onSaved
        _picked = State(initialValue: initialPicked ?? games.first)
        _title = State(initialValue: initialTitle)
        _platform = State(initialValue: initialPlatform)
        self.hintedEdition = hintedEdition
        _edition = State(initialValue: Self.startingEdition(hintedEdition, for: initialPicked ?? games.first))
        if let game = initialPicked ?? games.first {
            let id = Self.preferredPlatform(game, hint: platformHint)
            _pickPlatform = State(initialValue: id == 0 ? "" : String(id))
        }
    }

    private var stillNeeded: String? {
        StillNeeded.note([
            "title": picked != nil || !title.trimmingCharacters(in: .whitespaces).isEmpty,
            "platform": picked != nil || !platform.trimmingCharacters(in: .whitespaces).isEmpty,
            "completeness": AddGameView.completenessChosen(completeness),
        ])
    }

    private var canSave: Bool { stillNeeded == nil }

    var body: some View {
        NavigationStack {
            Form {
                if !owned.isEmpty {
                    Section("Already on the shelf") {
                        ForEach(owned) { copy in
                            Text(copy.label)
                        }
                        Text("You can still add another copy.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                if let err = lookupError, !err.isEmpty, games.isEmpty {
                    Section { Text(err).foregroundStyle(.secondary) }
                }
                if let picked {
                    Section {
                        HStack(alignment: .top, spacing: 12) {
                            cover(picked.coverUrl)
                            VStack(alignment: .leading, spacing: 4) {
                                Text(picked.name).font(.headline)
                                if !productTitle.isEmpty, productTitle != picked.name {
                                    Text(productTitle).font(.caption).foregroundStyle(.secondary)
                                }
                            }
                        }
                        if picked.platforms.isEmpty {
                            TextField("Platform", text: $platform)
                        } else {
                            Picker("Platform", selection: $pickPlatform) {
                                ForEach(picked.platforms) { p in
                                    Text(p.name).tag(String(p.id))
                                }
                            }
                        }
                    }
                    if games.count > 1 {
                        Section("Other matches") {
                            ForEach(games) { game in
                                Button {
                                    self.picked = game
                                    edition = Self.startingEdition(hintedEdition, for: game)
                                    let id = Self.preferredPlatform(game, hint: platformHint)
                                    pickPlatform = id == 0 ? "" : String(id)
                                } label: {
                                    HStack {
                                        VStack(alignment: .leading) {
                                            Text(game.name)
                                            Text(game.platforms.map(\.name).joined(separator: ", "))
                                                .font(.caption)
                                                .foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        if picked.igdbId == game.igdbId {
                                            Image(systemName: "checkmark")
                                        }
                                    }
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                } else {
                    Section("Details") {
                        if !productTitle.isEmpty {
                            Text(productTitle).foregroundStyle(.secondary)
                        }
                        TextField("Title", text: $title)
                        TextField("Platform", text: $platform)
                    }
                }
                Section {
                    EditionFields(
                        edition: $edition, versions: $versions, gameId: picked?.igdbId,
                        platformId: picked.flatMap(resolvedPlatformId), adoptSelected: true
                    )
                    RegionPicker(region: $region)
                    Picker("Completeness", selection: $completeness) {
                        Text("Select…").tag("")
                        Text("Loose").tag("loose")
                        Text("CIB").tag("cib")
                        Text("New / sealed").tag("new")
                    }
                    TextField("Notes", text: $notes, axis: .vertical)
                    if !barcode.isEmpty {
                        LabeledContent("Barcode", value: barcode)
                    }
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
            }
            .ownedAlert(ownedCopies, isPresented: $askingAboutOwned) { Task { await save() } }
            .navigationTitle("Review copy")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { onCancel() }
                }
            }
            .safeAreaInset(edge: .bottom) {
                VStack(spacing: 8) {
                    if let stillNeeded {
                        Text(stillNeeded).font(.caption).foregroundStyle(.secondary)
                    }
                    HStack(spacing: 12) {
                        Button("Cancel") { onCancel() }
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 12)
                        Button {
                            ownedCopies = copiesOwned()
                            if ownedCopies.isEmpty {
                                Task { await save() }
                            } else {
                                askingAboutOwned = true
                            }
                        } label: {
                            if saving {
                                ProgressView()
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 12)
                            } else {
                                Text("Add")
                                    .fontWeight(.semibold)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 12)
                            }
                        }
                        .disabled(saving || !canSave)
                        .background(canSave ? AnyShapeStyle(.tint) : AnyShapeStyle(Color.gray.opacity(0.35)), in: RoundedRectangle(cornerRadius: 12))
                        .foregroundStyle(canSave ? Color.black : Color.secondary)
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
                .background(.bar)
            }
        }
    }

    @ViewBuilder
    private func cover(_ raw: String?) -> some View {
        let url = Self.coverURL(raw, base: coverBase)
        RoundedRectangle(cornerRadius: 6)
            .fill(Color(white: 0.12))
            .frame(width: 56, height: 74)
            .overlay {
                if let url {
                    AsyncImage(url: url) { phase in
                        if case .success(let image) = phase {
                            image.resizable().scaledToFit()
                        }
                    }
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 6))
    }

    private func copiesOwned() -> [LibraryItem] {
        guard let picked else { return findOwned(title, platform, nil, edition) }
        return findOwned(
            versions?.title ?? picked.name,
            AddGameView.platformName(picked, id: resolvedPlatformId(picked)) ?? platform,
            versions?.igdbId(for: edition) ?? picked.igdbId,
            edition
        )
    }

    private func save() async {
        saving = true
        error = nil
        defer { saving = false }
        do {
            if let picked {
                try await onSaveIGDB(picked, resolvedPlatformId(picked), notes, edition, versions)
                onSaved(AddGameView.addedName(versions?.title ?? picked.name, edition: edition))
            } else {
                onSaveManual(title, platform, notes, edition)
                onSaved(AddGameView.addedName(title, edition: edition))
            }
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func resolvedPlatformId(_ game: SearchGame) -> Int64? {
        if let id = Int64(pickPlatform), game.platforms.contains(where: { $0.id == id }) {
            return id
        }
        return game.platforms.first?.id
    }

    /// The barcode's edition, unless the game's own name already says it.
    private static func startingEdition(_ hint: String, for game: SearchGame?) -> String {
        game?.name.localizedCaseInsensitiveContains(hint) == true ? "" : hint
    }

    static func preferredPlatform(_ game: SearchGame, hint: String?) -> Int64 {
        let hint = hint?.lowercased() ?? ""
        if !hint.isEmpty {
            if let match = game.platforms.first(where: { $0.name.lowercased() == hint }) {
                return match.id
            }
            if let match = game.platforms.first(where: { $0.name.lowercased().contains(hint) }) {
                return match.id
            }
        }
        return game.platforms.first?.id ?? 0
    }

    static func coverURL(_ raw: String?, base: String) -> URL? {
        guard let raw, !raw.isEmpty else { return nil }
        if let u = URL(string: raw), u.scheme != nil { return u }
        let root = base.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !root.isEmpty else { return nil }
        return URL(string: root + (raw.hasPrefix("/") ? raw : "/" + raw))
    }
}

extension View {
    func ownedAlert(_ copies: [LibraryItem], isPresented: Binding<Bool>, add: @escaping () -> Void) -> some View {
        alert("You already have this", isPresented: isPresented) {
            Button("Add another copy", action: add)
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(copies.map(\.copyLabel).joined(separator: "\n"))
        }
    }
}
