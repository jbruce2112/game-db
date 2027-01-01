import XCTest
@testable import GameDB

// Xcode's DeveloperToolsSupport also has a LibraryItem.
private typealias LibraryItem = GameDB.LibraryItem

final class LayoutTests: XCTestCase {
    private func album() -> LibraryItem {
        var item = LibraryItem.newLocal(title: "Rumours", platform: "Vinyl", region: "us", completeness: "unknown", notes: "", library: .music)
        item.details = #"{"artist":"Fleetwood Mac","artist_sort":"Fleetwood Mac","discs":[{"tracks":[{"number":"A1","title":"Second Hand News"}]}],"label":"Warner"}"#
        return item
    }

    func testAnUntouchedDraftChangesNothing() {
        var item = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: nil, completeness: "cib", notes: "Gift", barcode: "711719712920", edition: "Greatest Hits")
        item.manualPriceCents = 2405
        for item in [item, album()] {
            let draft = ItemDraft(item: item)
            XCTAssertEqual(draft, ItemDraft(item: item))
            XCTAssertTrue(draft.canSave)
            var saved = draft.applied(to: item)
            XCTAssertTrue(saved.dirty)
            saved.updatedAt = item.updatedAt
            XCTAssertEqual(saved, item)
        }
    }

    func testDraftKeepsTracksAndDropsTheOldSortName() {
        let item = album()
        var draft = ItemDraft(item: item)
        draft.artist = " Various "
        draft.label = ""
        XCTAssertNotEqual(draft, ItemDraft(item: item))
        let saved = AlbumDetails(json: draft.applied(to: item).details)
        XCTAssertEqual(saved.artist, "Various")
        XCTAssertNil(saved.artistSort)
        XCTAssertNil(saved.label)
        XCTAssertEqual(saved.discs?.first?.tracks.first?.title, "Second Hand News")
    }

    func testDraftNeedsATitleAPlatformAndAValidPrice() {
        let item = album()
        for change: (inout ItemDraft) -> Void in [{ $0.title = " " }, { $0.platform = "" }, { $0.price = "ten" }] {
            var draft = ItemDraft(item: item)
            change(&draft)
            XCTAssertFalse(draft.canSave)
        }
    }

    func testAddButtonsSayWhatIsMissing() {
        XCTAssertEqual(StillNeeded.note(["title": false, "platform": true, "completeness": false]), "Still needed: title, completeness")
        XCTAssertNil(StillNeeded.note(["title": true, "format": true]))
    }

    func testPlatformsThatShareAShortNameKeepTheirOwn() {
        let labels = PlatformName.labels(for: ["PlayStation 2", "GameCube", "Nintendo GameCube", "Intellivision"])
        XCTAssertEqual(labels, [
            "PlayStation 2": "PS2", "GameCube": "GameCube", "Nintendo GameCube": "Nintendo GameCube", "Intellivision": "Intellivision",
        ])
    }

    func testYearLabelsFitAndEndWithTheLastYear() {
        XCTAssertEqual(ShelfStats.axisYears(Array(2014...2026)), Array(2014...2026))
        let long = ShelfStats.axisYears(Array(1996...2026))
        XCTAssertLessThanOrEqual(long.count, 13)
        XCTAssertEqual(long.last, 2026)
    }

    @MainActor
    func testSearchCoversEveryLibraryStartingWithTheOneOnScreen() {
        let store = LibraryStore()
        let before = store.library
        defer { store.library = before }
        var gone = LibraryItem.newLocal(title: "News Tower", platform: "PC", region: nil, completeness: "unknown", notes: "")
        gone.deletedAt = LibraryItem.now()
        let game = LibraryItem.newLocal(title: "Breaking News", platform: "PC", region: nil, completeness: "unknown", notes: "")
        store.items = [game, gone, album()]
        store.library = .music
        XCTAssertEqual(store.search("news").map(\.library), [.music, .game])
        XCTAssertEqual(store.search("news").map(\.items.count), [1, 1])
        XCTAssertTrue(store.search("  ").isEmpty)
    }
}
