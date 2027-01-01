import XCTest
@testable import GameDB

// Xcode's DeveloperToolsSupport also has a LibraryItem.
private typealias LibraryItem = GameDB.LibraryItem

final class MovieTests: XCTestCase {
    private func movie(_ title: String, id: String? = nil, format: String = "Blu-ray") -> LibraryItem {
        var item = LibraryItem.newLocal(title: title, platform: format, region: "us", completeness: "unknown", notes: "", library: .movie)
        item.catalog = id == nil ? nil : "tmdb"
        item.catalogId = id
        return item
    }

    private func decode<T: Decodable>(_ json: String, as type: T.Type = T.self) throws -> T {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return try decoder.decode(T.self, from: Data(json.utf8))
    }

    private func film(_ id: String, _ title: String, kind: String = "movie") -> MovieMatch {
        MovieMatch(id: id, kind: kind, title: title, released: "1999-03-31", overview: "", posterUrl: "")
    }

    func testSearchReply() throws {
        let found: MovieSearch = try decode("""
        {"barcode":"883929123456","product_title":"The Matrix (Blu-ray)","title":"The Matrix","format":"Blu-ray","edition":"","region":"us",
         "seasons":[],"all_seasons":false,"owned":[],
         "matches":[{"id":"movie/603","kind":"movie","title":"The Matrix","released":"1999-03-31","overview":"A hacker.","poster_url":"https://x/p"}]}
        """)
        XCTAssertNil(found.lookupError)
        XCTAssertEqual(found.matches.first?.year, "1999")
        XCTAssertEqual(found.matches.first?.posterUrl, "https://x/p")
    }

    func testBarcodesAreNotTitles() {
        for text in ["883929123456", "0 85391 16352 1"] { XCTAssertTrue(MovieSearch.isCode(text), text) }
        for text in ["1917", "300", "Se7en", "2001: A Space"] { XCTAssertFalse(MovieSearch.isCode(text), text) }
    }

    func testYearOfATypedDate() {
        for text in ["1999", " 1999-03-31"] { XCTAssertEqual(MovieSearch.year(in: text), "1999", text) }
        for text in ["", "199", "19995", "March 1999"] { XCTAssertEqual(MovieSearch.year(in: text), "", text) }
    }

    func testABoxOfFilms() {
        var box = MovieBox(film: film("movie/603", "The Matrix"))
        box.put(film("movie/604", "The Matrix Reloaded"))
        box.put(film("movie/603", "The Matrix"))
        XCTAssertEqual(box.catalogId, "movie/603,604")
        XCTAssertEqual(box.suggestedTitle, "The Matrix / The Matrix Reloaded")
        box.picked.remove(603)
        XCTAssertEqual(box.catalogId, "movie/604")
    }

    func testSetsAndSeasons() throws {
        let set: MovieParts = try decode(#"{"prefix":"movie/","title":"The Matrix Collection","parts":[{"number":603,"title":"The Matrix","released":""},{"number":604,"title":"Reloaded","released":""}]}"#)
        let films = MovieBox(set, kind: "set", seasons: [], allSeasons: false)
        XCTAssertEqual(films.catalogId, "movie/603,604")
        XCTAssertEqual(films.suggestedTitle, "The Matrix Collection")

        let show: MovieParts = try decode("""
        {"prefix":"tv/1396/","title":"Breaking Bad","parts":[{"number":0,"title":"Specials","released":""},
          {"number":1,"title":"Season 1","released":"2008-01-20","episodes":7},{"number":2,"title":"Season 2","released":""},{"number":3,"title":"Season 3","released":""}]}
        """)
        func box(_ seasons: [Int], all: Bool = false) -> MovieBox { MovieBox(show, kind: "tv", seasons: seasons, allSeasons: all) }
        XCTAssertEqual(box([1]).catalogId, "tv/1396/1")
        XCTAssertEqual(box([1]).suggestedTitle, "Breaking Bad: Season 1")
        XCTAssertEqual(box([2, 1]).suggestedTitle, "Breaking Bad: Seasons 1–2")
        XCTAssertEqual(box([1, 3]).suggestedTitle, "Breaking Bad: Seasons 1, 3")
        XCTAssertEqual(box([], all: true).catalogId, "tv/1396/1,2,3")
        XCTAssertEqual(box([], all: true).suggestedTitle, "Breaking Bad: The Complete Series")
        XCTAssertTrue(box([]).picked.isEmpty)
    }

    func testWhatIsOwned() {
        let trilogy = movie("The Matrix Trilogy", id: "movie/603,604,605")
        XCTAssertTrue(film("movie/604", "").isIn(trilogy))
        XCTAssertFalse(film("movie/60", "").isIn(trilogy))
        XCTAssertTrue(film("tv/1396", "", kind: "tv").isIn(movie("Breaking Bad", id: "tv/1396/1")))
        XCTAssertFalse(film("tv/139", "", kind: "tv").isIn(movie("Breaking Bad", id: "tv/1396/1")))
    }

    func testRemakesAndFormatsAreDifferentCopies() {
        XCTAssertFalse(movie("The Thing", id: "movie/1091").isSameCopy(as: movie("The Thing", id: "movie/60935")))
        XCTAssertTrue(movie("The Thing", id: "movie/1091").isSameCopy(as: movie("Carpenter's The Thing", id: "movie/1091")))
        XCTAssertFalse(movie("The Thing", id: "movie/1091").isSameCopy(as: movie("The Thing", id: "movie/1091", format: "DVD")))
        XCTAssertTrue(movie("The Thing", id: "movie/1091").isSameCopy(as: movie("The Thing")))
    }

    func testEditingKeepsTheFilms() {
        var item = movie("The Matrix", id: "movie/603")
        item.details = #"{"films":[{"id":603,"title":"The Matrix","minutes":136,"director":"Lana Wachowski","released":"1999-03-31"}],"films_at":"2026-12-31T00:00:00Z"}"#
        var draft = ItemDraft(item: item)
        XCTAssertEqual(draft.director, "")
        draft.discRegion = "A"
        let details = MovieDetails(json: draft.applied(to: item).details)
        XCTAssertEqual(details.discRegion, "A")
        XCTAssertNil(details.director)
        XCTAssertEqual(details.films?.first?.summary, "1999 · Lana Wachowski · 2 h 16 min")
        XCTAssertTrue(details.searchText.contains("Wachowski"))
    }

    func testPages() {
        XCTAssertEqual(MovieDetails.page(catalogId: "movie/603,604", film: 604)?.absoluteString, "https://www.themoviedb.org/movie/604")
        XCTAssertEqual(MovieDetails.page(catalogId: "tv/1396/1,2", film: 2)?.absoluteString, "https://www.themoviedb.org/tv/1396/season/2")
    }

    func testMovieCSVRoundTrip() throws {
        var item = movie("The Matrix", id: "movie/603")
        item.setDetails(["director": "Lana Wachowski, Lilly Wachowski", "disc_region": "A"])
        let back = try XCTUnwrap(LibraryCSV.parse(LibraryCSV.string(from: [item]), library: .movie).first)
        XCTAssertEqual(back.catalogId, "movie/603")
        XCTAssertEqual(back.catalog, "tmdb")
        XCTAssertEqual(MovieDetails(json: back.details), MovieDetails(json: item.details))
    }
}
