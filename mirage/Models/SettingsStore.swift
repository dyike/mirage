import Foundation

struct SettingsStore: Equatable {
    enum ZoomLevel: String, CaseIterable {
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

    enum DisplayStrategy: String, CaseIterable {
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
}
