import Foundation
import Combine


@MainActor
final class AppCoordinator: ObservableObject {
    @Published var connections: [VNCConnectionProfile] = []
    @Published var activeSession: VNCSessionViewModel?
    @Published var discoveredDevices: [DiscoveredDevice] = []
    @Published var settings = SettingsStore()

    private var discoveryTask: Task<Void, Never>?

    init() {
        loadInitialData()
    }

    deinit {
        discoveryTask?.cancel()
    }

    func createSession(from profile: VNCConnectionProfile) {
        if let current = activeSession, current.profile.id == profile.id {
            current.connect()
            return
        }

        activeSession?.disconnect()
        var profileForSession = profile
        profileForSession.preferredEncodings = settings.encodingPreference.encodingIds

        let session = VNCSessionViewModel(profile: profileForSession)
        activeSession = session
        session.connect()
    }

    func closeSession() {
        activeSession?.disconnect()
        activeSession = nil
    }

    func quickConnect(to device: DiscoveredDevice) {
        let profile = device.toProfile()
        if connections.contains(where: { $0.host == profile.host && $0.port == profile.port }) == false {
            connections.append(profile)
        }
        createSession(from: profile)
    }

    func startDiscovery() {
        discoveryTask?.cancel()
        discoveredDevices.removeAll()

        let samples: [DiscoveredDevice] = [
            DiscoveredDevice(name: "办公室 iMac", host: "192.168.5.21", port: 5900, requiresPassword: true, status: .secured),
            DiscoveredDevice(name: "会议室 Mini", host: "192.168.5.55", port: 5901, requiresPassword: false, status: .new),
            DiscoveredDevice(name: "演示机", host: "192.168.5.99", port: 5900, requiresPassword: true, status: .trusted)
        ]

        discoveryTask = Task { [weak self] in
            guard let self else { return }
            for (index, device) in samples.enumerated() {
                try? await Task.sleep(nanoseconds: UInt64(400_000_000 * index))
                await MainActor.run {
                    self.discoveredDevices.append(device)
                }
            }
        }
    }

    func stopDiscovery() {
        discoveryTask?.cancel()
        discoveryTask = nil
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
