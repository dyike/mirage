import Foundation
import Combine


@MainActor
final class AppCoordinator: ObservableObject {
    private enum StorageKey {
        static let connections = "mirage.connections"
        static let settings = "mirage.settings"
        static let sessionStateByEndpoint = "mirage.sessionStateByEndpoint"
    }

    private struct PersistedSessionState: Codable, Equatable {
        var selectedDisplayID: UInt32?
        var prefersEntireDesktop: Bool
        var zoomScale: Double?
    }

    @Published var connections: [VNCConnectionProfile] = []
    @Published var activeSession: VNCSessionViewModel?
    @Published var discoveredDevices: [DiscoveredDevice] = []
    @Published var settings: SettingsStore

    private let discoveryService = VNCDiscoveryService()
    private let userDefaults: UserDefaults
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()
    private var sessionStateByEndpoint: [String: PersistedSessionState]
    private var cancellables: Set<AnyCancellable> = []

    init(userDefaults: UserDefaults = .standard) {
        self.userDefaults = userDefaults
        self.settings = Self.load(SettingsStore.self, key: StorageKey.settings, from: userDefaults) ?? SettingsStore()
        self.connections = Self.load([VNCConnectionProfile].self, key: StorageKey.connections, from: userDefaults) ?? []
        self.sessionStateByEndpoint = Self.load([String: PersistedSessionState].self, key: StorageKey.sessionStateByEndpoint, from: userDefaults) ?? [:]

        discoveryService.onUpdate = { [weak self] devices in
            guard let self else { return }
            Task { @MainActor [weak self] in
                self?.discoveredDevices = devices
            }
        }
        loadInitialData()
        bindPersistence()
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
        profileForSession.allowContinuousUpdates = settings.allowContinuousUpdates
        let endpointKey = self.endpointKey(for: profileForSession)
        let persistedState = sessionStateByEndpoint[endpointKey]

        let session = VNCSessionViewModel(
            profile: profileForSession,
            options: .init(
                showPointerOverlay: settings.showPointerOverlay,
                defaultTrackpadMode: settings.defaultTrackpadMode,
                defaultZoomLevel: settings.defaultZoomLevel,
                displayStrategy: settings.displayStrategy,
                rememberedDisplayID: persistedState?.selectedDisplayID,
                rememberedEntireDesktop: persistedState?.prefersEntireDesktop ?? false,
                rememberedZoomScale: persistedState.map { CGFloat($0.zoomScale ?? 1.0) },
                onDisplaySelectionChanged: { [weak self] selection in
                    Task { @MainActor [weak self] in
                        self?.persistDisplaySelection(selection, forEndpoint: endpointKey)
                    }
                },
                onZoomScaleChanged: { [weak self] scale in
                    Task { @MainActor [weak self] in
                        self?.persistZoomScale(scale, forEndpoint: endpointKey)
                    }
                }
            )
        )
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
        guard connections.isEmpty else { return }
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

    private func bindPersistence() {
        $connections
            .dropFirst()
            .sink { [weak self] connections in
                self?.save(connections, key: StorageKey.connections)
            }
            .store(in: &cancellables)

        $settings
            .dropFirst()
            .sink { [weak self] settings in
                self?.save(settings, key: StorageKey.settings)
            }
            .store(in: &cancellables)
    }

    private static func load<T: Decodable>(_ type: T.Type, key: String, from userDefaults: UserDefaults) -> T? {
        guard let data = userDefaults.data(forKey: key) else { return nil }
        return try? JSONDecoder().decode(type, from: data)
    }

    private func save<T: Encodable>(_ value: T, key: String) {
        guard let data = try? encoder.encode(value) else { return }
        userDefaults.set(data, forKey: key)
    }

    private func endpointKey(for profile: VNCConnectionProfile) -> String {
        "\(profile.host.lowercased()):\(profile.port)"
    }

    private func persistDisplaySelection(_ selection: VNCSessionViewModel.DisplaySelection, forEndpoint endpoint: String) {
        var current = sessionStateByEndpoint[endpoint] ?? PersistedSessionState(
            selectedDisplayID: nil,
            prefersEntireDesktop: false,
            zoomScale: nil
        )

        switch selection {
        case .display(let id):
            current.selectedDisplayID = id
            current.prefersEntireDesktop = false
        case .entireDesktop:
            current.selectedDisplayID = nil
            current.prefersEntireDesktop = true
        }

        sessionStateByEndpoint[endpoint] = current
        save(sessionStateByEndpoint, key: StorageKey.sessionStateByEndpoint)
    }

    private func persistZoomScale(_ scale: CGFloat, forEndpoint endpoint: String) {
        var current = sessionStateByEndpoint[endpoint] ?? PersistedSessionState(
            selectedDisplayID: nil,
            prefersEntireDesktop: false,
            zoomScale: nil
        )
        current.zoomScale = Double(scale)
        sessionStateByEndpoint[endpoint] = current
        save(sessionStateByEndpoint, key: StorageKey.sessionStateByEndpoint)
    }
}
