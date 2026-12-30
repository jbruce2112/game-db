import XCTest
@testable import GameDB

// Xcode's DeveloperToolsSupport also has a LibraryItem.
private typealias LibraryItem = GameDB.LibraryItem

final class ShelfStatsTests: XCTestCase {
    func testCountsLiveItemsByPlatformRegionAndCompleteness() {
        var us = LibraryItem.newLocal(title: "Sunshine", platform: "GameCube", region: "us", completeness: "cib", notes: "")
        us.coverId = "abc"
        us.barcode = "123"
        let jp = LibraryItem.newLocal(title: "Pikmin", platform: "GameCube", region: "jp", completeness: "loose", notes: "")
        var gone = LibraryItem.newLocal(title: "Deleted", platform: "N64", region: "us", completeness: "new", notes: "")
        gone.deletedAt = LibraryItem.now()
        let ps = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: nil, completeness: "unknown", notes: "")

        let stats = ShelfStats(items: [us, jp, gone, ps])
        XCTAssertEqual(stats.total, 3)
        XCTAssertEqual(stats.withCover, 1)
        XCTAssertEqual(stats.withBarcode, 1)
        XCTAssertEqual(stats.platforms, [
            ShelfRow(name: "GameCube", count: 2),
            ShelfRow(name: "PlayStation 2", count: 1),
        ])
        XCTAssertEqual(stats.regions.map(\.name), ["USA", "Japan", "Unset"])
        XCTAssertEqual(stats.regions.map(\.code), ["us", "jp", ""])
        XCTAssertEqual(stats.completeness.map(\.name), ["CIB", "Loose", "Unknown"])
        XCTAssertEqual(ShelfStats.percent(1, of: 3), "33%")
    }

    func testRegionFromBarcode() {
        for (code, region) in [
            "711719501251": "us", "0711719501251": "us", "4948872414999": "jp", "5030930121234": "eu",
            "9312590121234": "au", "3307215121234": "eu", "8809123456789": nil, "12345678": nil, "": nil,
        ] as [String: String?] {
            let item = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: nil, completeness: "cib", notes: "", barcode: code)
            XCTAssertEqual(item.barcodeRegion, region, code)
        }
    }

    func testFillingRegionsLeavesSetOnesAlone() {
        let blank = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: nil, completeness: "cib", notes: "")
        let set = LibraryItem.newLocal(title: "Okami", platform: "PlayStation 2", region: "other", completeness: "cib", notes: "")
        var gone = blank
        gone.id = "gone"
        gone.deletedAt = LibraryItem.now()
        var other = blank
        other.id = "other"
        let changed = LibraryStore.fillingRegions([blank.id: "eu", set.id: "us", "gone": "us", "other": ""], in: [blank, set, gone, other])
        XCTAssertEqual(changed.map(\.id), [blank.id])
        XCTAssertEqual(changed.first?.region, "eu")
        XCTAssertEqual(changed.first?.dirty, true)
        XCTAssertNotEqual(changed.first?.updatedAt, blank.updatedAt)
    }

    func testSameCopy() {
        func copy(_ title: String, _ platform: String, region: String? = "us", edition: String = "", barcode: String? = nil) -> LibraryItem {
            LibraryItem.newLocal(title: title, platform: platform, region: region, completeness: "cib", notes: "", barcode: barcode, edition: edition)
        }
        let mine = copy("Yooka-Replaylee", "PlayStation 5", barcode: "812303012345")
        XCTAssertTrue(copy("Yooka Replaylee", "Playstation 5").isSameCopy(as: mine))
        XCTAssertTrue(copy("Yooka-Replaylee", "PlayStation 5", region: nil).isSameCopy(as: mine))
        XCTAssertTrue(copy("Something else", "PS5", barcode: "0812303012345").isSameCopy(as: mine))
        XCTAssertFalse(copy("Yooka-Replaylee", "PlayStation 5", region: "eu").isSameCopy(as: mine))
        XCTAssertFalse(copy("Yooka-Replaylee", "PlayStation 5", edition: "Steelbook").isSameCopy(as: mine))
        XCTAssertFalse(copy("Yooka-Replaylee", "Nintendo Switch 2").isSameCopy(as: mine))
    }

    func testEmptyLibrary() {
        XCTAssertEqual(ShelfStats(items: []), .empty)
        XCTAssertEqual(ShelfStats.percent(0, of: 0), "0%")
    }

    func testAskingPriceTotalsMedianAndTopCopies() {
        let mario = LibraryItem.newLocal(title: "Mario 64", platform: "Nintendo 64", region: "us", completeness: "cib", notes: "")
        let kart = LibraryItem.newLocal(title: "Mario Kart 64", platform: "Nintendo 64", region: "us", completeness: "loose", notes: "")
        let ico = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: "us", completeness: "unknown", notes: "")
        let unpriced = LibraryItem.newLocal(title: "Homebrew", platform: "PlayStation 2", region: "us", completeness: "cib", notes: "")
        var gone = LibraryItem.newLocal(title: "Deleted", platform: "N64", region: "us", completeness: "cib", notes: "")
        gone.deletedAt = LibraryItem.now()

        let quotes: [String: PriceQuote] = [
            mario.id: quote(cib: 12_000, loose: 8_000),
            kart.id: quote(cib: 9_000, loose: 4_000),
            ico.id: quote(cib: 6_000, loose: 3_000),
            gone.id: quote(cib: 99_000, loose: 50_000),
        ]
        let stats = ShelfStats(items: [mario, kart, ico, unpriced, gone], quotes: quotes)
        XCTAssertEqual(stats.priced, 3)
        XCTAssertEqual(stats.shelfCents, 12_000 + 4_000 + 6_000)
        XCTAssertEqual(stats.medianCents, 6_000)
        XCTAssertEqual(stats.valueByPlatform.map(\.name), ["Nintendo 64", "PlayStation 2"])
        XCTAssertEqual(stats.valueByPlatform.map(\.cents), [16_000, 6_000])
        XCTAssertEqual(stats.mostExpensive.map(\.title), ["Mario 64", "Ico", "Mario Kart 64"])
        XCTAssertEqual(ShelfStats.median([1, 2, 3, 4]), 3)
    }

    func testCountsByYearFillsGapsAndFiltersPlatform() {
        var botw = LibraryItem.newLocal(title: "BotW", platform: "Nintendo Switch", region: "us", completeness: "cib", notes: "")
        botw.createdAt = "2023-11-12T00:00:00Z"
        var odyssey = LibraryItem.newLocal(title: "Odyssey", platform: "Nintendo Switch", region: "us", completeness: "cib", notes: "")
        odyssey.createdAt = "2023-11-12T00:00:00Z"
        var ico = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: "us", completeness: "cib", notes: "")
        ico.createdAt = "2025-07-06T00:00:00Z"
        var gone = LibraryItem.newLocal(title: "Deleted", platform: "Nintendo Switch", region: "us", completeness: "cib", notes: "")
        gone.createdAt = "2024-01-01T00:00:00Z"
        gone.deletedAt = LibraryItem.now()

        let stats = ShelfStats(items: [botw, odyssey, ico, gone])
        XCTAssertEqual(stats.countsByYear(), [
            ShelfYearRow(year: 2023, count: 2),
            ShelfYearRow(year: 2024, count: 0),
            ShelfYearRow(year: 2025, count: 1),
        ])
        XCTAssertEqual(stats.countsByYear(platform: "Nintendo Switch"), [
            ShelfYearRow(year: 2023, count: 2),
        ])
        XCTAssertEqual(stats.cumulativeByYear(), [
            ShelfYearRow(year: 2023, count: 2),
            ShelfYearRow(year: 2024, count: 2),
            ShelfYearRow(year: 2025, count: 3),
        ])
        XCTAssertEqual(stats.cumulativeByYear(platform: "Nintendo Switch"), [
            ShelfYearRow(year: 2023, count: 2),
        ])
        XCTAssertEqual(ShelfStats.year(from: "2023-11-12T00:00:00Z"), 2023)
    }

    func testManualPriceWinsAndConditionsAreNotSubstituted() {
        var mine = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: "us", completeness: "cib", notes: "")
        let sealed = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: "us", completeness: "new", notes: "")
        let market = quote(cib: 6_000, loose: 3_000)
        XCTAssertEqual(mine.priceCents(quote: market), 6_000)
        XCTAssertNil(sealed.priceCents(quote: market))
        mine.manualPriceCents = 4_250
        XCTAssertEqual(mine.priceCents(quote: market), 4_250)
        XCTAssertEqual(mine.priceCents(quote: nil), 4_250)
    }

    func testParsesDollarAmounts() {
        XCTAssertEqual(PriceQuote.parseUSD("24.99"), 2_499)
        XCTAssertEqual(PriceQuote.parseUSD(" $1,200 "), 120_000)
        XCTAssertEqual(PriceQuote.parseUSD(".5"), 50)
        XCTAssertEqual(PriceQuote.parseUSD("0"), 0)
        for bad in ["", ".", "abc", "1.234", "-3", "1.2.3"] {
            XCTAssertNil(PriceQuote.parseUSD(bad), bad)
        }
    }

    func testManualPriceSurvivesJSONAndCSV() throws {
        var item = LibraryItem.newLocal(title: "Ico", platform: "PlayStation 2", region: nil, completeness: "cib", notes: "")
        let cleared = String(data: try JSONEncoder().encode(item), encoding: .utf8) ?? ""
        XCTAssertTrue(cleared.contains("\"manual_price_cents\":null"), cleared)
        item.manualPriceCents = 4_205
        let decoded = try JSONDecoder().decode(LibraryItem.self, from: JSONEncoder().encode(item))
        XCTAssertEqual(decoded.manualPriceCents, 4_205)
        XCTAssertEqual(try LibraryCSV.parse(LibraryCSV.string(from: [item])).first?.manualPriceCents, 4_205)
    }

    private func quote(cib: Int, loose: Int) -> PriceQuote {
        PriceQuote(
            pcId: "ebay",
            productName: "game",
            consoleName: "",
            url: "",
            source: "ebay",
            listings: 3,
            looseCents: loose,
            cibCents: cib,
            newCents: nil
        )
    }
}
