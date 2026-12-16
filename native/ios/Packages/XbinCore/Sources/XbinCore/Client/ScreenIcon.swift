import Foundation

/// A screen's icon (D348): one emoji — a pictograph with its presentation
/// selector, skin tone, tags and joined pictographs, a flag (two regional
/// indicators), or a keycap — at most ``maxBytes`` UTF-8 bytes. The rule
/// xbind applies to org screens (`broker.ValidScreenIcon`) and the shell to
/// a person's own (`shell/modes.js` `screenIcon`), held to the same lists
/// (ScreenIconTests ↔ hack/mobile-screens.test.mjs). A reader shows a value
/// that isn't one as no icon; a writer never stores one.
public enum ScreenIcon {
    public static let maxBytes = 32

    /// `s` when it is one emoji, else nil.
    public static func valid(_ s: String?) -> String? {
        guard let s, isValid(s) else { return nil }
        return s
    }

    public static func isValid(_ s: String) -> Bool {
        guard !s.isEmpty, s.utf8.count <= maxBytes, s.trimmingCharacters(in: .whitespacesAndNewlines) == s else { return false }
        let rs = Array(s.unicodeScalars.map(\.value))
        if rs.count == 2, regional(rs[0]), regional(rs[1]) { return true }
        if (rs[0] >= 0x30 && rs[0] <= 0x39) || rs[0] == 0x23 || rs[0] == 0x2A {
            guard rs.count >= 2 else { return false }
            var i = 1
            if rs[i] == 0xFE0F { i += 1 }
            return i == rs.count - 1 && rs[i] == 0x20E3
        }
        var i = 0
        while true {
            guard i < rs.count, pictographic(rs[i]) else { return false }
            i += 1
            if i < rs.count, rs[i] == 0xFE0F || rs[i] == 0xFE0E { i += 1 }
            if i < rs.count, rs[i] >= 0x1F3FB, rs[i] <= 0x1F3FF { i += 1 }
            if i < rs.count, rs[i] >= 0xE0020, rs[i] <= 0xE007E {
                while i < rs.count, rs[i] >= 0xE0020, rs[i] <= 0xE007E { i += 1 }
                guard i < rs.count, rs[i] == 0xE007F else { return false }
                i += 1
            }
            if i == rs.count { return true }
            guard rs[i] == 0x200D else { return false }
            i += 1
        }
    }

    private static func regional(_ r: UInt32) -> Bool { r >= 0x1F1E6 && r <= 0x1F1FF }

    /// Unicode's Extended_Pictographic, as the broker's ranges.
    private static func pictographic(_ r: UInt32) -> Bool {
        switch r {
        case 0x00A9, 0x00AE, 0x203C, 0x2049, 0x2122, 0x2139, 0x2194...0x2199, 0x21A9...0x21AA, 0x231A...0x231B,
             0x2328, 0x2388, 0x23CF, 0x23E9...0x23F3, 0x23F8...0x23FA, 0x24C2, 0x25AA...0x25AB, 0x25B6, 0x25C0,
             0x25FB...0x25FE, 0x2600...0x27BF, 0x2934...0x2935, 0x2B05...0x2B07, 0x2B1B...0x2B1C, 0x2B50, 0x2B55,
             0x3030, 0x303D, 0x3297, 0x3299, 0x1F000...0x1F0FF, 0x1F10D...0x1F10F, 0x1F12F, 0x1F16C...0x1F171,
             0x1F17E...0x1F17F, 0x1F18E, 0x1F191...0x1F19A, 0x1F1AD...0x1F1E5, 0x1F201...0x1F20F, 0x1F21A, 0x1F22F,
             0x1F232...0x1F23A, 0x1F23C...0x1F23F, 0x1F249...0x1F3FA, 0x1F400...0x1F53D, 0x1F546...0x1F64F,
             0x1F680...0x1F6FF, 0x1F774...0x1F77F, 0x1F7D5...0x1F7FF, 0x1F80C...0x1F80F, 0x1F848...0x1F84F,
             0x1F85A...0x1F85F, 0x1F888...0x1F88F, 0x1F8AE...0x1F8FF, 0x1F90C...0x1F93A, 0x1F93C...0x1F945,
             0x1F947...0x1FAFF, 0x1FC00...0x1FFFD:
            return true
        default:
            return false
        }
    }
}
