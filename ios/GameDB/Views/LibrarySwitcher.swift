import SwiftUI

/// Tabs for the libraries. Hidden while there is only one to show.
struct LibrarySwitcher: View {
    @Environment(LibraryStore.self) private var store

    var body: some View {
        @Bindable var store = store
        let libraries = store.libraries
        if libraries.count > 1 {
            Picker("Library", selection: $store.library) {
                ForEach(libraries) { Text($0.title).tag($0) }
            }
            .pickerStyle(.segmented)
        }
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
