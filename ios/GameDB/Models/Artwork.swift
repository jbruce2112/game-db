import Foundation

/// Pictures the server offers for a copy.
struct ArtworkChoices: Decodable {
    struct Option: Decodable, Identifiable {
        var id: String
        var source: String
        var title: String
        var region: String
        var previewUrl: String

        enum CodingKeys: String, CodingKey {
            case id, source, title, region
            case previewUrl = "preview_url"
        }

        var caption: String {
            if source == "igdb" { return "IGDB poster" }
            return region.isEmpty ? "Region not listed" : region
        }
    }

    var options: [Option]
    /// Picked or uploaded by hand, so automatic searches leave it alone.
    var chosen: Bool
    /// The server is still downloading its list of box art.
    var building: Bool
}
