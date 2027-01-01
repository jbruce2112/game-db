import SwiftUI

/// Switches between the libraries, from the navigation bar.
struct LibrarySwitcher: View {
    @Environment(LibraryStore.self) private var store

    var body: some View {
        @Bindable var store = store
        Picker("Library", selection: $store.library) {
            ForEach(store.libraries) { Text($0.title).tag($0) }
        }
        .pickerStyle(.segmented)
        .frame(maxWidth: 240)
    }
}

extension View {
    /// Titles a screen with the library on it, and the switcher once there is
    /// more than one.
    func libraryTitle(_ store: LibraryStore) -> some View {
        navigationTitle(store.library.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if store.libraries.count > 1 {
                    ToolbarItem(placement: .principal) { LibrarySwitcher() }
                }
            }
    }
}

/// Picks a platform or format to show. All stays in place while the rest scroll.
struct PlatformBar: View {
    @Environment(LibraryStore.self) private var store
    @State private var showAll = false

    var body: some View {
        let rows = store.platformCounts.sorted { $0.count == $1.count ? $0.name < $1.name : $0.count > $1.count }
        let labels = PlatformName.labels(for: rows.map(\.name))
        HStack(spacing: 8) {
            chip("All", count: store.shelfCount, id: "", name: "All \(store.library.items)")
            ScrollViewReader { reader in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(rows, id: \.name) { row in
                            chip(labels[row.name] ?? row.name, count: row.count, id: row.name, name: row.name)
                                .id(row.name)
                        }
                    }
                }
                .onChange(of: store.platformFilter, initial: true) { _, name in
                    if !name.isEmpty { withAnimation { reader.scrollTo(name, anchor: .center) } }
                }
            }
            if rows.count > 4 {
                Button { showAll = true } label: {
                    Image(systemName: "list.bullet")
                        .frame(width: 40, height: 36)
                        .background(Color(white: 0.16), in: Capsule())
                }
                .accessibilityLabel("All \(store.library.formatsLabel.lowercased())")
            }
        }
        .padding(.horizontal)
        .padding(.vertical, 8)
        .background(.black)
        .sheet(isPresented: $showAll) { PlatformList() }
    }

    private func chip(_ label: String, count: Int, id: String, name: String) -> some View {
        let selected = store.platformFilter == id
        return Button { store.platformFilter = id } label: {
            HStack(spacing: 5) {
                Text(label).fontWeight(.medium)
                Text("\(count)")
                    .monospacedDigit()
                    .foregroundStyle(selected ? Color.black.opacity(0.7) : .secondary)
            }
            .font(.subheadline)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 13)
            .frame(minHeight: 36)
            .foregroundStyle(selected ? .black : .primary)
            .background(selected ? store.accent.color : Color(white: 0.16), in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(name), \(count)")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// Every platform by name, for when the bar holds too many to scroll through.
private struct PlatformList: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                row("All \(store.library.items)", count: store.shelfCount, id: "")
                ForEach(store.platformCounts, id: \.name) { row($0.name, count: $0.count, id: $0.name) }
            }
            .navigationTitle(store.library.formatsLabel)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
    }

    private func row(_ label: String, count: Int, id: String) -> some View {
        let selected = store.platformFilter == id
        return Button {
            store.platformFilter = id
            dismiss()
        } label: {
            HStack {
                Text(label).foregroundStyle(Color.primary)
                Spacer()
                Text("\(count)").monospacedDigit().foregroundStyle(Color.secondary)
                Image(systemName: "checkmark").opacity(selected ? 1 : 0)
            }
        }
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// The format of an album or movie: free text with the usual ones to pick from.
struct FormatField: View {
    @Binding var format: String
    var library: MediaLibrary

    var body: some View {
        HStack {
            TextField(library.formatLabel, text: $format)
            Menu {
                ForEach(library.commonFormats, id: \.self) { name in
                    Button(name) { format = name }
                }
            } label: {
                Image(systemName: "chevron.up.chevron.down")
            }
            .accessibilityLabel("Common formats")
        }
    }
}
