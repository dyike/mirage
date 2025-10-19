import Foundation

struct VNCConnectionProfile: Identifiable, Equatable, Hashable {
    let id: UUID
    var name: String
    var host: String
    var port: UInt16
    var requiresPassword: Bool
    var password: String?
    var allowContinuousUpdates: Bool
    var allowSharedSession: Bool
    var preferredEncodings: [Int32]

    init(
        id: UUID = UUID(),
        name: String,
        host: String,
        port: UInt16,
        requiresPassword: Bool,
        password: String? = nil,
        allowContinuousUpdates: Bool = false,
        allowSharedSession: Bool = false,
        preferredEncodings: [Int32] = [0]
    ) {
        self.id = id
        self.name = name
        self.host = host
        self.port = port
        self.requiresPassword = requiresPassword
        self.password = password
        self.allowContinuousUpdates = allowContinuousUpdates
        self.allowSharedSession = allowSharedSession
        self.preferredEncodings = preferredEncodings
    }
}
