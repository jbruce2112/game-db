import SwiftUI
import UIKit

struct LibraryView: View {
    @Environment(LibraryStore.self) private var store
    @State private var showAdd = false
    @State private var showSettings = false
    @State private var csvShare: CSVShare?
    @State private var compactColumn: NavigationSplitViewColumn = .detail
    @State private var pendingDelete: LibraryItem?
    @State private var openFromMenu: LibraryItem?
    @State private var showStats = false
    @State private var showPriceCheck = false

    var body: some View {
        NavigationSplitView(preferredCompactColumn: $compactColumn) {
            PlatformSidebar {
                compactColumn = .detail
            }
                .navigationTitle(store.library.formatsLabel)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button { showSettings = true } label: {
                            Image(systemName: store.isPaired ? "externaldrive.badge.checkmark" : "externaldrive")
                        }
                        .accessibilityLabel("Settings")
                    }
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            showStats = true
                            compactColumn = .detail
                        } label: {
                            Image(systemName: "chart.bar")
                        }
                        .accessibilityLabel("Statistics")
                    }
                    ToolbarItem(placement: .topBarTrailing) {
                        Button(store.library.title) { compactColumn = .detail }
                    }
                }
        } detail: {
            libraryStack
        }
        .navigationSplitViewColumnWidth(min: 200, ideal: 240, max: 320)
        .preferredColorScheme(.dark)
        .sheet(item: $csvShare) { share in
            ShareSheet(items: [share.url])
        }
        .sheet(isPresented: $showAdd) {
            if store.library == .game {
                AddGameView()
            } else if store.library == .music, store.isPaired, store.albumSearch {
                AddAlbumView()
            } else {
                AddItemView(library: store.library)
            }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .sheet(isPresented: $showPriceCheck) { PriceCheckView() }
    }

    private var libraryStack: some View {
        NavigationStack {
            let shown = store.filtered
            VStack(spacing: 0) {
                if shown.isEmpty {
                    LibrarySwitcher()
                        .padding(.horizontal)
                        .padding(.top, 8)
                    ContentUnavailableView(
                        emptyTitle,
                        systemImage: "square.stack",
                        description: Text(emptyDescription)
                    )
                    .padding(.bottom, 88)
                } else {
                    ScrollView {
                        LibrarySwitcher()
                            .padding(.horizontal)
                            .padding(.top, 8)
                        if let cents = store.valueCents(of: shown) {
                            Text("Shelf \(PriceQuote.usd(cents))")
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.horizontal)
                                .padding(.top, 8)
                        }
                        LazyVGrid(columns: [GridItem(.adaptive(minimum: 110), spacing: 12)], spacing: 12) {
                            ForEach(shown) { item in
                                NavigationLink(value: item) {
                                    GameGridCell(
                                        item: item,
                                        artist: store.album(of: item).artist,
                                        version: item.versionLabel(showRegion: store.multipleVersions.contains(item.gameKey)),
                                        price: item.priceCents(quote: store.quotes[item.id]).map(PriceQuote.usd)
                                    )
                                }
                                .buttonStyle(.plain)
                                .contextMenu {
                                    Button("View details", systemImage: "info.circle") {
                                        openFromMenu = item
                                    }
                                    Button("Delete", systemImage: "trash", role: .destructive) {
                                        pendingDelete = item
                                    }
                                } preview: {
                                    GamePeekPreview(
                                        item: item,
                                        image: store.cachedDisplayCover(for: item)
                                    )
                                }
                            }
                        }
                        .padding()
                        .padding(.bottom, 72)
                    }
                    .refreshable { await store.runSync() }
                }
            }
            .navigationTitle(store.platformFilter.isEmpty ? store.library.title : store.platformFilter)
            .navigationDestination(for: LibraryItem.self) { item in
                GameDetailView(itemID: item.id)
            }
            .navigationDestination(item: $openFromMenu) { item in
                GameDetailView(itemID: item.id)
            }
            .navigationDestination(isPresented: $showStats) {
                StatsView()
            }
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: {
                        Image(systemName: store.isPaired ? "externaldrive.badge.checkmark" : "externaldrive")
                    }
                    .accessibilityLabel("Settings")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        if store.library == .game {
                            Section("Cover art") {
                                Button {
                                    store.coverArt = .poster
                                } label: {
                                    Label("IGDB posters", systemImage: store.coverArt == .poster ? "checkmark" : "photo")
                                }
                                Button {
                                    store.coverArt = .box
                                } label: {
                                    Label("Platform boxes", systemImage: store.coverArt == .box ? "checkmark" : "shippingbox")
                                }
                            }
                            Button("Price check", systemImage: "dollarsign.circle") { showPriceCheck = true }
                        }
                        Button("Statistics", systemImage: "chart.bar") { showStats = true }
                        Section("Sort") {
                            if store.library == .music {
                                Button {
                                    store.order = "artist"
                                } label: {
                                    Label("Artist", systemImage: store.order == "artist" ? "checkmark" : "music.mic")
                                }
                            }
                            Button {
                                store.order = "title"
                            } label: {
                                Label("Title", systemImage: store.order == "title" ? "checkmark" : "textformat")
                            }
                            Button {
                                store.order = "added"
                            } label: {
                                Label("Date added", systemImage: store.order == "added" ? "checkmark" : "calendar")
                            }
                        }
                        Button("Export CSV", systemImage: "square.and.arrow.up") {
                            if let url = try? LibraryCSV.fileURL(from: store.shelf, library: store.library) {
                                csvShare = CSVShare(url: url)
                            }
                        }
                        .disabled(store.shelfCount == 0)
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                    .accessibilityLabel("More")
                }
                ToolbarItem(placement: .primaryAction) {
                    Button {
                        showAdd = true
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("Add \(store.library.item)")
                }
            }
            .overlay(alignment: .bottom) {
                FloatingSearchBar()
                    .padding(.bottom, 10)
            }
            .confirmationDialog(
                "Delete \(pendingDelete?.title ?? "this \(store.library.item)")?",
                isPresented: Binding(
                    get: { pendingDelete != nil },
                    set: { if !$0 { pendingDelete = nil } }
                ),
                titleVisibility: .visible
            ) {
                Button("Delete", role: .destructive) {
                    if let pendingDelete {
                        try? store.delete(pendingDelete)
                    }
                    pendingDelete = nil
                }
                Button("Cancel", role: .cancel) { pendingDelete = nil }
            }
        }
    }

    private var emptyTitle: String {
        if !store.query.isEmpty || !store.platformFilter.isEmpty {
            return "No matching \(store.library.items)"
        }
        return "Nothing on the shelf yet"
    }

    private var emptyDescription: String {
        if !store.query.isEmpty || !store.platformFilter.isEmpty {
            return "Try a different title or clear the filter."
        }
        return "Add \(store.library.itemWithArticle), even while offline."
    }
}

