import Foundation
import Combine


@MainActor
final class AppCoordinator: ObservableObject {
    @Published var connections: [VNCConnectionProfile] = []
    @Published var activeSession: VNCSessionViewModel?
    @Published var discoveredDevices: [DiscoveredDevice] = []
    @Published var settings = SettingsStore()

    private let discoveryService = VNCDiscoveryService()

    init() {
        discoveryService.onUpdate = { [weak self] devices in
            guard let self else { return }
            Task { @MainActor [weak self] in
                self?.discoveredDevices = devices
            }
        }
        loadInitialData()
    }

    deinit {
        Task { @MainActor [service = discoveryService] in
            service.stop()
        }
    }

    func createSession(from profile: VNCConnectionProfile) {
        if let current = activeSession, current.profile.id == profile.id {
            current.connect()
            return
        }

        activeSession?.disconnect()
        var profileForSession = profile
        profileForSession.preferredEncodings = settings.encodingPreference.encodingIds
        profileForSession.useTLS = settings.useTLS

        let session = VNCSessionViewModel(profile: profileForSession)
        activeSession = session
        session.connect()
    }

    func closeSession() {
        activeSession?.disconnect()
        activeSession = nil
    }

    func quickConnect(to device: DiscoveredDevice) {
        var profile = device.toProfile()
        profile.useTLS = settings.useTLS
        if connections.contains(where: { $0.host == profile.host && $0.port == profile.port }) == false {
            connections.append(profile)
        }
        createSession(from: profile)
    }

    func startDiscovery() {
        discoveredDevices.removeAll()
        discoveryService.start()
    }

    func stopDiscovery() {
        discoveryService.stop()
    }

    func exportLogs() {
        print("[AppCoordinator] exportLogs placeholder")
    }

    func resetSettings() {
        settings = SettingsStore()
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
