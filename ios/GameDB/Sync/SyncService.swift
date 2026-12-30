import Foundation
import GRDB

struct SyncResult {
    var igdbConfigured: Bool
    var pricechartingConfigured: Bool
    var boxArtConfigured: Bool
    /// The server's current library, with prices.
    var library: [LibraryItem]
}

final class SyncService {
    func sync(db: DatabaseQueue, api: APIClient) async throws -> SyncResult {
        let me = try? await api.me()
        var pass = try await syncOnce(db: db, api: api)
        if pass.needsPush {
            pass = try await syncOnce(db: db, api: api)
        }
        return SyncResult(
            igdbConfigured: me?.igdbConfigured ?? false,
            pricechartingConfigured: me?.pricechartingConfigured ?? false,
            boxArtConfigured: me?.boxArtConfigured ?? false,
            library: pass.library
        )
    }

    private func syncOnce(db: DatabaseQueue, api: APIClient) async throws -> (library: [LibraryItem], needsPush: Bool) {
        let (cursor, outgoing) = try await db.read { db in
            (try Self.cursor(db), try LibraryItem.filter(sql: "dirty = 1").fetchAll(db))
        }
        var response = try await api.sync(cursor: cursor, changes: outgoing)
        if response.cursor < cursor {
            // A new server, or one restored from a backup: pull from the start.
            response = try await api.sync(cursor: 0, changes: outgoing)
        }
        let snapshot = try? await api.libraryItems()
        let applied = response
        let needsPush = try await db.write { db in
            try Self.apply(applied, snapshot: snapshot, sent: outgoing, to: db)
        }
        return (snapshot ?? [], needsPush)
    }

    /// Where the last sync ended. It starts over once the app knows more libraries,
    /// because the server left their items out of earlier replies.
    static func cursor(_ db: Database, kinds: [String] = LibraryItem.kinds) throws -> Int64 {
        func meta(_ key: String) throws -> String? {
            try String.fetchOne(db, sql: "SELECT value FROM meta WHERE key = ?", arguments: [key])
        }
        // Versions of the app from before this was saved knew only games.
        guard try meta("sync_kinds") ?? "game" == kinds.joined(separator: ",") else { return 0 }
        return try meta("sync_cursor").flatMap(Int64.init) ?? 0
    }

    /// Merges a server reply into the local library. Returns true when the
    /// server turned out to lack something that is now marked for upload.
    static func apply(_ response: SyncResponse, snapshot: [LibraryItem]?, sent: [LibraryItem], to db: Database) throws -> Bool {
        let sentByID = Dictionary(sent.map { ($0.id, $0) }, uniquingKeysWith: { _, last in last })
        // Edited while the request was running: keep it for the next sync.
        func editedSince(_ local: LibraryItem) -> Bool {
            local.dirty && local != sentByID[local.id]
        }

        for var item in response.changes {
            if let local = try LibraryItem.fetchOne(db, key: item.id), editedSince(local) { continue }
            item.dirty = false
            try item.save(db)
        }

        var needsPush = false
        if let snapshot {
            var remoteIDs = Set<String>()
            for var item in snapshot {
                remoteIDs.insert(item.id)
                if var local = try LibraryItem.fetchOne(db, key: item.id) {
                    if local.dirty { continue }
                    if local.updatedAt > item.updatedAt {
                        // The server went back to an older copy (a restored backup).
                        local.dirty = true
                        try local.save(db)
                        needsPush = true
                        continue
                    }
                    item.coverId = item.coverId ?? local.coverId
                    // Box art is the server's to choose, so one it dropped goes away here too.
                }
                item.dirty = false
                try item.save(db)
            }
            // Deleting a game on the server always sends a tombstone. One that
            // is missing without a tombstone is unknown to this server (new,
            // or restored from a backup), so upload it. The edit time stays the
            // same, so a tombstone we haven't seen yet still wins.
            for var local in try LibraryItem.fetchAll(db)
            where !local.dirty && (local.deletedAt ?? "").isEmpty && !remoteIDs.contains(local.id) {
                local.dirty = true
                try local.save(db)
                needsPush = true
            }
        }

        for (key, value) in [("sync_cursor", String(response.cursor)), ("sync_kinds", LibraryItem.kinds.joined(separator: ","))] {
            try db.execute(
                sql: "INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                arguments: [key, value]
            )
        }
        return needsPush
    }
}
