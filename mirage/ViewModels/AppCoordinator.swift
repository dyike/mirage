import Foundation
import Combine


@MainActor
final class AppCoordinator: ObservableObject {
    @Published var connections: [VNCConnectionProfile] = []
    @Published var activeSession: VNCSessionViewModel?

    init() {
        loadInitialData()
    }

    func createSession(from profile: VNCConnectionProfile) {
        if let current = activeSession, current.profile.id == profile.id {
            current.connect()
            return
        }

        activeSession?.disconnect()
        let session = VNCSessionViewModel(profile: profile)
        activeSession = session
        session.connect()
    }

    func closeSession() {
        activeSession?.disconnect()
        activeSession = nil
    }

    private func loadInitialData() {
        connections = [
            VNCConnectionProfile(
                name: "示例服务器",
                host: "192.168.5.82",
                port: 5900,
                requiresPassword: true,
                password: "1122yf"
            )
        ]
    }
}
