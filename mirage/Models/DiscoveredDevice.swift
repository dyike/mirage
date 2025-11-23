import Foundation
import SwiftUI

struct DiscoveredDevice: Identifiable, Equatable {
    enum Status {
        case new
        case trusted
        case secured
    }

    let id: UUID
    let name: String
    let host: String
    let port: Int
    let requiresPassword: Bool
    let status: Status

    init(id: UUID = UUID(), name: String, host: String, port: Int, requiresPassword: Bool, status: Status) {
        self.id = id
        self.name = name
        self.host = host
        self.port = port
        self.requiresPassword = requiresPassword
        self.status = status
    }

    var iconName: String {
        requiresPassword ? "lock.display" : "display"
    }

    var statusDescription: String {
        switch status {
        case .new:
            return "新发现"
        case .trusted:
            return "可用"
        case .secured:
            return "安全"
        }
    }

    var statusColor: Color {
        switch status {
        case .new:
            return .orange
        case .trusted:
            return .green
        case .secured:
            return .blue
        }
    }

    func toProfile() -> VNCConnectionProfile {
        VNCConnectionProfile(
            name: name,
            host: host,
            port: UInt16(clamping: port),
            requiresPassword: requiresPassword,
            useTLS: false
        )
    }
}
