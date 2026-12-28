import UIKit
import XCTest
@testable import GameDB

final class ArtworkTests: XCTestCase {
    func testDecodesChoices() throws {
        let json = #"{"options":[{"id":"launchbox:a.jpg","source":"launchbox","title":"Bloodborne","region":"Europe","preview_url":"https://x/a.jpg"},{"id":"launchbox:b.jpg","source":"launchbox","title":"Bloodborne","region":"","preview_url":"https://x/b.jpg"},{"id":"igdb:co1","source":"igdb","title":"Bloodborne","region":"","preview_url":"https://x/c.jpg"}],"chosen":true,"building":false}"#
        let choices = try JSONDecoder().decode(ArtworkChoices.self, from: Data(json.utf8))
        XCTAssertEqual(choices.options.map(\.caption), ["Europe", "Region not listed", "IGDB poster"])
        XCTAssertTrue(choices.chosen)
    }

    func testShrinksPhotos() throws {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let photo = UIGraphicsImageRenderer(size: CGSize(width: 3000, height: 4000), format: format).pngData { context in
            UIColor.red.setFill()
            context.fill(CGRect(x: 0, y: 0, width: 3000, height: 4000))
        }
        let small = try XCTUnwrap(ArtworkPickerView.shrink(photo).flatMap(UIImage.init(data:)))
        XCTAssertEqual(small.size, CGSize(width: 1200, height: 1600))
        XCTAssertNil(ArtworkPickerView.shrink(Data("no".utf8)))
    }
}
