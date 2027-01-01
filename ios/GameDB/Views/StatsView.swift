import Charts
import SwiftUI

struct StatsView: View {
    @Environment(LibraryStore.self) private var store
    /// Shows a platform's items in the library.
    var openPlatform: (String) -> Void
    /// Shows a region's items in the library, "" for those without one.
    var openRegion: (String) -> Void

    @State private var yearPlatform = ""
    @State private var cumulativePlatform = ""
    @State private var showAllPlatforms = false
    @State private var fillingRegions = false

    private static let platformRows = 6

    var body: some View {
        let stats = store.stats
        let library = store.library
        let format = library.formatLabel.lowercased()
        NavigationStack {
            Group {
                if stats.total == 0 {
                    ContentUnavailableView(
                        "Nothing on the shelf yet",
                        systemImage: "chart.bar",
                        description: Text("Add \(library.itemWithArticle) to see counts by \(format) and region.")
                    )
                } else {
                    List {
                        tiles(stats, library)
                        platforms(stats)
                        yearCharts(stats)
                        prices(stats, library)
                        regions(stats, library)
                        if library == .game {
                            Section("Completeness") { bars(stats.completeness, total: stats.total) }
                        }
                        Section("Records") {
                            LabeledContent("With cover", value: ShelfStats.percent(stats.withCover, of: stats.total))
                            LabeledContent("With barcode", value: ShelfStats.percent(stats.withBarcode, of: stats.total))
                            LabeledContent("With price", value: ShelfStats.percent(stats.priced, of: stats.total))
                        }
                    }
                    .id(library)
                    .contentMargins(.top, 12, for: .scrollContent)
                }
            }
            .libraryTitle(store)
            .navigationDestination(for: ShelfPriceRow.self) { GameDetailView(itemID: $0.id) }
        }
        .sheet(isPresented: $fillingRegions) { MissingRegionsView() }
        .onChange(of: store.library) {
            yearPlatform = ""
            cumulativePlatform = ""
            showAllPlatforms = false
        }
    }

