import Foundation

struct SettingsStore: Equatable, Codable {
    enum EncodingPreference: String, CaseIterable, Codable {
        case raw
        case tight
        case zlib
        case zrle

        var title: String {
            switch self {
            case .raw: return "无压缩 (Raw)"
            case .tight: return "Tight (推荐)"
            case .zlib: return "Zlib"
            case .zrle: return "ZRLE"
            }
        }

        var encodingIds: [Int32] {
            switch self {
            case .raw:
                return [Int32(1), Int32(0)]
            case .tight:
                return [Int32(7), Int32(16), Int32(6), Int32(1), Int32(0)]
            case .zlib:
                return [Int32(6), Int32(16), Int32(7), Int32(1), Int32(0)]
            case .zrle:
                return [Int32(16), Int32(7), Int32(6), Int32(1), Int32(0)]
            }
        }
    }

    enum ZoomLevel: String, CaseIterable, Codable {
        case fit
        case fill
        case custom

        var title: String {
            switch self {
            case .fit:
                return "自适应"
            case .fill:
                return "填充"
            case .custom:
                return "记住上次"
            }
        }
    }

    enum DisplayStrategy: String, CaseIterable, Codable {
        case primary
        case lastUsed
        case entireDesktop

        var title: String {
            switch self {
            case .primary:
                return "优先主屏"
            case .lastUsed:
                return "记住上次"
            case .entireDesktop:
                return "整桌面"
            }
        }
    }

    var defaultTrackpadMode: Bool = false
    var showPointerOverlay: Bool = true
    var defaultZoomLevel: ZoomLevel = .fit
    var displayStrategy: DisplayStrategy = .primary
    var defaultPort: Int = 5900
    var useTLS: Bool = false
    var encodingPreference: EncodingPreference = .tight
    var allowContinuousUpdates: Bool = true
}
