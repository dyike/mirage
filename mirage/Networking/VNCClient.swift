import Foundation
import CoreGraphics
import Darwin

fileprivate struct FramePayload {
    let data: Data
    let width: Int
    let height: Int
    let stride: Int
}

private final class FrameDataBox {
    let data: Data
    init(_ data: Data) {
        self.data = data
    }
}

actor VNCClient {
enum ConnectionState: Equatable {
        case idle
        case connecting
        case connected(VNCServerInit)
        case disconnecting
        case disconnected
    }

    private var connectionState: ConnectionState = .idle
    private var handle: UInt64 = 0
    private var profile: VNCConnectionProfile?
    private var framesContinuation: AsyncThrowingStream<VNCFrame, Error>.Continuation?
    private var displayContinuation: AsyncStream<[VNCDisplay]>.Continuation?
    private var frameLoopTask: Task<Void, Never>?
    private var latestFrame: VNCFrame?
    private var serverInfo: VNCServerInit?
    private var displays: [VNCDisplay] = []

    func currentState() -> ConnectionState {
        connectionState
    }

    func makeFrameStream() -> AsyncThrowingStream<VNCFrame, Error> {
        AsyncThrowingStream { continuation in
            framesContinuation?.finish()
            framesContinuation = continuation
        }
    }

    func makeDisplayStream() -> AsyncStream<[VNCDisplay]> {
        AsyncStream { continuation in
            displayContinuation?.finish()
            displayContinuation = continuation
            continuation.yield(displays)
        }
    }

    func serverInformation() -> VNCServerInit? {
        serverInfo
    }

    func latestFrameSnapshot() -> VNCFrame? {
        latestFrame
    }

    func connect(with profile: VNCConnectionProfile) async throws -> VNCServerInit {
        switch connectionState {
        case .idle, .disconnected:
            break
        default:
            throw VNCClientError.connectionFailed(nil)
        }

        connectionState = .connecting
        self.profile = profile

        let address = "\(profile.host):\(profile.port)"
        let password = profile.requiresPassword ? profile.password : nil
        let timeoutMs: Int32 = 5000

        let newHandle: UInt64
        do {
            newHandle = try NativeBridge.connect(address: address, password: password, timeoutMs: timeoutMs)
        } catch {
            connectionState = .disconnected
            self.profile = nil
            throw mapNativeError((error as NSError).localizedDescription)
        }

        handle = newHandle
        let info = await fetchInitialServerInfo(handle: newHandle, profile: profile)
        serverInfo = info
        connectionState = .connected(info)
        updateDisplays(width: Int(info.framebufferWidth), height: Int(info.framebufferHeight))
        displayContinuation?.yield(displays)

        startFrameLoop(handle: newHandle)

        return info
    }

    func disconnect() async {
        guard handle != 0 || connectionState == .connecting else {
            resetState(transition: .disconnected)
            return
        }

        connectionState = .disconnecting
        frameLoopTask?.cancel()
        frameLoopTask = nil
        if handle != 0 {
            NativeBridge.disconnect(handle: handle)
        }
        handle = 0
        finishStreams(error: nil)
        resetState(transition: .disconnected)
        profile = nil
    }

    func sendPointerEvent(x: UInt16, y: UInt16, buttonMask: UInt8) async throws {
        guard handle != 0 else { throw VNCClientError.connectionClosed }
        let result = NativeBridge.pointerEvent(handle: handle, mask: buttonMask, x: x, y: y)
        if result < 0 {
            throw mapNativeError(NativeBridge.clientError(handle: handle) ?? NativeBridge.globalError())
        }
    }

    func sendKeyEvent(key: UInt32, down: Bool) async throws {
        guard handle != 0 else { throw VNCClientError.connectionClosed }
        let result = NativeBridge.keyEvent(handle: handle, down: down, key: key)
        if result < 0 {
            throw mapNativeError(NativeBridge.clientError(handle: handle) ?? NativeBridge.globalError())
        }
    }

    func sendFramebufferUpdateRequest(incremental _: Bool, x _: UInt16 = 0, y _: UInt16 = 0, width _: UInt16? = nil, height _: UInt16? = nil) async throws {
        // The native client continuously requests incremental updates internally.
    }

    private func startFrameLoop(handle: UInt64) {
        frameLoopTask?.cancel()
        frameLoopTask = Task.detached(priority: .userInitiated) { [weak self] in
            guard let client = self else { return }
            while !Task.isCancelled {
                let status = NativeBridge.nextFrame(handle: handle, timeoutMs: -1)
                if Task.isCancelled { break }

                if status < 0 {
                    let message = NativeBridge.clientError(handle: handle) ?? NativeBridge.globalError()
                    await client.handleLoopFailure(message: message)
                    await client.finalizeFrameLoop()
                    return
                }

                if status == 0 {
                    continue
                }

                if let payload = NativeBridge.framePayload(handle: handle) {
                    await client.handleFrame(payload)
                    continue
                }

                if let message = NativeBridge.clientError(handle: handle) ?? NativeBridge.globalError() {
                    await client.handleLoopFailure(message: message)
                    await client.finalizeFrameLoop()
                    return
                }
        }

        await client.finalizeFrameLoop()
        }
    }

    private func handleFrame(_ payload: FramePayload) async {
        let frameSize = payload.data.count
        guard frameSize > 0 else { return }

        guard let image = makeImage(from: payload.data, width: payload.width, height: payload.height, stride: payload.stride) else {
            return
        }

        let frame = VNCFrame(image: image, timestamp: Date())
        latestFrame = frame
        print("[NativeVNC] frame \(payload.width)x\(payload.height) stride=\(payload.stride) bytes=\(payload.data.count)")
        framesContinuation?.yield(frame)

        if let existingInfo = serverInfo {
            if existingInfo.framebufferWidth != UInt16(payload.width) || existingInfo.framebufferHeight != UInt16(payload.height) {
                let updated = VNCServerInit(
                    framebufferWidth: UInt16(payload.width),
                    framebufferHeight: UInt16(payload.height),
                    pixelFormat: .clientPreferred,
                    desktopName: existingInfo.desktopName
                )
                serverInfo = updated
                connectionState = .connected(updated)
                updateDisplays(width: payload.width, height: payload.height)
                displayContinuation?.yield(displays)
            }
            return
        }

        let info = VNCServerInit(
            framebufferWidth: UInt16(payload.width),
            framebufferHeight: UInt16(payload.height),
            pixelFormat: .clientPreferred,
            desktopName: NativeBridge.desktopName(handle: handle) ?? profile?.name ?? profile?.host ?? "VNC Server"
        )
        serverInfo = info
        connectionState = .connected(info)
        updateDisplays(width: payload.width, height: payload.height)
        displayContinuation?.yield(displays)
    }

    private func finalizeFrameLoop() async {
        frameLoopTask = nil
        if case .disconnecting = connectionState {
            finishStreams(error: nil)
            resetState(transition: .disconnected)
        }
    }

    private func handleLoopFailure(message: String?) async {
        if case .disconnecting = connectionState {
            finishStreams(error: nil)
            resetState(transition: .disconnected)
            return
        }
        let error = mapNativeError(message)
        finishStreams(error: error)
        resetState(transition: .disconnected)
    }

    private func finishStreams(error: Error?) {
        if let error {
            framesContinuation?.finish(throwing: error)
        } else {
            framesContinuation?.finish()
        }
        framesContinuation = nil
        displayContinuation?.finish()
        displayContinuation = nil
    }

    private func resetState(transition: ConnectionState) {
        connectionState = transition
        latestFrame = nil
        serverInfo = nil
        displays = []
        profile = nil
        handle = 0
    }

    private func updateDisplays(width: Int, height: Int) {
        let safeWidth = max(width, 1)
        let safeHeight = max(height, 1)
        let display = VNCDisplay(id: 0, x: 0, y: 0, width: safeWidth, height: safeHeight, flags: 1)
        displays = [display]
    }

    private func fetchInitialServerInfo(handle: UInt64, profile: VNCConnectionProfile?) async -> VNCServerInit {
        let fallbackName: String
        if let name = profile?.name, name.isEmpty == false {
            fallbackName = name
        } else if let host = profile?.host, host.isEmpty == false {
            fallbackName = host
        } else {
            fallbackName = "VNC Server"
        }

        var attempts = 0
        while attempts < 60 {
            let info = NativeBridge.frameInfo(handle: handle)
            if info.width > 0 && info.height > 0 {
                let name = NativeBridge.desktopName(handle: handle) ?? fallbackName
                return VNCServerInit(
                    framebufferWidth: UInt16(info.width),
                    framebufferHeight: UInt16(info.height),
                    pixelFormat: .clientPreferred,
                    desktopName: name
                )
            }
            attempts += 1
            try? await Task.sleep(nanoseconds: 50_000_000)
        }

        let name = NativeBridge.desktopName(handle: handle) ?? fallbackName
        return VNCServerInit(
            framebufferWidth: 0,
            framebufferHeight: 0,
            pixelFormat: .clientPreferred,
            desktopName: name
        )
    }

    private func makeImage(from data: Data, width: Int, height: Int, stride: Int) -> CGImage? {
        guard width > 0, height > 0, stride >= width else { return nil }
        guard stride % width == 0 else { return nil }

        let bytesPerPixel = stride / width
        guard bytesPerPixel == 3 || bytesPerPixel == 4 else { return nil }

        let expectedSize = stride * height
        guard data.count >= expectedSize else { return nil }

        let frameData = data
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let bitsPerComponent = 8
        let bitsPerPixel = bytesPerPixel * 8

        return frameData.withUnsafeBytes { buffer -> CGImage? in
            guard let baseAddress = buffer.baseAddress else { return nil }

            let box = FrameDataBox(frameData)
            let infoPointer = Unmanaged.passRetained(box).toOpaque()

            guard let provider = CGDataProvider(
                dataInfo: infoPointer,
                data: baseAddress,
                size: expectedSize,
                releaseData: { info, _, _ in
                    guard let info else { return }
                    Unmanaged<FrameDataBox>.fromOpaque(info).release()
                }
            ) else {
                Unmanaged<FrameDataBox>.fromOpaque(infoPointer).release()
                return nil
            }

            var bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.none.rawValue)
            if bytesPerPixel == 4 {
                bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.noneSkipFirst.rawValue)
                bitmapInfo.formUnion(.byteOrder32Little)
            }

            return CGImage(
                width: width,
                height: height,
                bitsPerComponent: bitsPerComponent,
                bitsPerPixel: bitsPerPixel,
                bytesPerRow: stride,
                space: colorSpace,
                bitmapInfo: bitmapInfo,
                provider: provider,
                decode: nil,
                shouldInterpolate: true,
                intent: .defaultIntent
            )
        }
    }


    private func mapNativeError(_ message: String?) -> VNCClientError {
        guard let message, message.isEmpty == false else {
            return .connectionFailed(nil)
        }
        let lowered = message.lowercased()
        if lowered.contains("authentication required") {
            return .authenticationRequired
        }
        if lowered.contains("authentication") || lowered.contains("password") {
            return .authenticationFailed
        }
        if lowered.contains("unsupported") && lowered.contains("security") {
            return .unsupportedSecurityType
        }
        if lowered.contains("unknown client handle") || lowered.contains("client stopped") {
            return .connectionClosed
        }
        if lowered.contains("resolve") || lowered.contains("no such host") || lowered.contains("unknown host") {
            return .unableToResolveHost
        }
        if lowered.contains("handshake") {
            return .handshakeFailed(message)
        }
        let error = NSError(domain: "com.mirage.vnc", code: -1, userInfo: [NSLocalizedDescriptionKey: message])
        return .connectionFailed(error)
    }
}

