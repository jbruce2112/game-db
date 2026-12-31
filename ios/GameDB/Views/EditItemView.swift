import SwiftUI

/// Changes one item. Nothing is kept until Save, and leaving with changes asks first.
struct EditItemView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var item: LibraryItem

    @State private var draft: ItemDraft
    @State private var versions: GameVersions?
    @State private var askingToDiscard = false
    @State private var error: String?

    init(item: LibraryItem) {
        self.item = item
        _draft = State(initialValue: ItemDraft(item: item))
    }

    private var hasChanges: Bool { draft != ItemDraft(item: item) }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    field("Title", $draft.title)
                    if item.library == .music { field("Artist", $draft.artist) }
                    if item.library == .game {
                        field("Platform", $draft.platform)
                    } else {
                        FormatField(format: $draft.platform, library: item.library)
                    }
                    EditionFields(edition: $draft.edition, versions: $versions, gameId: item.igdbGameId, platformId: item.igdbPlatformId, library: item.library)
                    RegionPicker(region: $draft.region)
                    if item.library == .game {
                        Picker("Completeness", selection: $draft.completeness) {
                            Text("Unknown").tag("unknown")
                            Text("Loose").tag("loose")
                            Text("CIB").tag("cib")
                            Text("New / sealed").tag("new")
                        }
                    }
                    if item.library == .music {
                        field("Released", $draft.released)
                        field("Label", $draft.label)
                        field("Catalog number", $draft.catalogNumber)
                    }
                    if item.library == .movie {
                        field("Released", $draft.released)
                        field("Director", $draft.director)
                        DiscRegionPicker(region: $draft.discRegion)
                    }
                    field("Barcode", $draft.barcode)
                        .keyboardType(.numberPad)
                }
                Section {
                    field("My price", $draft.price)
                        .keyboardType(.decimalPad)
                } footer: {
                    if !draft.priceIsValid {
                        Text("Enter an amount like 24.99.").foregroundStyle(.red)
                    } else if item.library == .game {
                        Text("Leave it blank to use the market price.")
                    }
                }
                Section("Notes") {
                    TextField("Notes", text: $draft.notes, axis: .vertical)
                        .lineLimit(3...6)
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
            }
            .navigationTitle("Edit \(item.library.item)")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        if hasChanges { askingToDiscard = true } else { dismiss() }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .disabled(!hasChanges || !draft.canSave)
                }
            }
            .interactiveDismissDisabled(hasChanges)
            .alert("Discard your changes?", isPresented: $askingToDiscard) {
                Button("Discard", role: .destructive) { dismiss() }
                Button("Keep editing", role: .cancel) {}
            }
        }
    }

    private func field(_ label: String, _ text: Binding<String>) -> some View {
        LabeledContent(label) {
            TextField(label, text: text, prompt: Text(""))
                .multilineTextAlignment(.trailing)
        }
    }

    private func save() {
        // A sync may have changed the item since the form opened.
        guard let current = store.items.first(where: { $0.id == item.id && ($0.deletedAt ?? "").isEmpty }) else {
            error = "This \(item.library.item) was deleted on another device."
            return
        }
        do {
            try store.upsert(draft.applied(to: current, versions: versions))
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}