private struct GameGridCell: View {
    var item: LibraryItem
    var artist: String?
    var version: String
    var price: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            CoverView(item: item)
                .frame(maxWidth: .infinity)
            Text(item.title)
                .font(.caption)
                .foregroundStyle(.primary)
                .lineLimit(2)
            if let artist {
                Text(artist)
                    .font(.caption2)
                    .foregroundStyle(.primary)
                    .lineLimit(1)
            }
            if !version.isEmpty {
                Text(version)
                    .font(.caption2)
                    .foregroundStyle(.primary)
                    .lineLimit(2)
            }
            Text(item.platform)
                .font(.caption2)
                .foregroundStyle(.secondary)
                .lineLimit(1)
            Text(RFC3339.addedLabel(item.createdAt))
                .font(.caption2)
                .foregroundStyle(.secondary)
                .lineLimit(1)
            if let price {
                Text(price)
                    .font(.caption2)
                    .foregroundStyle(.yellow)
                    .lineLimit(1)
            }
        }
    }
}

struct GamePeekPreview: View {
    var item: LibraryItem
    var image: UIImage?

    /// Context-menu previews are snapshotted in an isolated host with no
    /// proposed size. Pin a frame that matches the scan so boxes are not cropped.
    var body: some View {
        let size = peekSize
        Group {
            if let resolvedImage {
                Image(uiImage: resolvedImage)
                    .renderingMode(.original)
                    .resizable()
                    .frame(width: size.width, height: size.height)
            } else {
                ZStack {
                    Color(white: 0.12)
                    Text(item.title)
                        .font(.headline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(16)
                }
                .frame(width: size.width, height: size.height)
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 8))
    }

    private var peekSize: CGSize {
        let maxSide: CGFloat = 280
        guard let img = resolvedImage, img.size.width > 1, img.size.height > 1 else {
            return CGSize(width: 210, height: 280)
        }
        let ratio = img.size.width / img.size.height
        if ratio >= 1 {
            return CGSize(width: maxSide, height: (maxSide / ratio).rounded())
        }
        return CGSize(width: (maxSide * ratio).rounded(), height: maxSide)
    }

    private var resolvedImage: UIImage? {
        image ?? CoverFile.image(for: item.boxCoverId) ?? CoverFile.image(for: item.coverId)
    }
}

private struct PlatformSidebar: View {
    @Environment(LibraryStore.self) private var store
    var onPick: () -> Void

