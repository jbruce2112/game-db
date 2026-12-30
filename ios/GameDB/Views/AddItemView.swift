import SwiftUI
import UIKit

/// Adds an album or movie by hand. Works without a server.
struct AddItemView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var library: MediaLibrary

    @State private var title = ""
    // Format and region stay for the next one, since shelves are usually added in order.
    @State private var format = ""
    @State private var region = "us"
    @State private var edition = ""
    @State private var barcode = ""
    @State private var notes = ""
    @State private var addedCount = 0
    @State private var lastAdded = ""
    @State private var error: String?
    @State private var showScanner = false
    @State private var ownedCopies: [LibraryItem] = []
    @State private var askingAboutOwned = false

    private var draft: LibraryItem {
        let code = barcode.filter(\.isNumber)
        return LibraryItem.newLocal(
            title: title.trimmingCharacters(in: .whitespaces),
            platform: format.trimmingCharacters(in: .whitespaces),
            region: region.isEmpty ? nil : region,
            completeness: "unknown",
            notes: notes,
            barcode: code.isEmpty ? nil : code,
            edition: edition,
            library: library
        )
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
                    FormatField(format: $format, library: library)
                    EditionFields(edition: $edition, versions: .constant(nil), library: library)
                    RegionPicker(region: $region)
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
                    Button("Add to library") {
                        let item = draft
                        ownedCopies = store.items.filter { ($0.deletedAt ?? "").isEmpty && item.isSameCopy(as: $0) }
                        if ownedCopies.isEmpty {
                            save()
                        } else {
                            askingAboutOwned = true
                        }
                    }
                    .disabled(draft.title.isEmpty || draft.platform.isEmpty)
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

    private func save() {
        let item = draft
        do {
            try store.add(item)
        } catch {
            self.error = error.localizedDescription
            return
        }
        error = nil
        addedCount += 1
        lastAdded = item.title
        title = ""
        edition = ""
        barcode = ""
        notes = ""
        UINotificationFeedbackGenerator().notificationOccurred(.success)
    }
}
