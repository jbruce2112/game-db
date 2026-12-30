import GRDB
import XCTest
@testable import GameDB

// Xcode's DeveloperToolsSupport also has a LibraryItem.
private typealias LibraryItem = GameDB.LibraryItem

final class AlbumTests: XCTestCase {
    private func album(_ title: String, artist: String, pressing: String? = nil) -> LibraryItem {
        var item = LibraryItem.newLocal(title: title, platform: "Vinyl", region: nil, completeness: "unknown", notes: "", library: .music)
        item.catalogId = pressing
        item.setDetails(["artist": artist])
        return item
    }

    /// Fields that a newer server adds have to survive an edit on the phone.
    func testEditingDetailsKeepsTheRest() throws {
        let raw = """
        {"id":"a","kind":"music","title":"Rumours","platform":"Vinyl","catalog":"musicbrainz","catalog_id":"r1",
         "created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z",
         "details":{"artist":"Fleetwood Mac","label":"WB","mood":{"happy":true,"score":1.5,"tags":["a",null]},
           "discs":[{"format":"12\\" Vinyl","tracks":[{"number":"A2","title":"Dreams","seconds":254}]}]}}
        """
        var item = try JSONDecoder().decode(LibraryItem.self, from: Data(raw.utf8))
        item.setDetails(["artist": "FM", "label": ""])

        let db = try DatabaseQueue()
        try AppDatabase.migrator.migrate(db)
        try db.write { try item.save($0) }
        let stored = try XCTUnwrap(db.read { try LibraryItem.fetchOne($0, key: "a") })
        XCTAssertEqual(stored, item)

        let sent = try JSONSerialization.jsonObject(with: JSONEncoder().encode(stored)) as? [String: Any]
        XCTAssertEqual(sent?["catalog_id"] as? String, "r1")
        let details = try XCTUnwrap(sent?["details"] as? [String: Any])
        XCTAssertEqual(details["artist"] as? String, "FM")
        XCTAssertNil(details["label"])
        XCTAssertEqual((details["mood"] as? [String: Any])?["score"] as? Double, 1.5)
        XCTAssertEqual((details["mood"] as? [String: Any])?["happy"] as? Bool, true)

        let track = try XCTUnwrap(AlbumDetails(json: stored.details).discs?.first?.tracks.first)
        XCTAssertEqual(track.title, "Dreams")
        XCTAssertEqual(track.length, "4:14")
    }

    /// The server reads a missing key as "keep yours".
    func testAGameSendsNoDetails() throws {
        let game = LibraryItem.newLocal(title: "Okami", platform: "PlayStation 2", region: nil, completeness: "cib", notes: "")
        let sent = try JSONSerialization.jsonObject(with: JSONEncoder().encode(game)) as? [String: Any]
        XCTAssertNotNil(sent)
        for key in ["catalog", "catalog_id", "details"] { XCTAssertNil(sent?[key]) }
    }

    func testPickingAPressing() throws {
        let raw = """
        {"barcode":"075992731324","owned":[],"releases":[{"id":"r1","title":"Rumours","artist":"Fleetwood Mac","artist_sort":"Fleetwood Mac",
          "date":"1977-02-04","country":"US","label":"Warner Bros. Records","catalog_number":"BSK 3010","barcode":"","format":"Vinyl",
          "media":"12\\" Vinyl","note":"","tracks":11,"edition":"","region":"us","cover_url":"https://x/1","album_cover_url":""}]}
        """
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let found = try decoder.decode(AlbumSearch.self, from: Data(raw.utf8))
        let release = try XCTUnwrap(found.releases.first)
        XCTAssertEqual(release.summary, "United States · 1977 · 12\" Vinyl · BSK 3010")
        let item = release.item(scanned: found.barcode, fallbackFormat: "CD")
        XCTAssertEqual(item.library, .music)
        XCTAssertEqual(item.platform, "Vinyl")
        XCTAssertEqual(item.barcode, "075992731324")
        XCTAssertEqual(item.catalogId, "r1")
        XCTAssertNil(item.edition)
        let album = AlbumDetails(json: item.details)
        XCTAssertEqual(album.artist, "Fleetwood Mac")
        XCTAssertEqual(album.catalogNumber, "BSK 3010")
        XCTAssertNil(album.pressing)
    }

    func testNarrowingPressings() throws {
        let raw = """
        {"id":"r1","title":"Rumours","artist":"Fleetwood Mac","artist_sort":"","date":"1977-02-04","country":"US","label":"Warner Bros. Records",
         "catalog_number":"BSK 3010","barcode":"","format":"Vinyl","media":"12\\" Vinyl","note":"textured cover","tracks":11,"edition":"","region":"us",
         "cover_url":"","album_cover_url":""}
        """
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let release = try decoder.decode(AlbumRelease.self, from: Data(raw.utf8))
        for typed in ["", " ", "bsk 3010", "BSK3010", "1977 united", "warner textured"] {
            XCTAssertTrue(release.matches(typed), typed)
        }
        XCTAssertFalse(release.matches("1977 germany"))
    }

    func testSuggestedAlbums() throws {
        let raw = #"{"albums":[{"id":"a","title":"Rumours","artist":"Fleetwood Mac","released":"1977-02-04","type":"Album","cover_url":""}]}"#
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let album = try XCTUnwrap(decoder.decode(AlbumSuggestions.self, from: Data(raw.utf8)).albums.first)
        XCTAssertEqual(album.summary, "Fleetwood Mac · 1977")
        for text in ["abb", "1984", "blink 182"] { XCTAssertTrue(SuggestedAlbum.canSuggest(text), text) }
        for text in ["", "u2", "0 75992 73132", "075992731324"] { XCTAssertFalse(SuggestedAlbum.canSuggest(text), text) }
    }

    func testPressingsAndArtistsAreDifferentCopies() {
        XCTAssertFalse(album("Greatest Hits", artist: "Queen").isSameCopy(as: album("Greatest Hits", artist: "ABBA")))
        XCTAssertTrue(album("Powerage", artist: "AC/DC").isSameCopy(as: album("Powerage", artist: "ACDC")))
        XCTAssertFalse(album("Rumours", artist: "FM", pressing: "1").isSameCopy(as: album("Rumours", artist: "FM", pressing: "2")))
        XCTAssertTrue(album("Rumours", artist: "FM", pressing: "1").isSameCopy(as: album("Rumours", artist: "FM")))
    }

    func testAlbumsSortByArtistThenYear() {
        func details(_ json: String) -> AlbumDetails { AlbumDetails(json: json) }
        let low = details(#"{"artist":"David Bowie","artist_sort":"Bowie, David","released":"2015","first_released":"1977"}"#)
        let ziggy = details(#"{"artist":"David Bowie","artist_sort":"Bowie, David","released":"1972"}"#)
        let abba = details(#"{"artist":"ABBA"}"#)
        XCTAssertEqual(ziggy.isBefore(low), true)
        XCTAssertEqual(low.isBefore(abba), false)
        XCTAssertEqual(abba.isBefore(AlbumDetails()), true)
        XCTAssertNil(low.isBefore(low))
    }

    func testAlbumCSVRoundTrip() throws {
        var item = album("Rumours", artist: "Fleetwood Mac, Inc", pressing: "r1")
        item.catalog = "musicbrainz"
        let back = try XCTUnwrap(LibraryCSV.parse(LibraryCSV.string(from: [item]), library: .music).first)
        XCTAssertEqual(back.catalogId, "r1")
        XCTAssertEqual(AlbumDetails(json: back.details).artist, "Fleetwood Mac, Inc")
    }
}
