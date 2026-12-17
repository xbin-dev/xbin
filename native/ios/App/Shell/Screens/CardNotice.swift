import SwiftUI
import XbinCore
import XbinRenderer

/// A line a card's act leaves on its screen for a moment (D350's second
/// round): why nothing happened — a link the tile may not open — said once,
/// in words, and to VoiceOver; it goes by itself after a few seconds or on
/// a tap. Nothing else on the screen moves for it.
@MainActor
@Observable
final class CardNotice {
    static let shared = CardNotice()
    /// How long a line stays.
    static let shows: Duration = .seconds(6)

    private(set) var text: String?
    @ObservationIgnored private var clearing: Task<Void, Never>?

    func say(_ line: String) {
        text = line
        AccessibilityNotification.Announcement(line).post()
        clearing?.cancel()
        clearing = Task { [weak self] in
            try? await Task.sleep(for: Self.shows)
            guard !Task.isCancelled else { return }
            self?.text = nil
        }
    }

    func dismiss() {
        clearing?.cancel()
        text = nil
    }
}

/// ``CardNotice``'s line at the foot of a screen.
struct CardNoticeBar: View {
    let notice: CardNotice

    var body: some View {
        if let text = notice.text {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "exclamationmark.circle").foregroundStyle(XbinColor.warn).accessibilityHidden(true)
                Text(verbatim: text).font(.footnote).foregroundStyle(XbinColor.text).fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 12).padding(.vertical, 10)
            .background(XbinColor.surface, in: .xbinPlate)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
            .padding(MobileGrid.margin)
            .contentShape(Rectangle())
            .onTapGesture { notice.dismiss() }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("card-notice")
            .transition(.opacity)
        }
    }
}
