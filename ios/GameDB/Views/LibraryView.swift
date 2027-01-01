import SwiftUI
import UIKit

struct LibraryView: View {
    @Environment(LibraryStore.self) private var store
    @Binding var path: [LibraryItem]
    @State private var showAdd = false
    @State private var showPriceCheck = false
    @State private var fillingRegions = false
    @State private var pendingDelete: LibraryItem?
    @State private var gridWidth: CGFloat = 0

    var body: some View {
        let shown = store.filtered
        NavigationStack(path: $path) {
            Group {
                if shown.isEmpty {
                    empty
                } else {
                    ScrollView {
                        summary(shown)
                        if store.regionFilter == "", store.library == .game {
                            Button("Fill in missing regions", systemImage: "globe") { fillingRegions = true }
                                .buttonStyle(.bordered)
                                .padding(.bottom, 8)
                        }
                        grid(shown)
                    }
                    // Another platform or order starts at the top.
                    .id([store.library.rawValue, store.platformFilter, store.regionFilter ?? "all", store.order])
                    .refreshable { await store.runSync() }
                }
            }
            .safeAreaInset(edge: .top, spacing: 0) {
                if store.shelfCount > 0 { PlatformBar() }
            }
            .libraryTitle(store)
            .navigationDestination(for: LibraryItem.self) { GameDetailView(itemID: $0.id) }
            .toolbar {
                if store.library == .game {
                    ToolbarItem(placement: .topBarLeading) {
                        Button("Price check", systemImage: "dollarsign") { showPriceCheck = true }
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Add \(store.library.item)", systemImage: "plus") { showAdd = true }
                }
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
        .sheet(isPresented: $showAdd) {
            if store.library == .game {
                AddGameView()
            } else if store.library == .music, store.isPaired, store.albumSearch {
                AddAlbumView()
            } else if store.library == .movie, store.isPaired, store.movieSearch {
                AddMovieView()
            } else {
                AddItemView(library: store.library)
            }
        }
        .sheet(isPresented: $showPriceCheck) { PriceCheckView() }
        .sheet(isPresented: $fillingRegions) { MissingRegionsView() }
    }

    /// How many there are, what they are worth, and the order they are in.
    private func summary(_ shown: [LibraryItem]) -> some View {
        @Bindable var store = store
        return HStack {
            Text("\(shown.count) \(shown.count == 1 ? store.library.item : store.library.items)"
                + (store.valueCents(of: shown).map { " · \(PriceQuote.usd($0))" } ?? ""))
                .foregroundStyle(.secondary)
            if store.isPaired, !store.online, !store.syncMessage.isEmpty {
                Image(systemName: "wifi.slash")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("Server not reachable")
            }
            Spacer()
            regionMenu
            Menu {
                Picker("Sort", selection: $store.order) {
                    if store.library == .music { Text("Artist").tag("artist") }
                    Text("Title").tag("title")
                    Text("Date added").tag("added")
                }
            } label: {
                HStack(spacing: 4) {
                    Text(["artist": "Artist", "added": "Date added"][store.order] ?? "Title")
                    Image(systemName: "arrow.up.arrow.down").font(.caption)
                }
                .padding(.vertical, 6)
            }
            .accessibilityLabel("Sort")
        }
        .font(.subheadline)
        .padding(.horizontal)
    }

    /// Picks a region to show. Hidden while everything has the same one.
    @ViewBuilder
    private var regionMenu: some View {
        @Bindable var store = store
        let counts = store.regionCounts
        if counts.count > 1 || store.regionFilter != nil {
            Menu {
                Picker("Region", selection: $store.regionFilter) {
                    Text("All regions").tag(String?.none)
                    ForEach((LibraryItem.regions + [""]).filter { counts[$0] != nil || $0 == store.regionFilter }, id: \.self) { code in
                        Text("\(regionTitle(code)) (\(counts[code] ?? 0))").tag(String?.some(code))
                    }
                }
            } label: {
                HStack(spacing: 4) {
                    Text(store.regionFilter.map(regionTitle) ?? "Region")
                    Image(systemName: "globe").font(.caption)
                }
                .padding(.vertical, 6)
            }
            .accessibilityLabel("Region")
        }
    }

    private func regionTitle(_ code: String) -> String {
        code.isEmpty ? "No region" : LibraryItem.regionName(code)
    }

    /// Rows of covers that stand on one line, whatever their shapes. A
    /// `LazyVGrid` can only line up their tops.
    private func grid(_ shown: [LibraryItem]) -> some View {
        let spacing: CGFloat = 12
        let columns = max(Int((gridWidth + spacing) / (110 + spacing)), 1)
        let width = (gridWidth - spacing * CGFloat(columns - 1)) / CGFloat(columns)
        return LazyVStack(alignment: .leading, spacing: 18) {
            if width > 0 {
                ForEach(rows(of: shown, columns), id: \.first?.id) { row in
                    HStack(alignment: .coverBottom, spacing: spacing) {
                        ForEach(row) { cell($0).frame(width: width) }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { gridWidth = $0 }
        .padding(.horizontal)
        .padding(.bottom, 24)
    }

    private func rows(of items: [LibraryItem], _ columns: Int) -> [[LibraryItem]] {
        stride(from: 0, to: items.count, by: columns).map { Array(items[$0..<min($0 + columns, items.count)]) }
    }

    private func cell(_ item: LibraryItem) -> some View {
        NavigationLink(value: item) {
            GameGridCell(
                item: item,
                artist: store.album(of: item).artist,
                version: item.versionLabel(showRegion: store.multipleVersions.contains(item.gameKey)),
                price: item.priceCents(quote: store.quotes[item.id]).map(PriceQuote.usd),
                showsPlatform: store.platformFilter.isEmpty,
                showsDate: store.order == "added"
            )
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button("View details", systemImage: "info.circle") { path.append(item) }
            Button("Delete", systemImage: "trash", role: .destructive) { pendingDelete = item }
        } preview: {
            GamePeekPreview(item: item, image: store.cachedDisplayCover(for: item))
        }
    }

    @ViewBuilder
    private var empty: some View {
        if let region = store.regionFilter {
            ContentUnavailableView {
                Label("No \(store.library.items) here", systemImage: "square.stack")
            } description: {
                Text("Showing only: \(regionTitle(region)).")
            } actions: {
                Button("Show all regions") { store.regionFilter = nil }
            }
            .frame(maxHeight: .infinity)
        } else {
            nothing
        }
    }

    private var nothing: some View {
        ContentUnavailableView(
            store.platformFilter.isEmpty ? "Nothing on the shelf yet" : "No \(store.library.items) left here",
            systemImage: "square.stack",
            description: Text(store.platformFilter.isEmpty
                ? "Add \(store.library.itemWithArticle), even while offline."
                : "Tap All to see your other \(store.library.items).")
        )
        .frame(maxHeight: .infinity)
    }
}

private struct GameGridCell: View {
    var item: LibraryItem
    var artist: String?
    var version: String
    var price: String?
    var showsPlatform: Bool
    var showsDate: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            CoverView(item: item)
                .frame(maxWidth: .infinity)
                .padding(.bottom, 3)
                .alignmentGuide(.coverBottom) { $0[.bottom] }
            Text(item.title)
                .font(.caption.weight(.medium))
                .lineLimit(2)
            if let artist {
                Text(artist).lineLimit(1)
            }
            if !version.isEmpty {
                Text(version).lineLimit(2)
            }
            if showsPlatform {
                Text(item.platform)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if showsDate {
                Text(RFC3339.addedLabel(item.createdAt))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if let price {
                Text(price)
                    .foregroundStyle(.tint)
                    .lineLimit(1)
            }
        }
        .font(.caption2)
    }
}

private extension VerticalAlignment {
    enum CoverBottom: AlignmentID {
        static func defaultValue(in context: ViewDimensions) -> CGFloat { context[.bottom] }
    }

    /// Where a cover ends and its text begins.
    static let coverBottom = VerticalAlignment(CoverBottom.self)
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
