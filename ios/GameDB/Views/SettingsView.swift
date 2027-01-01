import SwiftUI
import UniformTypeIdentifiers

struct SettingsView: View {
    @Environment(LibraryStore.self) private var store
    @State private var syncing = false
    @State private var confirmClear = false
    @State private var clearing = false

    var body: some View {
        @Bindable var store = store
        NavigationStack {
            List {
                Section {
                    NavigationLink { ServerView() } label: { server }
                    if store.isPaired {
                        Button("Sync now", systemImage: "arrow.triangle.2.circlepath") {
                            syncing = true
                            Task {
                                await store.runSync()
                                syncing = false
                            }
                        }
                        .disabled(syncing)
                    }
                } header: {
                    Text("Server")
                } footer: {
                    if let error = store.errorMessage {
                        Text(error).foregroundStyle(.red)
                    } else if store.serverURL.isEmpty {
                        Text("Your library is only on this phone until you connect one.")
                    }
                }
                Section {
                    AccentPicker(accent: $store.accent)
                    Picker("Game covers", selection: $store.coverArt) {
                        Text("IGDB posters").tag(CoverArtStyle.poster)
                        Text("Platform boxes").tag(CoverArtStyle.box)
                    }
                } header: {
                    Text("Display")
                } footer: {
                    Text(store.coverArt == .box && store.online && !store.boxArtConfigured
                        ? "Box art is turned off on the server."
                        : "Posters are IGDB storefront art. Boxes are physical fronts for each copy's region, from the LaunchBox Games Database and TheGamesDB.")
                }
                Section("Import and export") {
                    ForEach(store.libraries) { library in
                        NavigationLink { LibraryFilesView(library: library) } label: {
                            LabeledContent(library.title, value: "\(store.shelf(of: library).count)")
                        }
                    }
                }
                Section {
                    Button("Clear cached covers and prices", role: .destructive) { confirmClear = true }
                        .disabled(clearing)
                } header: {
                    Text("Storage")
                } footer: {
                    Text("Your library stays. Covers and prices download again.")
                }
            }
            .navigationTitle("Settings")
            .alert("Clear cached covers and prices?", isPresented: $confirmClear) {
                Button("Clear cache", role: .destructive) {
                    clearing = true
                    Task {
                        await store.clearCache()
                        clearing = false
                    }
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("eBay prices and downloaded covers are removed. Everything on your shelves, with its dates, notes, and your own prices and pictures, stays. Covers and prices download again afterward.")
            }
        }
    }

    private var server: some View {
        HStack(spacing: 12) {
            Image(systemName: "externaldrive.fill")
                .font(.title3)
                .foregroundStyle(.tint)
            if store.serverURL.isEmpty {
                Text("Connect to a server")
            } else {
                VStack(alignment: .leading, spacing: 2) {
                    Text(store.serverURL.replacingOccurrences(of: "http://", with: "").replacingOccurrences(of: "https://", with: ""))
                        .lineLimit(1)
                    HStack(spacing: 6) {
                        Circle()
                            .fill(store.needsSignIn ? .red : syncing ? .secondary : store.online ? .green : .orange)
                            .frame(width: 8, height: 8)
                        status
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var status: Text {
        if store.needsSignIn { return Text("Sign in again") }
        if syncing { return Text("Syncing…") }
        let state = Text(store.online ? "Connected" : "Not reachable")
        guard let last = store.lastSync else { return state }
        // A time that counts by itself would tick every second.
        let ago = Date().timeIntervalSince(last) < 60 ? "just now" : last.formatted(.relative(presentation: .named))
        return Text("\(state) · synced \(ago)")
    }
}

/// Where the server is, and signing in to it.
private struct ServerView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var url = ""
    @State private var password = ""
    @State private var connecting = false
    @State private var confirmForget = false

    var body: some View {
        Form {
            Section {
                TextField("Address", text: $url, prompt: Text(verbatim: "http://192.168.1.10:8080"))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                SecureField("Password", text: $password)
                Button(connecting ? "Connecting…" : "Connect") {
                    connecting = true
                    Task {
                        await store.pair(urlString: url.trimmingCharacters(in: .whitespaces), password: password)
                        connecting = false
                        if store.errorMessage == nil, store.isPaired { dismiss() }
                    }
                }
                .disabled(url.isEmpty || password.isEmpty || connecting)
            } footer: {
                if let error = store.errorMessage {
                    Text(error).foregroundStyle(.red)
                }
            }
            if store.isPaired {
                Section("Status") {
                    LabeledContent("Reachable", value: store.online ? "Yes" : "No")
                    LabeledContent("IGDB", value: store.igdbConfigured ? "Configured" : "No")
                    LabeledContent("Prices", value: store.pricechartingConfigured ? "Configured" : "No")
                    if let last = store.lastSync {
                        LabeledContent("Last sync", value: last.formatted())
                    }
                }
            }
            if !store.serverURL.isEmpty {
                Section {
                    Button("Forget server", role: .destructive) { confirmForget = true }
                }
            }
        }
        .navigationTitle("Server")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { url = store.serverURL }
        .alert("Forget this server?", isPresented: $confirmForget) {
            Button("Forget server", role: .destructive) {
                store.forgetServer()
                store.errorMessage = nil
                url = ""
                password = ""
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Your library stays on this phone. Syncing stops until you connect again.")
        }
    }
}

/// One library as a CSV file, in and out.
private struct LibraryFilesView: View {
    @Environment(LibraryStore.self) private var store
    var library: MediaLibrary
    @State private var export: CSVShare?
    @State private var showImporter = false
    @State private var confirmImport = false
    @State private var pendingCSV: Data?
    @State private var importing = false
    @State private var imported = false

    var body: some View {
        let count = store.shelf(of: library).count
        List {
            Section {
                Button("Export CSV", systemImage: "square.and.arrow.up") {
                    do {
                        export = CSVShare(url: try LibraryCSV.fileURL(from: store.shelf(of: library), library: library))
                    } catch {
                        store.errorMessage = error.localizedDescription
                    }
                }
                .disabled(count == 0)
            } footer: {
                Text("\(count) \(count == 1 ? library.item : library.items)")
            }
            Section {
                Button(importing ? "Importing…" : "Import CSV", systemImage: "square.and.arrow.down") { showImporter = true }
                    .disabled(importing)
            } footer: {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Replaces all your \(library.items), also on a connected server. Your other libraries stay as they are.")
                    if let error = store.errorMessage {
                        Text(error).foregroundStyle(.red)
                    } else if imported {
                        Text("Imported.").foregroundStyle(.green)
                    }
                }
            }
        }
        .navigationTitle(library.title)
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $export) { ShareSheet(items: [$0.url]) }
        .fileImporter(
            isPresented: $showImporter,
            allowedContentTypes: [.commaSeparatedText, .plainText]
        ) { result in
            switch result {
            case .success(let file):
                guard file.startAccessingSecurityScopedResource() else {
                    store.errorMessage = "Could not read file"
                    return
                }
                defer { file.stopAccessingSecurityScopedResource() }
                do {
                    pendingCSV = try Data(contentsOf: file)
                    confirmImport = true
                } catch {
                    store.errorMessage = error.localizedDescription
                }
            case .failure(let error):
                store.errorMessage = error.localizedDescription
            }
        }
        .alert("Replace all your \(library.items) with this CSV?", isPresented: $confirmImport, presenting: pendingCSV) { data in
            Button("Replace \(library.items)", role: .destructive) {
                importing = true
                imported = false
                Task {
                    await store.importCSV(data, into: library)
                    importing = false
                    imported = store.errorMessage == nil
                }
            }
            Button("Cancel", role: .cancel) {}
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
