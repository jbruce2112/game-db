import SwiftUI

/// The app's tabs. Each keeps its place while another is on screen.
struct RootView: View {
    enum Section: Hashable { case library, stats, settings, search }

    @Environment(LibraryStore.self) private var store
    @State private var section = Section.library
    @State private var libraryPath: [LibraryItem] = []

    var body: some View {
        tabs.preferredColorScheme(.dark)
            .tint(store.accent.color)
            .onChange(of: store.accent, initial: true) { _, accent in
                // Alerts and menus take their color from the window.
                for case let scene as UIWindowScene in UIApplication.shared.connectedScenes {
                    for window in scene.windows { window.tintColor = accent.uiColor }
                }
            }
    }

    @ViewBuilder
    private var tabs: some View {
        if #available(iOS 18.0, *) {
            TabView(selection: $section) {
                Tab("Library", systemImage: "square.stack.fill", value: Section.library) { library }
                Tab("Stats", systemImage: "chart.bar.fill", value: Section.stats) { stats }
                Tab("Settings", systemImage: "gearshape.fill", value: Section.settings) { SettingsView() }
                    .badge(settingsBadge)
                // Set apart, next to the other tabs, from iOS 26 on.
                Tab(value: Section.search, role: .search) { SearchView() }
            }
            .modifier(SearchOpensKeyboard())
        } else {
            TabView(selection: $section) {
                library
                    .tabItem { Label("Library", systemImage: "square.stack.fill") }
                    .tag(Section.library)
                stats
                    .tabItem { Label("Stats", systemImage: "chart.bar.fill") }
                    .tag(Section.stats)
                SettingsView()
                    .tabItem { Label("Settings", systemImage: "gearshape.fill") }
                    .badge(settingsBadge)
                    .tag(Section.settings)
                SearchView()
                    .tabItem { Label("Search", systemImage: "magnifyingglass") }
                    .tag(Section.search)
            }
        }
    }

    private var settingsBadge: Text? { store.needsSignIn ? Text("!") : nil }

    private var library: some View { LibraryView(path: $libraryPath) }

    private var stats: some View {
        StatsView { platform in
            showLibrary(platform: platform)
        } openRegion: { region in
            showLibrary(region: region)
        }
    }

    private func showLibrary(platform: String = "", region: String? = nil) {
        store.platformFilter = platform
        store.regionFilter = region
        libraryPath = []
        section = .library
    }
}

/// Opening search puts the cursor in it.
private struct SearchOpensKeyboard: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content.tabViewSearchActivation(.searchTabSelection)
        } else {
            content
        }
    }
}