private enum NativeBridge {
    static func connect(address: String, password: String?, timeoutMs: Int32) throws -> UInt64 {
        let handle: UInt64 = address.withCString { addressPtr in
            if let password, password.isEmpty == false {
                return password.withCString { passwordPtr in
                    UInt64(VNCClientConnect(UnsafeMutablePointer(mutating: addressPtr), UnsafeMutablePointer(mutating: passwordPtr), timeoutMs))
                }
            } else {
                return UInt64(VNCClientConnect(UnsafeMutablePointer(mutating: addressPtr), nil, timeoutMs))
            }
        }

        if handle == 0 {
            let message = globalError() ?? "连接失败"
            throw NSError(domain: "com.mirage.vnc", code: -1, userInfo: [NSLocalizedDescriptionKey: message])
        }
        return handle
    }

    static func disconnect(handle: UInt64) {
        VNCClientDisconnect(handle)
    }

    static func nextFrame(handle: UInt64, timeoutMs: Int32) -> Int32 {
        VNCClientNextFrame(handle, timeoutMs)
    }

    static func framePayload(handle: UInt64) -> FramePayload? {
        var width: Int32 = 0
        var height: Int32 = 0
        var stride: Int32 = 0
        let length = VNCClientFrameInfo(handle, &width, &height, &stride)
        guard length > 0 else { return nil }
        var buffer = Data(count: Int(length))
        let result = buffer.withUnsafeMutableBytes { bytes -> Int32 in
            guard let base = bytes.baseAddress else { return -1 }
            return VNCClientCopyFrame(handle, base, Int32(bytes.count))
        }
        guard result >= 0 else { return nil }
        return FramePayload(data: buffer, width: Int(width), height: Int(height), stride: Int(stride))
    }

