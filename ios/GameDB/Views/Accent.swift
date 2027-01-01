import SwiftUI
import UIKit

/// Main colors to choose from, the same as on the web. All are light enough for
/// dark text on top, and to read on the dark background.
enum Accent: String, CaseIterable, Identifiable {
    case gold, orange, coral, pink, violet, blue, teal, green

    var id: Self { self }
    var name: String { rawValue.capitalized }

    var color: Color { Color(uiColor: uiColor) }

    var uiColor: UIColor {
        let hex = switch self {
        case .gold: 0xE2B14A
        case .orange: 0xF29A5C
        case .coral: 0xF58A83
        case .pink: 0xF093C0
        case .violet: 0xB7A1F7
        case .blue: 0x82B4F8
        case .teal: 0x55CBBD
        case .green: 0x8CCF7E
        }
        return UIColor(
            red: CGFloat(hex >> 16 & 0xFF) / 255,
            green: CGFloat(hex >> 8 & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255,
            alpha: 1
        )
    }
}

/// A row of colors to tap.
struct AccentPicker: View {
    @Binding var accent: Accent

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Main color")
                Spacer()
                Text(accent.name).foregroundStyle(.secondary)
            }
            .accessibilityHidden(true)
            HStack(spacing: 0) {
                ForEach(Accent.allCases) { choice in
                    Button { accent = choice } label: {
                        Circle()
                            .fill(choice.color)
                            .frame(width: 28, height: 28)
                            .overlay {
                                if accent == choice {
                                    Image(systemName: "checkmark")
                                        .font(.caption.bold())
                                        .foregroundStyle(.black)
                                }
                            }
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(choice.name)
                    .accessibilityAddTraits(accent == choice ? .isSelected : [])
                }
            }
        }
        .padding(.top, 4)
    }
}