    var body: some View {
        List {
            platformRow(label: "All \(store.library.items)", count: store.shelfCount, id: "")
            ForEach(store.platformCounts, id: \.name) { row in
                platformRow(label: row.name, count: row.count, id: row.name)
            }
        }
        .listStyle(.sidebar)
    }

    private func platformRow(label: String, count: Int, id: String) -> some View {
        let selected = store.platformFilter == id
        return Button {
            store.platformFilter = id
            onPick()
        } label: {
            HStack {
                Text(label)
                    .foregroundStyle(selected ? Color(red: 0.89, green: 0.69, blue: 0.29) : .primary)
                    .lineLimit(1)
                Spacer()
                Text("\(count)")
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(selected ? Color(red: 0.89, green: 0.69, blue: 0.29) : .secondary)
            }
        }
        .listRowBackground(selected ? Color(red: 0.89, green: 0.69, blue: 0.29).opacity(0.16) : Color.clear)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

private struct FloatingSearchBar: View {
    @Environment(LibraryStore.self) private var store
    @FocusState private var isFocused: Bool

    private var expanded: Bool { isFocused || !store.query.isEmpty }

    var body: some View {
        @Bindable var store = store
        HStack(spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                TextField("Search", text: $store.query)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.search)
                    .focused($isFocused)
                    .multilineTextAlignment(expanded ? .leading : .center)
                if expanded && !store.query.isEmpty {
                    Button {
                        store.query = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(.secondary)
                    }
                    .accessibilityLabel("Clear search")
                }
                if !expanded {
                    statusDot
                }
            }
            .padding(.horizontal, expanded ? 14 : 16)
            .padding(.vertical, 11)
            .libraryGlassCapsule()
            .frame(maxWidth: expanded ? .infinity : 200)
            .contentShape(Capsule())

            if expanded {
                Button("Cancel") {
                    store.query = ""
                    isFocused = false
                }
                .font(.body)
                .foregroundStyle(.primary)
                .transition(.opacity.combined(with: .move(edge: .trailing)))
            }
        }
        .padding(.horizontal, expanded ? 16 : 0)
        .frame(maxWidth: .infinity)
        .animation(.spring(duration: 0.32, bounce: 0.12), value: expanded)
        .accessibilityElement(children: .contain)
    }

    private var statusDot: some View {
        Circle()
            .fill(statusColor)
            .frame(width: 7, height: 7)
            .opacity(0.55)
            .padding(.leading, 2)
            .accessibilityLabel(statusText)
    }

    private var statusColor: Color {
        if !store.isPaired { return .secondary }
        return store.online ? .green : .orange
    }

    private var statusText: String {
        if !store.isPaired { return "Local only" }
        if store.online {
            if let last = store.lastSync {
                return "Online, last synced \(last.formatted(date: .omitted, time: .shortened))"
            }
            return "Online"
        }
        return store.syncMessage.isEmpty ? "Offline" : store.syncMessage
    }
}

private extension View {
    @ViewBuilder
    func libraryGlassCapsule() -> some View {
        if #available(iOS 26.0, *) {
            self.glassEffect(.regular.interactive(), in: Capsule())
        } else {
            self
                .background(.ultraThinMaterial, in: Capsule())
                .overlay {
                    Capsule().strokeBorder(.white.opacity(0.14), lineWidth: 0.5)
                }
                .shadow(color: .black.opacity(0.28), radius: 18, y: 8)
        }
    }
}

private struct CSVShare: Identifiable {
    let id = UUID()
    let url: URL
}

private struct ShareSheet: UIViewControllerRepresentable {
    var items: [Any]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
