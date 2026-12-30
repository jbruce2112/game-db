import XCTest
@testable import GameDB

final class LibraryCSVTests: XCTestCase {
    func testParsesCLZAddedDate() throws {
        let raw = """
        Platform,Title,"Release Date",Publisher,Developer,Genre,"Added Date",Barcode,Region
        "PlayStation 4","Shin Megami Tensei III Nocturne HD Remaster","May 25, 2021",Atlus,Atlus,RPG,"Aug 29, 2026",730865220366,USA
        """
        let items = try LibraryCSV.parse(raw)
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(RFC3339.addedLabel(items[0].createdAt), "Aug 29, 2026")
        XCTAssertTrue(items[0].createdAt.hasPrefix("2026-08-29"))
    }

    func testEditionRoundTrip() throws {
        let goty = LibraryItem.newLocal(title: "Bloodborne", platform: "PlayStation 4", region: "eu", completeness: "cib", notes: "", edition: " Game of the  Year Edition ")
        let standard = LibraryItem.newLocal(title: "Bloodborne", platform: "PlayStation 4", region: "us", completeness: "cib", notes: "", edition: "Standard")
        let back = try LibraryCSV.parse(LibraryCSV.string(from: [goty, standard]))
        XCTAssertEqual(back.map(\.edition), ["Game of the Year Edition", nil])
        XCTAssertEqual(back[0].versionLabel(showRegion: true), "Game of the Year Edition · EU / UK")
        XCTAssertEqual(back[0].gameKey, back[1].gameKey)
    }

    func testAlbumsCanUseAFormatColumn() throws {
        let items = try LibraryCSV.parse("title,format\nDiscovery,CD\n", library: .music)
        XCTAssertEqual(items.map(\.platform), ["CD"])
        XCTAssertEqual(items.map(\.library), [.music])
        XCTAssertEqual(try LibraryCSV.fileURL(from: items, library: .music).lastPathComponent.prefix(6), "music-")
    }

    func testAddedLabelKeepsUTCCalendarDay() {
        XCTAssertEqual(RFC3339.addedLabel("2026-08-29T00:00:00Z"), "Aug 29, 2026")
    }
}
