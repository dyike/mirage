import Foundation
import CryptoKit
import Darwin

@MainActor
final class VNCDiscoveryService: NSObject {
    typealias UpdateHandler = @Sendable ([DiscoveredDevice]) -> Void

    private let browser = NetServiceBrowser()
    private var services: [ObjectIdentifier: ServiceState] = [:]
    private var isBrowsing = false

    private struct ServiceState {
        var service: NetService
        var device: DiscoveredDevice?
    }

    var onUpdate: UpdateHandler?

    override init() {
        super.init()
        browser.includesPeerToPeer = true
        browser.delegate = self
    }

    func start() {
        guard isBrowsing == false else { return }
        services.removeAll()
        notify()
        browser.schedule(in: .main, forMode: .common)
        print("[Discovery] Browsing for _rfb._tcp. services")
        browser.searchForServices(ofType: "_rfb._tcp.", inDomain: "local.")
        isBrowsing = true
    }

    func stop() {
        guard isBrowsing else { return }
        browser.stop()
        for state in services.values {
            state.service.stop()
            state.service.remove(from: .main, forMode: .common)
        }
        services.removeAll()
        isBrowsing = false
        notify()
        print("[Discovery] Stopped browsing")
    }

    private func notify() {
        let devices = services.values.compactMap { $0.device }
        onUpdate?(devices.sorted(by: { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }))
    }

    private func updateDevice(for service: NetService, device: DiscoveredDevice?) {
        let key = ObjectIdentifier(service)
        if var state = services[key] {
            state.device = device
            services[key] = state
        } else {
            services[key] = ServiceState(service: service, device: device)
        }
        notify()
    }

    private func makeDevice(from service: NetService) -> DiscoveredDevice? {
        guard let host = resolveHost(from: service) else { return nil }
        let port = service.port > 0 ? service.port : 5900
        let txtRecords = txtRecord(for: service)
        let requiresPassword = txtRecords["auth"].map { $0.lowercased() != "none" } ?? true
        let status: DiscoveredDevice.Status = requiresPassword ? .secured : .trusted
        let identifierSource = "\(service.name)@\(host):\(port)"
        let id = UUID(uuidString: identifierSource.sha256UUIDString()) ?? UUID()
        return DiscoveredDevice(
            id: id,
            name: service.name,
            host: host,
            port: port,
            requiresPassword: requiresPassword,
            status: status
        )
    }

    private func txtRecord(for service: NetService) -> [String: String] {
        guard let data = service.txtRecordData() else { return [:] }
        let raw = NetService.dictionary(fromTXTRecord: data)
        var result: [String: String] = [:]
        for (key, value) in raw {
            if let stringValue = String(data: value, encoding: .utf8) {
                result[key.lowercased()] = stringValue
            }
        }
        return result
    }

    private func resolveHost(from service: NetService) -> String? {
        if let addresses = service.addresses {
            for address in addresses {
                if let ip = address.withUnsafeBytes({ pointer -> String? in
                    guard let base = pointer.baseAddress else { return nil }
                    let addr = base.assumingMemoryBound(to: sockaddr.self)
                    switch Int32(addr.pointee.sa_family) {
                    case AF_INET:
                        let ipv4Ptr = base.assumingMemoryBound(to: sockaddr_in.self)
                        var addr = ipv4Ptr.pointee.sin_addr
                        var buffer = [CChar](repeating: 0, count: Int(INET_ADDRSTRLEN))
                        return buffer.withUnsafeMutableBufferPointer { bufPtr -> String? in
                            guard let baseAddress = bufPtr.baseAddress else { return nil }
                            if inet_ntop(AF_INET, &addr, baseAddress, socklen_t(INET_ADDRSTRLEN)) != nil {
                                return String(cString: baseAddress)
                            }
                            return nil
                        }
                    case AF_INET6:
                        let ipv6Ptr = base.assumingMemoryBound(to: sockaddr_in6.self)
                        var addr = ipv6Ptr.pointee.sin6_addr
                        var buffer = [CChar](repeating: 0, count: Int(INET6_ADDRSTRLEN))
                        return buffer.withUnsafeMutableBufferPointer { bufPtr -> String? in
                            guard let baseAddress = bufPtr.baseAddress else { return nil }
                            if inet_ntop(AF_INET6, &addr, baseAddress, socklen_t(INET6_ADDRSTRLEN)) != nil {
                                return String(cString: baseAddress)
                            }
                            return nil
                        }
                    default:
                        return nil
                    }
                }) {
                    return ip
                }
            }
        }
        if let hostName = service.hostName, !hostName.isEmpty {
            return hostName.hasSuffix(".") ? String(hostName.dropLast()) : hostName
        }
        return nil
    }
}

private extension String {
    func sha256UUIDString() -> String {
        let hash = SHA256.hash(data: Data(utf8))
        let hex = hash.map { String(format: "%02x", $0) }.joined()
        let trimmed = String(hex.prefix(32)).padding(toLength: 32, withPad: "0", startingAt: 0)
        let segments = [
            trimmed.prefix(8),
            trimmed.dropFirst(8).prefix(4),
            trimmed.dropFirst(12).prefix(4),
            trimmed.dropFirst(16).prefix(4),
            trimmed.dropFirst(20).prefix(12)
        ]
        return segments.map(String.init).joined(separator: "-")
    }
}

extension VNCDiscoveryService: NetServiceBrowserDelegate {
    func netServiceBrowserWillSearch(_ browser: NetServiceBrowser) {
        isBrowsing = true
    }

    func netServiceBrowser(_ browser: NetServiceBrowser, didNotSearch errorDict: [String : NSNumber]) {
        isBrowsing = false
        services.removeAll()
        notify()
        print("[Discovery] didNotSearch: \(errorDict)")
    }

    func netServiceBrowser(_ browser: NetServiceBrowser, didFind service: NetService, moreComing: Bool) {
        service.delegate = self
        service.schedule(in: .main, forMode: .common)
        services[ObjectIdentifier(service)] = ServiceState(service: service, device: nil)
        service.resolve(withTimeout: 5)
        print("[Discovery] Found service: \(service.name) host=\(service.hostName ?? "nil") port=\(service.port)")
        if !moreComing { notify() }
    }

    func netServiceBrowser(_ browser: NetServiceBrowser, didRemove service: NetService, moreComing: Bool) {
        services.removeValue(forKey: ObjectIdentifier(service))
        service.delegate = nil
        service.remove(from: .main, forMode: .common)
        if !moreComing { notify() }
        print("[Discovery] Removed service: \(service.name)")
    }

    func netServiceBrowserDidStopSearch(_ browser: NetServiceBrowser) {
        isBrowsing = false
        print("[Discovery] Browser did stop search")
    }
}

extension VNCDiscoveryService: NetServiceDelegate {
    func netServiceDidResolveAddress(_ sender: NetService) {
        guard let device = makeDevice(from: sender) else {
            print("[Discovery] Failed to build device for service: \(sender.name)")
            return
        }
        print("[Discovery] Resolved service: \(sender.name) host=\(device.host) port=\(device.port)")
        updateDevice(for: sender, device: device)
    }

    func netService(_ sender: NetService, didNotResolve errorDict: [String : NSNumber]) {
        updateDevice(for: sender, device: nil)
        print("[Discovery] didNotResolve service: \(sender.name) error=\(errorDict)")
    }
}
