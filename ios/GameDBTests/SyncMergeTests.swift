import GRDB
import XCTest
@testable import GameDB

// Xcode's DeveloperToolsSupport also has a LibraryItem.
private typealias LibraryItem = GameDB.LibraryItem

final class SyncMergeTests: XCTestCase {
    private var db: DatabaseQueue!

    override func setUpWithError() throws {
        db = try DatabaseQueue()
        try AppDatabase.migrator.migrate(db)
    }

    private func game(_ id: String, at updated: String = "2026-01-02T00:00:00Z", dirty: Bool = false, deleted: Bool = false) -> LibraryItem {
        var it = LibraryItem.newLocal(title: id, platform: "PlayStation 2", region: nil, completeness: "cib", notes: "")
        it.id = id
        it.updatedAt = updated
        it.dirty = dirty
        it.deletedAt = deleted ? updated : nil
        return it
    }

    private func merge(
        local: [LibraryItem], changes: [LibraryItem] = [], snapshot: [LibraryItem]?, sent: [LibraryItem] = []
    ) throws -> (needsPush: Bool, items: [String: LibraryItem]) {
        try db.write { db in
            for it in local { try it.save(db) }
            let push = try SyncService.apply(SyncResponse(cursor: 9, changes: changes), snapshot: snapshot, sent: sent, to: db)
            let rows = try LibraryItem.fetchAll(db)
            return (push, Dictionary(uniqueKeysWithValues: rows.map { ($0.id, $0) }))
        }
    }

    func testBoxArtFollowsTheServer() throws {
        var mine = game("a")
        mine.coverId = "poster"
        mine.boxCoverId = "old"
        XCTAssertNil(try merge(local: [mine], snapshot: [game("a")]).items["a"]?.boxCoverId)
        XCTAssertEqual(try merge(local: [mine], snapshot: [game("a")]).items["a"]?.coverId, "poster")
    }

    func testGamesUnknownToTheServerAreUploadedNotDeleted() throws {
        for snapshot in [[], [game("other")]] {
            let r = try merge(local: [game("mine")], snapshot: snapshot)
            XCTAssertTrue(r.needsPush)
            XCTAssertNil(r.items["mine"]?.deletedAt)
            XCTAssertEqual(r.items["mine"]?.dirty, true)
        }
    }

    func testServerDeletionsStillApply() throws {
        let r = try merge(local: [game("a")], changes: [game("a", at: "2026-01-03T00:00:00Z", deleted: true)], snapshot: [])
        XCTAssertFalse(r.needsPush)
        XCTAssertNotNil(r.items["a"]?.deletedAt)
    }

    func testFailedSnapshotChangesNothing() throws {
        let r = try merge(local: [game("a")], snapshot: nil)
        XCTAssertFalse(r.needsPush)
        XCTAssertEqual(r.items["a"]?.dirty, false)
    }

    func testRestoredBackupDoesNotUndoNewerLocalRows() throws {
        let r = try merge(
            local: [game("deleted", deleted: true), game("edited")],
            snapshot: [game("deleted", at: "2026-01-01T00:00:00Z"), game("edited", at: "2026-01-01T00:00:00Z")]
        )
        XCTAssertTrue(r.needsPush)
        XCTAssertNotNil(r.items["deleted"]?.deletedAt)
        XCTAssertEqual(r.items["edited"]?.updatedAt, "2026-01-02T00:00:00Z")
    }

    func testEditDuringSyncIsKept() throws {
        let sent = game("a", dirty: true)
        var edited = sent.touching()
        edited.notes = "typed while syncing"
        let r = try merge(local: [edited], changes: [sent], snapshot: [sent], sent: [sent])
        XCTAssertEqual(r.items["a"]?.notes, "typed while syncing")
        XCTAssertEqual(r.items["a"]?.dirty, true)
    }

    func testSentRowIsMarkedClean() throws {
        let sent = game("a", dirty: true)
        let r = try merge(local: [sent], changes: [sent], snapshot: [sent], sent: [sent])
        XCTAssertFalse(r.needsPush)
        XCTAssertEqual(r.items["a"]?.dirty, false)
    }

    func testEditionIsStoredAndAlwaysSent() throws {
        var it = game("a")
        it.edition = "Steelbook"
        let r = try merge(local: [], changes: [it], snapshot: [it])
        XCTAssertEqual(r.items["a"]?.edition, "Steelbook")
        // The server reads a missing key as "too old to know", not as cleared.
        let json = try JSONSerialization.jsonObject(with: JSONEncoder().encode(game("b"))) as? [String: Any]
        XCTAssertTrue(json?["edition"] is NSNull)
    }

    func testEditionPicksItsOwnIGDBEntry() throws {
        let raw = """
        {"title":"Bloodborne","selected":"","owned":[],"versions":[
          {"igdb_id":7334,"edition":"","cover_url":null},{"igdb_id":2,"edition":"Game of the Year Edition","cover_url":"https://x/y.jpg"}]}
        """
        let v = try JSONDecoder().decode(GameVersions.self, from: Data(raw.utf8))
        XCTAssertEqual(v.igdbId(for: "game of the year edition"), 2)
        XCTAssertEqual(v.igdbId(for: "Standard"), 7334)
        XCTAssertEqual(v.igdbId(for: "Gold foil case"), 7334)
    }

    func testUpgradeKeepsGamesAndTheSyncPosition() throws {
        let old = try DatabaseQueue()
        try AppDatabase.migrator.migrate(old, upTo: "v7-edition")
        try old.write { db in
            try db.execute(sql: """
                INSERT INTO library_items (id, title, platform, completeness, notes, created_at, updated_at, sync_seq, dirty)
                VALUES ('a', 'Okami', 'PlayStation 2', 'cib', 'mine', '2026-01-02T00:00:00Z', '2026-01-02T00:00:00Z', 4, 1);
                INSERT INTO meta (key, value) VALUES ('sync_cursor', '7');
                """)
        }
        try AppDatabase.migrator.migrate(old)
        try old.read { db in
            let item = try XCTUnwrap(LibraryItem.fetchOne(db, key: "a"))
            XCTAssertEqual(item.kind, "game")
            XCTAssertEqual(item.notes, "mine")
            XCTAssertTrue(item.dirty)
            XCTAssertEqual(try SyncService.cursor(db), 7)
        }
    }

    func testKnowingMoreLibrariesStartsSyncOver() throws {
        _ = try merge(local: [], snapshot: [])
        try db.read { db in
            XCTAssertEqual(try SyncService.cursor(db), 9)
            XCTAssertEqual(try SyncService.cursor(db, kinds: ["game", "music"]), 0)
        }
    }

    func testImportingGamesLeavesOtherLibraries() throws {
        var album = game("album")
        album.kind = "music"
        try db.write { db in
            try game("a").save(db)
            try album.save(db)
            try LibraryItem.deleteGames(db)
            XCTAssertEqual(try LibraryItem.fetchAll(db).map(\.id), ["album"])
        }
    }

    func testTouchingAlwaysMovesForward() {
        let first = game("a").touching()
        XCTAssertGreaterThan(first.touching().updatedAt, first.updatedAt)
    }
}
