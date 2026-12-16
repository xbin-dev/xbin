import SwiftUI
import XbinCore
import XbinRenderer

/// A native tile still loading after a while (D348): a quiet bar at the
/// panel's foot — "Still loading", why when the app knows (waiting for the
/// workspace, downloading code N of M files, its backend starting or being
/// built, the tile hasn't drawn yet, offline) — and **Open the web page**,
/// for this visit only (the lasting choice stays in the tile's ⋯). The app
/// never opens the web page by itself for slowness: the person decides.
struct StuckBar: View {
    let reason: NativeStuckReason
    let openWeb: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Still loading").font(.subheadline.weight(.semibold))
                Text(verbatim: reason.words).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    .accessibilityIdentifier("stuck-reason")
            }
            Spacer(minLength: 8)
            Button("Open the web page", action: openWeb)
                .buttonStyle(.bordered)
                .controlSize(.small)
                .accessibilityIdentifier("stuck-open-web")
        }
        .padding(.horizontal, 12).padding(.vertical, 10)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .padding(MobileGrid.margin)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("stuck-bar")
    }
}

/// A native tile whose workspace can't be reached (offline, a tunnel that
/// can't come up): what the device kept stays, and Retry — never the web
/// page, which would fail the same way.
struct UnreachableBar: View {
    let message: String
    let retry: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "wifi.exclamationmark").foregroundStyle(XbinColor.warn).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text("Can't reach the workspace").font(.subheadline.weight(.semibold))
                Text(verbatim: message).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
            Spacer(minLength: 8)
            Button("Retry", action: retry).buttonStyle(.borderedProminent).controlSize(.small)
                .accessibilityIdentifier("unreachable-retry")
        }
        .padding(.horizontal, 12).padding(.vertical, 10)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .padding(MobileGrid.margin)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("unreachable-bar")
    }
}

/// A screen's (and Home's) one quiet mark (D348): "Refreshing" while what
/// it painted from the device is being read again — nothing dims, nothing
/// waits on it — or "Offline" while the workspace can't be reached.
struct RefreshMark: View {
    enum State: Equatable { case refreshing, offline }
    let state: State

    var body: some View {
        HStack(spacing: 6) {
            if state == .refreshing {
                ProgressView().controlSize(.mini)
                Text("Refreshing")
            } else {
                Image(systemName: "wifi.slash")
                Text("Offline")
            }
        }
        .font(.caption2.weight(.semibold))
        .foregroundStyle(.secondary)
        .padding(.horizontal, 8).padding(.vertical, 3)
        .background(XbinColor.surface2, in: .xbinPlate)
        .overlay(alignment: .top) { if state == .refreshing { WorkingLine(color: XbinColor.accent) } }
        .fixedSize()
        .layoutPriority(1)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier(state == .refreshing ? "refreshing-mark" : "offline-mark")
    }
}