    static func frameInfo(handle: UInt64) -> (width: Int, height: Int, stride: Int, hasFrame: Bool) {
        var width: Int32 = 0
        var height: Int32 = 0
        var stride: Int32 = 0
        let length = VNCClientFrameInfo(handle, &width, &height, &stride)
        let w = Int(width)
        let h = Int(height)
        var s = Int(stride)
        if s == 0 && w > 0 {
            s = w * 4
        }
        return (w, h, s, length > 0)
    }

    static func pointerEvent(handle: UInt64, mask: UInt8, x: UInt16, y: UInt16) -> Int32 {
        VNCClientPointerEvent(handle, mask, x, y)
    }

    static func keyEvent(handle: UInt64, down: Bool, key: UInt32) -> Int32 {
        VNCClientKeyEvent(handle, down ? 1 : 0, key)
    }

    static func clientError(handle: UInt64) -> String? {
        guard let pointer = VNCClientLastError(handle) else { return nil }
        defer { free(pointer) }
        return String(cString: pointer)
    }

    static func globalError() -> String? {
        guard let pointer = VNCGlobalLastError() else { return nil }
        defer { free(pointer) }
        return String(cString: pointer)
    }

    static func desktopName(handle: UInt64) -> String? {
        guard let pointer = VNCClientDesktopName(handle) else { return nil }
        defer { free(pointer) }
        return String(cString: pointer)
    }
}
