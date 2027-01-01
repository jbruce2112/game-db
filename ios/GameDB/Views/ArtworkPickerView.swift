import PhotosUI
import SwiftUI

/// Lets a person pick the right box for a copy, or use a photo of it.
struct ArtworkPickerView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    var item: LibraryItem

    @State private var query = ""
    @State private var choices: ArtworkChoices?
    @State private var photo: PhotosPickerItem?
    @State private var saving = false
    @State private var message: String?

    private let columns = [GridItem(.adaptive(minimum: 100), spacing: 12, alignment: .bottom)]

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    PhotosPicker(selection: $photo, matching: .images) {
                        Label("Use a photo", systemImage: "photo.on.rectangle")
                    }
                    if choices?.chosen == true {
                        Button(item.library == .game || item.catalogId != nil ? "Use automatic art" : "Remove the picture") {
                            save { try await store.resetArtwork(for: item) }
                        }
                    }
                    if let message {
                        Text(message).foregroundStyle(.red)
                    }
                    if let choices {
                        if choices.building {
                            Text("The server is downloading the box art list for the first time. Try again in a few minutes.")
                                .foregroundStyle(.secondary)
                        } else if choices.options.isEmpty, item.library == .game {
                            Text("Nothing found for this title on \(item.platform). Try a shorter title, or use a photo.")
                                .foregroundStyle(.secondary)
                        }
                        LazyVGrid(columns: columns, spacing: 16) {
                            ForEach(choices.options) { tile($0) }
                        }
                    } else if message == nil {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                }
                .padding()
                .disabled(saving)
            }
            .overlay { if saving { ProgressView().controlSize(.large) } }
            .modifier(ArtworkSearch(enabled: item.library == .game, query: $query, prompt: item.title) {
                Task { await load() }
            })
            .navigationTitle(item.library == .game ? "Change artwork" : "Change picture")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
            .task { await load() }
            .onChange(of: photo) { _, picked in
                guard let picked else { return }
                photo = nil
                save {
                    guard let data = try await picked.loadTransferable(type: Data.self),
                          let jpeg = await Task.detached(operation: { Self.shrink(data) }).value
                    else { throw APIError.server("Could not read that photo.") }
                    try await store.uploadArtwork(jpeg, for: item)
                }
            }
        }
    }

    private func tile(_ option: ArtworkChoices.Option) -> some View {
        Button {
            save { try await store.chooseArtwork(option.id, for: item) }
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                AsyncImage(url: URL(string: option.previewUrl)) { phase in
                    if let image = phase.image {
                        image.resizable().scaledToFit()
                    } else {
                        Color(white: 0.12).aspectRatio(3 / 4, contentMode: .fit)
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: 6))
                Text(option.title).font(.caption).lineLimit(1)
                Text(option.caption).font(.caption2).foregroundStyle(.secondary)
            }
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(option.title), \(option.caption)")
        .accessibilityAddTraits(.isButton)
    }

    private func load() async {
        message = nil
        choices = nil
        do {
            choices = try await store.api.artwork(id: item.id, query: query.trimmingCharacters(in: .whitespaces))
        } catch is CancellationError {
        } catch {
            message = error.localizedDescription
        }
    }

    private func save(_ change: @escaping () async throws -> Void) {
        saving = true
        message = nil
        Task {
            defer { saving = false }
            do {
                try await change()
                dismiss()
            } catch {
                message = error.localizedDescription
            }
        }
    }

    /// Redraws a photo upright and small, as a JPEG the server can read.
    nonisolated static func shrink(_ data: Data) -> Data? {
        guard let image = UIImage(data: data), image.size.width > 0, image.size.height > 0 else { return nil }
        let scale = min(1, 1600 / max(image.size.width, image.size.height))
        let size = CGSize(width: (image.size.width * scale).rounded(), height: (image.size.height * scale).rounded())
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        format.opaque = true
        return UIGraphicsImageRenderer(size: size, format: format).jpegData(withCompressionQuality: 0.9) { context in
            UIColor.white.setFill()
            context.fill(CGRect(origin: .zero, size: size))
            image.draw(in: CGRect(origin: .zero, size: size))
        }
    }
}

/// The search field, only for games: there is nothing to search for the others.
private struct ArtworkSearch: ViewModifier {
    var enabled: Bool
    @Binding var query: String
    var prompt: String
    var submit: () -> Void

    func body(content: Content) -> some View {
        if enabled {
            content
                .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: prompt)
                .onSubmit(of: .search, submit)
        } else {
            content
        }
    }
}