    private func tiles(_ stats: ShelfStats, _ library: MediaLibrary) -> some View {
        Section {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 12), GridItem(.flexible())], spacing: 12) {
                tile(library.itemsTitle, "\(stats.total)")
                tile(library.formatsLabel, "\(stats.platforms.count)")
                if let shelf = stats.shelfCents, let median = stats.medianCents {
                    tile("Shelf value", PriceQuote.usd(shelf))
                    tile("Median price", PriceQuote.usd(median))
                }
            }
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
        }
    }

    private func tile(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(value)
                .font(.title2.bold().monospacedDigit())
                .foregroundStyle(.tint)
                .lineLimit(1)
                .minimumScaleFactor(0.6)
            Text(label)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 18))
        .accessibilityElement(children: .combine)
    }

    private func platforms(_ stats: ShelfStats) -> some View {
        let rows = showAllPlatforms ? stats.platforms : Array(stats.platforms.prefix(Self.platformRows))
        let most = stats.platforms.first?.count ?? 0
        return Section("By \(store.library.formatLabel.lowercased())") {
            ForEach(rows, id: \.name) { row in
                link(row, total: stats.total, most: most) { openPlatform(row.name) }
            }
            if stats.platforms.count > Self.platformRows {
                Button(showAllPlatforms ? "Show fewer" : "Show all \(stats.platforms.count)") {
                    withAnimation { showAllPlatforms.toggle() }
                }
            }
        }
    }

    private func regions(_ stats: ShelfStats, _ library: MediaLibrary) -> some View {
        let most = stats.regions.map(\.count).max() ?? 0
        let missing = stats.regions.first { $0.code.isEmpty }?.count ?? 0
        return Section("Region") {
            ForEach(stats.regions, id: \.code) { row in
                link(row, total: stats.total, most: most) { openRegion(row.code) }
            }
            if library == .game, missing > 0 {
                Button("Fill in \(missing) missing \(missing == 1 ? "region" : "regions")") { fillingRegions = true }
            }
        }
    }

    /// A bar that opens what it counts in the library.
    private func link(_ row: ShelfRow, total: Int, most: Int, open: @escaping () -> Void) -> some View {
        Button(action: open) {
            HStack {
                StatBar(name: row.name, value: "\(row.count)", share: ShelfStats.percent(row.count, of: total), length: fraction(row.count, most))
                Image(systemName: "chevron.right")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint("Shows them in your library")
    }

    private func bars(_ rows: [ShelfRow], total: Int) -> some View {
        let most = rows.map(\.count).max() ?? 0
        return ForEach(rows, id: \.name) { row in
            StatBar(name: row.name, value: "\(row.count)", share: ShelfStats.percent(row.count, of: total), length: fraction(row.count, most))
        }
    }

    private func fraction(_ n: Int, _ most: Int) -> Double { most > 0 ? Double(n) / Double(most) : 0 }

    @ViewBuilder
    private func prices(_ stats: ShelfStats, _ library: MediaLibrary) -> some View {
        if let shelf = stats.shelfCents, let most = stats.valueByPlatform.first?.cents {
            Section {
                ForEach(stats.valueByPlatform, id: \.name) { row in
                    StatBar(name: row.name, value: PriceQuote.usd(row.cents), share: ShelfStats.percent(row.cents, of: shelf), length: fraction(row.cents, most))
                }
            } header: {
                Text("Value by \(library.formatLabel.lowercased())")
            } footer: {
                Text(library == .game
                    ? "Your own prices where entered, otherwise eBay asking prices. Completeness “unknown” uses the CIB quote when present."
                    : "From the prices you entered.")
            }
        }
        if !stats.mostExpensive.isEmpty {
            Section("Most expensive") {
                ForEach(stats.mostExpensive, id: \.id) { row in
                    NavigationLink(value: row) {
                        HStack(alignment: .firstTextBaseline) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(row.title)
                                    .lineLimit(1)
                                Text(row.platform)
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                            }
                            Spacer()
                            Text(PriceQuote.usd(row.cents))
                                .monospacedDigit()
                                .foregroundStyle(.tint)
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func yearCharts(_ stats: ShelfStats) -> some View {
        let added = stats.countsByYear(platform: yearPlatform)
        yearSection("Added by year", footer: "Copies added in each year.", stats: stats, platform: $yearPlatform, rows: added) {
            ForEach(added, id: \.year) { row in
                BarMark(x: .value("Year", String(row.year)), y: .value("Copies", row.count))
                    .cornerRadius(3)
            }
        }
        let size = stats.cumulativeByYear(platform: cumulativePlatform)
        yearSection("Shelf size", footer: "Copies on the shelf by the end of each year.", stats: stats, platform: $cumulativePlatform, rows: size) {
            ForEach(size, id: \.year) { row in
                LineMark(x: .value("Year", String(row.year)), y: .value("Copies", row.count))
                PointMark(x: .value("Year", String(row.year)), y: .value("Copies", row.count))
            }
        }
    }

    private func yearSection(
        _ title: String,
        footer: String,
        stats: ShelfStats,
        platform: Binding<String>,
        rows: [ShelfYearRow],
        @ChartContentBuilder marks: () -> some ChartContent
    ) -> some View {
        Section {
            Picker(store.library.formatLabel, selection: platform) {
                Text("All \(store.library.formatsLabel.lowercased())").tag("")
                ForEach(stats.platforms, id: \.name) { row in
                    Text(row.name).tag(row.name)
                }
            }
            if rows.isEmpty {
                Text("No added dates to chart.")
                    .foregroundStyle(.secondary)
            } else {
                Chart(content: marks)
                    .foregroundStyle(store.accent.color)
                    .chartXAxis {
                        AxisMarks(values: ShelfStats.axisYears(rows.map(\.year)).map(String.init)) { value in
                            AxisValueLabel {
                                if let year = value.as(String.self) {
                                    Text("’\(year.suffix(2))").font(.caption2)
                                }
                            }
                        }
                    }
                    .chartYAxis { AxisMarks(position: .leading) }
                    .frame(height: 170)
                    .padding(.vertical, 4)
                    .accessibilityElement()
                    .accessibilityLabel(rows.map { "\($0.year): \($0.count)" }.joined(separator: ", "))
            }
        } header: {
            Text(title)
        } footer: {
            Text(footer)
        }
    }
}

/// A name, a bar as long as its part of the longest one, and the amount.
private struct StatBar: View {
    var name: String
    var value: String
    var share: String
    var length: Double
    @ScaledMetric(relativeTo: .subheadline) private var nameWidth = 130
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Text(name)
                        Spacer()
                        amount
                    }
                    bar
                }
            } else {
                HStack(spacing: 10) {
                    Text(name)
                        .lineLimit(1)
                        .frame(width: nameWidth, alignment: .leading)
                    bar
                    amount
                }
            }
        }
        .font(.subheadline)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(name), \(value), \(share)")
    }

    private var amount: some View {
        HStack(spacing: 6) {
            Text(value)
            Text(share)
                .font(.caption)
                .foregroundStyle(.secondary)
                .frame(minWidth: 30, alignment: .trailing)
        }
        .monospacedDigit()
        .lineLimit(1)
        .fixedSize()
    }

    private var bar: some View {
        GeometryReader { geo in
            Capsule()
                .fill(.tint)
                .frame(width: max(4, geo.size.width * min(max(length, 0), 1)))
        }
        .frame(height: 7)
    }
}
