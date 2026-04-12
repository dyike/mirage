import Foundation

struct VNCConnectionProfile: Identifiable, Equatable, Hashable, Codable {
    let id: UUID
    var name: String
    var host: String
    var port: UInt16
    var requiresPassword: Bool
    var username: String?
    var password: String?
    var allowContinuousUpdates: Bool
    var allowSharedSession: Bool
    var preferredEncodings: [Int32]
    var useTLS: Bool

    init(
        id: UUID = UUID(),
        name: String,
        host: String,
        port: UInt16,
        requiresPassword: Bool,
        username: String? = nil,
        password: String? = nil,
        allowContinuousUpdates: Bool = true,
        allowSharedSession: Bool = false,
        preferredEncodings: [Int32] = [0],
        useTLS: Bool = false
    ) {
        self.id = id
        self.name = name
        self.host = host
        self.port = port
        self.requiresPassword = requiresPassword
        self.username = username
        self.password = password
        self.allowContinuousUpdates = allowContinuousUpdates
        self.allowSharedSession = allowSharedSession
        self.preferredEncodings = preferredEncodings
        self.useTLS = useTLS
    }
}
