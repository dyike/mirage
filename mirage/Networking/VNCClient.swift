import Foundation
import Network
import CoreGraphics
import Security

actor VNCClient {
    private enum Constants {
        static let protocolVersion = "RFB 003.008\n"
        static let verboseLoggingEnabled = false
        static let ardSharedSecretModeDefaultsKeyPrefix = "VNCAppleARD.SharedSecretMode."
    }

    private struct DisplayLayoutCandidate: Hashable {
        let x: Int
        let y: Int
        let width: Int
        let height: Int

        var frame: CGRect {
            CGRect(x: x, y: y, width: width, height: height)
        }
    }

    enum ConnectionState {
        case idle
        case connecting
        case connected(VNCServerInit)
        case disconnecting
        case disconnected
    }

    private var connection: NWConnection?
    internal var framebuffer: VNCFramebuffer?
    internal var connectionState: ConnectionState = .idle
    internal var framesContinuation: AsyncThrowingStream<VNCFrame, Error>.Continuation?
    internal var displays: [VNCDisplay] = []
    internal var displayContinuation: AsyncStream<[VNCDisplay]>.Continuation?
    internal var cursorContinuation: AsyncStream<VNCCursorShape>.Continuation?
    internal var clipboardContinuation: AsyncStream<String>.Continuation?
    private var receiveTask: Task<Void, Never>?
    private var profile: VNCConnectionProfile?
    internal var serverInfo: VNCServerInit?
    private var isCancelled = false
    internal var updateRegion: FrameUpdateRegion?
    internal var zlibDecoder = VNCZlibDecoder()
    internal var tightDecoder = VNCTightDecoder()
    internal var zrleDecoder = VNCZRLEDecoder()
    internal var latestCursorShape: VNCCursorShape?
    internal var needsFullFramebufferRefresh = false
    private var continuousUpdatesRegion: FrameUpdateRegion?
    private var supportsContinuousUpdates = false
    private var prefersAppleRemoteDesktopCompatibilityEncodings = false
    private var appleARDSharedSecretMode: VNCAppleRemoteDesktopAuthentication.SharedSecretMode = .minimal
    private var selectedSecurityType: UInt8?
    private var inferredDisplayCandidates: [DisplayLayoutCandidate: Int] = [:]
    private var hasExplicitDisplayLayout = false

    private let queue = DispatchQueue(label: "com.mirage.vnc.connection", qos: .userInitiated)

    var latestFrame: VNCFrame?

    struct FrameUpdateRegion: Equatable {
        let x: UInt16
        let y: UInt16
        let width: UInt16
        let height: UInt16
    }

    nonisolated func log(_ message: String) {
        guard Constants.verboseLoggingEnabled else { return }
        print("[VNCClient] \(message)")
    }

    nonisolated func logEncoding(_ rect: VNCFramebufferUpdateRect) {
//        let name = VNCEncodingType.name(for: rect.encoding)
//        print("[VNCEncoding] \(name)(\(rect.encoding)) rect=\(rect.x),\(rect.y) \(rect.width)x\(rect.height)")
    }

    func currentState() -> ConnectionState {
        connectionState
    }

    func makeFrameStream() -> AsyncThrowingStream<VNCFrame, Error> {
        AsyncThrowingStream { continuation in
            framesContinuation = continuation
        }
    }

    func makeDisplayStream() -> AsyncStream<[VNCDisplay]> {
        AsyncStream { continuation in
            displayContinuation = continuation
            continuation.yield(displays)
        }
    }

    func makeCursorStream() -> AsyncStream<VNCCursorShape> {
        AsyncStream { continuation in
            cursorContinuation = continuation
            if let cursor = latestCursorShape {
                continuation.yield(cursor)
            }
        }
    }

    func makeClipboardStream() -> AsyncStream<String> {
        AsyncStream { continuation in
            clipboardContinuation = continuation
        }
    }

    func serverInformation() -> VNCServerInit? {
        serverInfo
    }

    func latestFrameSnapshot() -> VNCFrame? {
        latestFrame
    }

    func connect(with profile: VNCConnectionProfile) async throws -> VNCServerInit {
        log("Begin connect to \(profile.host):\(profile.port) requiresPassword=\(profile.requiresPassword)")
        switch connectionState {
        case .idle, .disconnected:
            break
        default:
            throw VNCClientError.handshakeFailed("已有连接正在进行")
        }

        let secretModes = preferredAppleARDSharedSecretModes(for: profile)

        for (index, mode) in secretModes.enumerated() {
            isCancelled = false
            connectionState = .connecting
            self.profile = profile
            supportsContinuousUpdates = profile.allowContinuousUpdates
            prefersAppleRemoteDesktopCompatibilityEncodings = false
            continuousUpdatesRegion = nil
            selectedSecurityType = nil
            appleARDSharedSecretMode = mode
            inferredDisplayCandidates = [:]
            hasExplicitDisplayLayout = false
            log("Continuous updates allowed by profile: \(supportsContinuousUpdates)")
            log("Creating NWConnection (TLS enabled: \(profile.useTLS))")
            print("[VNCAuth] Type30 sharedSecretMode=\(mode.rawValue)")

            let parameters = makeConnectionParameters(for: profile)
            let nwConnection = NWConnection(
                host: NWEndpoint.Host(profile.host),
                port: NWEndpoint.Port(rawValue: profile.port) ?? NWEndpoint.Port(rawValue: 5900)!,
                using: parameters
            )
            connection = nwConnection

            do {
                try await startConnection(nwConnection)
                log("TCP connection ready, performing handshake")
                let serverInit = try await performHandshake()
                log("Handshake complete: framebuffer=\(serverInit.framebufferWidth)x\(serverInit.framebufferHeight) name=\(serverInit.desktopName)")

                connectionState = .connected(serverInit)
                serverInfo = serverInit
                framebuffer = VNCFramebuffer(
                    width: Int(serverInit.framebufferWidth),
                    height: Int(serverInit.framebufferHeight),
                    pixelFormat: .clientPreferred
                )

                receiveTask = Task { [weak self] in
                    guard let self else { return }
                    do {
                        await self.log("Start message loop")
                        try await self.messageLoop()
                    } catch {
                        await self.log("Message loop error: \(error)")
                        await self.finishWithError(error)
                    }
                }

                try await sendFramebufferUpdateRequest(incremental: false)
                log("Requested initial framebuffer update")

                if displays.isEmpty {
                    let initialDisplay = VNCDisplay(
                        id: 0,
                        x: 0,
                        y: 0,
                        width: Int(serverInit.framebufferWidth),
                        height: Int(serverInit.framebufferHeight),
                        flags: 0
                    )
                    displays = [initialDisplay]
                    displayContinuation?.yield(displays)
                }

                if selectedSecurityType == 30 {
                    persistAppleARDSharedSecretMode(mode, for: profile)
                }

                return serverInit
            } catch {
                let shouldRetry = index == 0 && shouldRetryAppleARDAuthentication(after: error)
                await resetConnectionForRetry()
                if shouldRetry {
                    print("[VNCAuth] Retrying AppleRemoteDesktop(30) with sharedSecretMode=fixedWidth")
                    continue
                }
                throw error
            }
        }

        throw VNCClientError.handshakeFailed("Apple 远程桌面认证失败")
    }

    func disconnect() async {
        log("Disconnect requested")
        isCancelled = true
        connectionState = .disconnecting
        await updateContinuousUpdatesRegion(to: nil, reason: "Client disconnect")
        receiveTask?.cancel()
        receiveTask = nil
        connection?.cancel()
        connection = nil
        framesContinuation?.finish()
        framesContinuation = nil
        displays = []
        displayContinuation?.finish()
        displayContinuation = nil
        cursorContinuation?.finish()
        cursorContinuation = nil
        clipboardContinuation?.finish()
        clipboardContinuation = nil
        framebuffer = nil
        serverInfo = nil
        profile = nil
        latestFrame = nil
        latestCursorShape = nil
        zlibDecoder = VNCZlibDecoder()
        tightDecoder = VNCTightDecoder()
        zrleDecoder = VNCZRLEDecoder()
        updateRegion = nil
        needsFullFramebufferRefresh = false
        continuousUpdatesRegion = nil
        supportsContinuousUpdates = profile?.allowContinuousUpdates ?? false
        inferredDisplayCandidates = [:]
        hasExplicitDisplayLayout = false
        prefersAppleRemoteDesktopCompatibilityEncodings = false
        connectionState = .disconnected
        try? await Task.sleep(nanoseconds: 200_000_000)
    }

    func sendPointerEvent(x: UInt16, y: UInt16, buttonMask: UInt8) async throws {
        var payload = Data([5, buttonMask])
        appendBigEndian(x, to: &payload)
        appendBigEndian(y, to: &payload)
        try await send(payload)
    }

    func sendKeyEvent(key: UInt32, down: Bool) async throws {
        var payload = Data()
        payload.append(4)
        payload.append(down ? 1 : 0)
        payload.append(0)
        payload.append(0)
        appendBigEndian(key, to: &payload)
        try await send(payload)
    }

    func sendClientCutText(_ text: String) async throws {
        guard !text.isEmpty else { return }
        guard let content = text.data(using: .utf8) ?? text.data(using: .isoLatin1) else { return }
        var payload = Data()
        payload.append(6)
        payload.append(contentsOf: [0, 0, 0])
        appendBigEndian(UInt32(content.count), to: &payload)
        payload.append(content)
        try await send(payload)
    }

    func sendFramebufferUpdateRequest(incremental: Bool, x: UInt16 = 0, y: UInt16 = 0, width: UInt16? = nil, height: UInt16? = nil) async throws {
        guard let serverInfo else { return }

        var regionX = x
        var regionY = y
        var regionWidth = width ?? serverInfo.framebufferWidth
        var regionHeight = height ?? serverInfo.framebufferHeight

        if x == 0, y == 0, width == nil, height == nil,
           let storedRegion = updateRegion {
            regionX = storedRegion.x
            regionY = storedRegion.y
            regionWidth = storedRegion.width
            regionHeight = storedRegion.height
        }

        let finalRegion = FrameUpdateRegion(
            x: regionX,
            y: regionY,
            width: regionWidth,
            height: regionHeight
        )

        let isFullFrame = finalRegion.x == 0 &&
            finalRegion.y == 0 &&
            finalRegion.width == serverInfo.framebufferWidth &&
            finalRegion.height == serverInfo.framebufferHeight

        if isFullFrame {
            updateRegion = nil
        } else {
            updateRegion = finalRegion
        }

        var payload = Data()
        payload.append(3)
        payload.append(incremental ? 1 : 0)
        appendBigEndian(finalRegion.x, to: &payload)
        appendBigEndian(finalRegion.y, to: &payload)
        appendBigEndian(finalRegion.width, to: &payload)
        appendBigEndian(finalRegion.height, to: &payload)
        try await send(payload)
    }

    func sendSetDesktopSize(width: UInt16, height: UInt16, screens: [VNCDisplay]) async throws {
        log("Sending SetDesktopSize request width=\(width) height=\(height) screens=\(screens.count)")
        var payload = Data()
        payload.append(251) // pseudo-encoding SetDesktopSize
        payload.append(0)
        appendBigEndian(width, to: &payload)
        appendBigEndian(height, to: &payload)
        appendBigEndian(UInt16(screens.count), to: &payload)
        for screen in screens {
            appendBigEndian(UInt32(screen.id), to: &payload)
            appendBigEndian(Int16(truncatingIfNeeded: screen.x), to: &payload)
            appendBigEndian(Int16(truncatingIfNeeded: screen.y), to: &payload)
            appendBigEndian(UInt16(truncatingIfNeeded: screen.width), to: &payload)
            appendBigEndian(UInt16(truncatingIfNeeded: screen.height), to: &payload)
            appendBigEndian(UInt32(screen.flags), to: &payload)
        }
        try await send(payload)
    }

    private func appendBigEndian<T: FixedWidthInteger>(_ value: T, to data: inout Data) {
        withUnsafeBytes(of: value.bigEndian) { buffer in
            data.append(contentsOf: buffer)
        }
    }

    private func updateContinuousUpdatesRegion(to region: FrameUpdateRegion?, reason: String) async {
        guard supportsContinuousUpdates else {
            if continuousUpdatesRegion != nil {
                log("Continuous updates already disabled; clearing region (reason=\(reason))")
            }
            log("Skipping continuous updates change; feature disabled (reason=\(reason))")
            continuousUpdatesRegion = nil
            return
        }

        guard continuousUpdatesRegion != region else {
            return
        }

        do {
            if let region {
                log("Enabling continuous updates x=\(region.x) y=\(region.y) w=\(region.width) h=\(region.height) reason=\(reason)")
                try await sendEnableContinuousUpdates(enable: true, region: region)
            } else if continuousUpdatesRegion != nil {
                log("Disabling continuous updates (reason=\(reason))")
                try await sendEnableContinuousUpdates(enable: false, region: nil)
            } else {
                return
            }
            continuousUpdatesRegion = region
        } catch {
            supportsContinuousUpdates = false
            continuousUpdatesRegion = nil
            log("Continuous updates request failed: \(error). Falling back to pull mode.")
        }
    }

    private func updateSubscription(to region: FrameUpdateRegion?, source: String) async {
        if prefersAppleRemoteDesktopCompatibilityEncodings {
            updateRegion = nil
            continuousUpdatesRegion = nil
            log("Skipping server-side display subscription in Apple ARD compatibility mode source=\(source)")
            return
        }

        let previousRegion = updateRegion

        if previousRegion != region {
            do {
                if let region {
                    try await sendFramebufferUpdateRequest(
                        incremental: false,
                        x: region.x,
                        y: region.y,
                        width: region.width,
                        height: region.height
                    )
                    log("Requested full refresh for region x=\(region.x) y=\(region.y) w=\(region.width) h=\(region.height) source=\(source)")
                } else {
                    try await sendFramebufferUpdateRequest(incremental: false)
                    log("Requested full refresh for entire desktop source=\(source)")
                }
            } catch {
                log("Framebuffer region update failed: \(error) source=\(source)")
            }
        }

        let reason = previousRegion == region ? "unchanged" : "region-updated"
        await updateContinuousUpdatesRegion(to: region, reason: "\(source)-\(reason)")
    }

    private func sendEnableContinuousUpdates(enable: Bool, region: FrameUpdateRegion?) async throws {
        var payload = Data()
        payload.append(150)
        payload.append(enable ? 1 : 0)
        appendBigEndian(UInt16(0), to: &payload) // padding

        let targetX = region?.x ?? 0
        let targetY = region?.y ?? 0
        let targetWidth = region?.width ?? (serverInfo?.framebufferWidth ?? 0)
        let targetHeight = region?.height ?? (serverInfo?.framebufferHeight ?? 0)

        appendBigEndian(targetX, to: &payload)
        appendBigEndian(targetY, to: &payload)
        appendBigEndian(targetWidth, to: &payload)
        appendBigEndian(targetHeight, to: &payload)

        try await send(payload)
    }


    // MARK: - Private

    private func startConnection(_ connection: NWConnection) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            var didResume = false

            func resumeSuccess() {
                guard !didResume else { return }
                didResume = true
                connection.stateUpdateHandler = nil
                log("NWConnection state ready")
                continuation.resume(returning: ())
            }

            func resumeFailure(_ error: Error) {
                guard !didResume else { return }
                didResume = true
                connection.stateUpdateHandler = nil
                log("NWConnection state failed: \(error)")
                continuation.resume(throwing: error)
            }

            connection.stateUpdateHandler = { [self] state in
                switch state {
                case .ready:
                    resumeSuccess()
                case .failed(let error):
                    resumeFailure(VNCClientError.connectionFailed(error))
                case .cancelled:
                    resumeFailure(VNCClientError.connectionClosed)
                default:
                    log("NWConnection state transition: \(state)")
                    break
                }
            }

            connection.start(queue: queue)
            log("NWConnection started")
        }
    }

    private func performHandshake() async throws -> VNCServerInit {
        guard let connection else {
            throw VNCClientError.connectionFailed(nil)
        }

        let versionData = try await receiveExactly(12)
        guard let serverVersion = String(data: versionData, encoding: .ascii)?.trimmingCharacters(in: .whitespacesAndNewlines),
              serverVersion.hasPrefix("RFB") else {
            throw VNCClientError.handshakeFailed("服务器返回的版本号无效")
        }

        log("Server protocol version: \(serverVersion)")

        try await send(Data(Constants.protocolVersion.utf8))
        log("Sent client protocol version: \(Constants.protocolVersion.trimmingCharacters(in: .whitespacesAndNewlines))")

        let versionComponents = serverVersion.split(separator: " ")
        let versionString = versionComponents.last ?? "003.003"
        let versionNumbers = versionString.split(separator: ".").compactMap { Int($0) }
        let major = versionNumbers.first ?? 3
        let minor = versionNumbers.dropFirst().first ?? 3

        let securityType = try await negotiateSecurity(major: major, minor: minor)
        if securityType != 1 && securityType != 2 && securityType != 30 {
            throw VNCClientError.unsupportedSecurityType(nil)
        }
        log("Negotiated security type: \(securityType)")

        if minor >= 7 {
            try await expectSecurityResult()
        }

        let sharedFlag: UInt8 = (profile?.allowSharedSession ?? false) ? 1 : 0
        log("Sending shared flag: \(sharedFlag)")
        try await send(Data([sharedFlag]))

        return try await receiveServerInit()
    }

    private func negotiateSecurity(major: Int, minor: Int) async throws -> UInt8 {
        switch (major, minor) {
        case (3, let minor) where minor < 7:
            let data = try await receiveExactly(4)
            let securityTypeRaw = data.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
            if securityTypeRaw == 0 {
                let reasonLengthData = try await receiveExactly(4)
                let reasonLength = reasonLengthData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
                let messageData = try await receiveExactly(Int(reasonLength))
                let message = String(data: messageData, encoding: .utf8) ?? "未知原因"
                throw VNCClientError.handshakeFailed(message)
            }
            log("Legacy security type: \(securityTypeRaw)")
            switch securityTypeRaw {
            case 1:
                return 1
            case 2:
                log("Server requested VNC authentication")
                selectedSecurityType = 2
                try await performVNCAuthentication()
                return 2
            case 30:
                log("Server requested Apple Remote Desktop authentication")
                prefersAppleRemoteDesktopCompatibilityEncodings = true
                supportsContinuousUpdates = false
                selectedSecurityType = 30
                try await performAppleRemoteDesktopAuthentication()
                return 30
            default:
                throw unsupportedSecurityTypeError(for: [securityTypeRaw])
            }
        default:
            let numberTypesData = try await receiveExactly(1)
            guard let numberOfTypes = numberTypesData.first, numberOfTypes > 0 else {
                throw VNCClientError.handshakeFailed("服务器未提供可用的安全类型")
            }
            let typesData = try await receiveExactly(Int(numberOfTypes))
            log("Server security types: \(typesData.map { String($0) }.joined(separator: ","))")
            let offeredTypes = typesData.map(UInt32.init)
            let requiresPassword = profile?.requiresPassword ?? false
            let hasUsername = (profile?.username?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false)
            let hasPassword = (profile?.password?.isEmpty == false)

            if hasUsername && hasPassword && typesData.contains(30) {
                log("Selecting security type 30 with username/password")
                prefersAppleRemoteDesktopCompatibilityEncodings = true
                supportsContinuousUpdates = false
                selectedSecurityType = 30
                try await send(Data([30]))
                try await performAppleRemoteDesktopAuthentication()
                return 30
            }

            if (requiresPassword || hasPassword), typesData.contains(2) {
                log("Selecting security type 2 with password")
                selectedSecurityType = 2
                try await send(Data([2]))
                try await performVNCAuthentication()
                return 2
            }

            if typesData.contains(1) {
                log("Selecting security type 1 (none)")
                selectedSecurityType = 1
                try await send(Data([1]))
                return 1
            }

            if typesData.contains(2) {
                guard hasPassword else {
                    throw VNCClientError.authenticationRequired(nil)
                }
                log("Fallback to security type 2 with provided password")
                selectedSecurityType = 2
                try await send(Data([2]))
                try await performVNCAuthentication()
                return 2
            }

            if typesData.contains(30) {
                throw VNCClientError.authenticationRequired(
                    "该 macOS 屏幕共享服务器需要用户名和密码认证。请在连接设置中填写 macOS 用户名和密码后重试。"
                )
            }

            throw unsupportedSecurityTypeError(for: offeredTypes)
        }
    }

    private func unsupportedSecurityTypeError(for offeredTypes: [UInt32]) -> VNCClientError {
        let offered = VNCSecurityType.describeList(offeredTypes)

        if offeredTypes.contains(19) {
            return .unsupportedSecurityType(
                "服务端提供了 \(offered)。当前客户端只实现了 None(1) 和 VNCAuth(2)，尚未实现 VeNCrypt(19) 及其 TLSVnc/TLSPlain/X509Vnc 等扩展认证"
            )
        }

        if offeredTypes.contains(18) {
            return .unsupportedSecurityType(
                "服务端提供了 \(offered)。当前客户端尚未实现 RFB 原生 TLS 安全类型 TLS(18)"
            )
        }

        if offeredTypes.contains(where: { (30...36).contains(Int($0)) }) {
            if offeredTypes.contains(30) {
                return .unsupportedSecurityType(
                    "服务端提供了 \(offered)。当前客户端已支持 Apple Remote Desktop 的基础 Diffie-Hellman 认证 Type30(30)，其余 Apple 私有扩展类型暂未实现。"
                )
            }

            return .unsupportedSecurityType(
                "服务端提供了 \(offered)。这些属于 Apple/macOS 屏幕共享的私有认证类型，当前客户端尚未实现。"
            )
        }

        return .unsupportedSecurityType(
            "服务端提供了 \(offered)，当前客户端仅支持 None(1) 和 VNCAuth(2)"
        )
    }

    private func performVNCAuthentication() async throws {
        guard let password = profile?.password, !password.isEmpty else {
            throw VNCClientError.authenticationRequired(nil)
        }
        log("Waiting for authentication challenge")
        let challenge = try await receiveExactly(16)
        let response: Data
        do {
            response = try VNCAuthentication.makeResponse(password: password, challenge: challenge)
        } catch {
            throw VNCClientError.protocolViolation("认证数据解析失败")
        }
        log("Sending authentication response")
        try await send(response)
    }

    private func performAppleRemoteDesktopAuthentication() async throws {
        guard let profile else {
            throw VNCClientError.authenticationRequired("缺少连接配置，无法完成 Apple 远程桌面认证")
        }

        let username = profile.username?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard username.isEmpty == false,
              let password = profile.password,
              password.isEmpty == false else {
            throw VNCClientError.authenticationRequired(
                "该 macOS 屏幕共享服务器需要用户名和密码认证。请在连接设置中填写 macOS 用户名和密码后重试。"
            )
        }

        let generator = try await receiveExactly(2)
        let keySizeData = try await receiveExactly(2)
        let keySize = Int(keySizeData.withUnsafeBytes { $0.load(as: UInt16.self).bigEndian })
        guard keySize > 0, keySize <= 512 else {
            throw VNCClientError.protocolViolation("Apple 远程桌面认证参数异常: keySize=\(keySize)")
        }
        print("[VNCAuth] AppleRemoteDesktop(30) username=\(username) keySize=\(keySize)")

        let prime = try await receiveExactly(keySize)
        let peerKey = try await receiveExactly(keySize)
        guard let challenge = VNCAppleRemoteDesktopAuthentication.Challenge(
            generator: generator,
            keySize: keySize,
            prime: prime,
            peerKey: peerKey
        ) else {
            throw VNCClientError.protocolViolation("Apple 远程桌面认证参数格式无效")
        }

        let response: VNCAppleRemoteDesktopAuthentication.Response
        let responseStart = CFAbsoluteTimeGetCurrent()
        do {
            response = try VNCAppleRemoteDesktopAuthentication.makeResponse(
                username: username,
                password: password,
                challenge: challenge,
                sharedSecretMode: appleARDSharedSecretMode
            )
        } catch {
            throw VNCClientError.protocolViolation("Apple 远程桌面认证数据构造失败")
        }

        let responseElapsedMs = Int((CFAbsoluteTimeGetCurrent() - responseStart) * 1000)
        print("[VNCAuth] AppleRemoteDesktop(30) response cipher=\(response.cipherText.count) publicKey=\(response.publicKey.count) mode=\(appleARDSharedSecretMode.rawValue) elapsedMs=\(responseElapsedMs)")
        try await send(response.cipherText)
        try await send(response.publicKey)
    }

    private func expectSecurityResult() async throws {
        let resultData = try await receiveExactly(4)
        let result = resultData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
        guard result == 0 else {
            let messageLengthData = try await receiveExactly(4)
            let messageLength = messageLengthData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
            let messageData = try await receiveExactly(Int(messageLength))
            let message = String(data: messageData, encoding: .utf8) ?? "服务器拒绝连接"
            print("[VNCAuth] SecurityResult failed code=\(result) message=\(message)")
            throw VNCClientError.handshakeFailed(message)
        }
        log("Security result accepted")
    }

    private func receiveServerInit() async throws -> VNCServerInit {
        log("Waiting for ServerInit header")
        let headerData = try await receiveExactly(24)
        log("ServerInit header length=\(headerData.count) bytes: \(headerData.map { String(format: "%02X", $0) }.joined(separator: " "))")
        var mutable = headerData
        guard let width = mutable.consumeUInt16(),
              let height = mutable.consumeUInt16() else {
            throw VNCClientError.protocolViolation("无法解析帧缓冲尺寸")
        }
        log("Server framebuffer size \(width)x\(height)")

        guard let pixelBytes = mutable.consume(count: 16) else {
            throw VNCClientError.protocolViolation("无法解析像素格式")
        }
        _ = try decodePixelFormat(from: pixelBytes) // 记录服务器提供的格式，后续使用客户端偏好格式

        guard let nameLength = mutable.consumeUInt32() else {
            throw VNCClientError.protocolViolation("无法解析桌面名称长度")
        }
        guard nameLength < 1_048_576 else {
            throw VNCClientError.protocolViolation("桌面名称长度异常: \(nameLength)")
        }
        log("Desktop name length=\(nameLength)")
        let nameData = try await receiveExactly(Int(nameLength))
        log("Desktop name data length=\(nameData.count)")
        let name = String(data: nameData, encoding: .utf8) ?? "Unnamed"
        log("Server desktop name: \(name)")

        try await sendSetPixelFormat()
        try await sendSetEncodings()
        let negotiatedFormat = VNCPixelFormat.clientPreferred

        return VNCServerInit(
            framebufferWidth: width,
            framebufferHeight: height,
            pixelFormat: negotiatedFormat,
            desktopName: name
        )
    }

    private func messageLoop() async throws {
        guard connection != nil else { throw VNCClientError.connectionClosed }
        while !Task.isCancelled && !isCancelled {
            let messageTypeData = try await receiveExactly(1)
            guard let messageType = messageTypeData.first else { throw VNCClientError.protocolViolation("缺少消息类型") }
            switch messageType {
            case 0:
                try await handleFramebufferUpdate()
            case 2:
                continue
            case 3: // ServerCutText
                _ = try await receiveExactly(3) // padding
                let lengthData = try await receiveExactly(4)
                let length = lengthData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
                guard length < 16_777_216 else {
                    throw VNCClientError.protocolViolation("剪贴板数据过大: \(length)")
                }
                let textData = try await receiveExactly(Int(length))
                handleServerCutText(data: textData)
            default:
                throw VNCClientError.protocolViolation("暂不支持的消息类型: \(messageType)")
            }
        }
    }

    private func handleServerCutText(data: Data) {
        guard !data.isEmpty else { return }
        let clipboardText: String
        if let utf8 = String(data: data, encoding: .utf8) {
            clipboardText = utf8
        } else if let latin = String(data: data, encoding: .isoLatin1) {
            clipboardText = latin
        } else {
            clipboardText = String(decoding: data, as: Unicode.UTF8.self)
        }
        guard clipboardText.isEmpty == false else { return }
        clipboardContinuation?.yield(clipboardText)
    }

    private func handleFramebufferUpdate() async throws {
        _ = try await receiveExactly(1) // padding
        let numberRectsData = try await receiveExactly(2)
        let numberRects = numberRectsData.withUnsafeBytes { $0.load(as: UInt16.self).bigEndian }

        guard numberRects > 0 else {
            try await sendFramebufferUpdateRequest(incremental: true)
            return
        }

        log("Framebuffer update contains \(numberRects) rects")

        for _ in 0..<numberRects {
            let rectHeader = try await receiveExactly(12)
            var dataCopy = rectHeader
            guard let x = dataCopy.consumeUInt16(),
                  let y = dataCopy.consumeUInt16(),
                  let width = dataCopy.consumeUInt16(),
                  let height = dataCopy.consumeUInt16(),
                  let encoding = dataCopy.consumeInt32() else {
                throw VNCClientError.protocolViolation("帧更新消息格式错误")
            }

            let rect = VNCFramebufferUpdateRect(x: x, y: y, width: width, height: height, encoding: encoding)
            logEncoding(rect)
            switch rect.encoding {
            case 0: // Raw
                recordPotentialDisplayRect(rect)
                log("Handling raw rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleRawEncoding(rect: rect)
            case 1: // CopyRect
                log("Handling copyrect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleCopyRect(rect: rect)
            case 6: // Zlib
                recordPotentialDisplayRect(rect)
                log("Handling zlib rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleZlibEncoding(rect: rect)
            case 7: // Tight
                recordPotentialDisplayRect(rect)
                log("Handling tight rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleTightEncoding(rect: rect)
            case 16: // ZRLE
                recordPotentialDisplayRect(rect)
                log("Handling zrle rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleZRLEEncoding(rect: rect)
            case Int32(bitPattern: 0xFFFFFEC6):
                log("Handling cursor shape update w=\(rect.width) h=\(rect.height)")
                try await handleCursorShape(rect: rect)
            case Int32(bitPattern: 0xFFFFFF21),
                 Int32(bitPattern: 0xFFFFFEFF),
                 Int32(bitPattern: 0xFFFFFECC),
                 Int32(bitPattern: 0xFFFFFEFE):
                try await handleDesktopSize(rect: rect)
            case Int32(bitPattern: 0xFFFFFEC7):
                log("Received ContinuousUpdates ack for region x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
            default:
                throw VNCClientError.protocolViolation("暂不支持的编码: \(rect.encoding)")
            }
        }

        flushPendingDisplayCandidates()

        let publishedImage: CGImage?
        if let region = updateRegion {
            publishedImage = framebuffer?.makeImage(
                croppingTo: CGRect(
                    x: Int(region.x),
                    y: Int(region.y),
                    width: Int(region.width),
                    height: Int(region.height)
                )
            )
        } else {
            publishedImage = framebuffer?.makeImage()
        }

        if let image = publishedImage {
            let frame = VNCFrame(image: image, timestamp: Date())
            latestFrame = frame
            framesContinuation?.yield(frame)
            log("Delivered frame at \(frame.timestamp)")
        }

        if needsFullFramebufferRefresh {
            needsFullFramebufferRefresh = false
            try await sendFramebufferUpdateRequest(incremental: false)
            log("Requested full framebuffer update after resize")
        } else {
            try await sendFramebufferUpdateRequest(incremental: true)
            log("Requested incremental framebuffer update")
        }
    }

    private func decodePixelFormat(from data: Data) throws -> VNCPixelFormat {
        var mutable = data
        guard let bitsPerPixel = mutable.consumeUInt8(),
              let depth = mutable.consumeUInt8(),
              let bigEndian = mutable.consumeUInt8(),
              let trueColour = mutable.consumeUInt8(),
              let redMax = mutable.consumeUInt16(),
              let greenMax = mutable.consumeUInt16(),
              let blueMax = mutable.consumeUInt16(),
              let redShift = mutable.consumeUInt8(),
              let greenShift = mutable.consumeUInt8(),
              let blueShift = mutable.consumeUInt8() else {
            throw VNCClientError.protocolViolation("像素格式解析失败")
        }
        let padding0 = mutable.consumeUInt8() ?? 0
        let padding1 = mutable.consumeUInt8() ?? 0
        let padding2 = mutable.consumeUInt8() ?? 0

        return VNCPixelFormat(
            bitsPerPixel: bitsPerPixel,
            depth: depth,
            bigEndianFlag: bigEndian,
            trueColourFlag: trueColour,
            redMax: redMax,
            greenMax: greenMax,
            blueMax: blueMax,
            redShift: redShift,
            greenShift: greenShift,
            blueShift: blueShift,
            padding: (padding0, padding1, padding2)
        )
    }

    private func sendSetPixelFormat() async throws {
        var payload = Data()
        payload.append(0)
        payload.append(contentsOf: [0, 0, 0]) // padding
        payload.append(VNCPixelFormat.clientPreferred.encode())
        try await send(payload)
    }

    private func sendSetEncodings() async throws {
        let configuredEncodings = profile?.preferredEncodings ?? []
        var encodings = configuredEncodings
        if encodings.isEmpty {
            encodings = [Int32(0)]
        }

        if prefersAppleRemoteDesktopCompatibilityEncodings {
            encodings.removeAll { $0 == 16 }
            if encodings.isEmpty {
                encodings = [Int32(7), Int32(6), Int32(1), Int32(0)]
            }
        }

        let pseudoEncodings: [Int32] = [
            Int32(bitPattern: 0xFFFFFF21), // DesktopSize (-223)
            Int32(bitPattern: 0xFFFFFEFF), // DesktopSize legacy (-257)
            Int32(bitPattern: 0xFFFFFECC), // ExtendedDesktopSize (-308)
            Int32(bitPattern: 0xFFFFFEFE), // ExtendedDesktopSize legacy (-258)
            Int32(bitPattern: 0xFFFFFEC6), // CursorWithAlpha (-314)
            Int32(bitPattern: 0xFFFFFEC8)  // Fence (-312)
        ]

        if supportsContinuousUpdates {
            let continuousEncoding = Int32(bitPattern: 0xFFFFFEC7)
            if !encodings.contains(continuousEncoding) {
                encodings.append(continuousEncoding)
            }
        }

        if prefersAppleRemoteDesktopCompatibilityEncodings {
            encodings.removeAll { encoding in
                encoding == Int32(bitPattern: 0xFFFFFEC7) || encoding == Int32(bitPattern: 0xFFFFFEC8)
            }
        }

        let disabledPseudoEncodings: Set<Int32> = prefersAppleRemoteDesktopCompatibilityEncodings
            ? [Int32(bitPattern: 0xFFFFFEC7), Int32(bitPattern: 0xFFFFFEC8)]
            : []

        for pseudo in pseudoEncodings where !encodings.contains(pseudo) && !disabledPseudoEncodings.contains(pseudo) {
            encodings.append(pseudo)
        }
        print("[VNCEncodings] advertising=\(encodings.map { VNCEncodingType.name(for: $0) + "(\($0))" }.joined(separator: ", "))")
        var payload = Data()
        payload.append(2)
        payload.append(0)
        appendBigEndian(UInt16(encodings.count), to: &payload)
        for encoding in encodings {
            appendBigEndian(UInt32(bitPattern: encoding), to: &payload)
        }
        try await send(payload)
    }


    func receiveExactly(_ length: Int) async throws -> Data {
        var buffer = Data()
        buffer.reserveCapacity(length)
        while buffer.count < length {
            let chunk = try await receive(max: length - buffer.count)
            log("receiveExactly chunk size=\(chunk.count) target=\(length)")
            if chunk.isEmpty {
                throw VNCClientError.connectionClosed
            }
            buffer.append(chunk)
        }
        return buffer
    }

    private func receive(max length: Int) async throws -> Data {
        guard let connection else { throw VNCClientError.connectionClosed }
        return try await withCheckedThrowingContinuation { continuation in
            connection.receive(minimumIncompleteLength: 1, maximumLength: length) { data, _, isComplete, error in
                if let data, !data.isEmpty {
                    self.log("NWConnection receive delivered \(data.count) bytes (isComplete=\(isComplete))")
                } else {
                    self.log("NWConnection receive delivered no data (isComplete=\(isComplete))")
                }
                if let error {
                    continuation.resume(throwing: error)
                } else if let data, !data.isEmpty {
                    continuation.resume(returning: data)
                } else {
                    continuation.resume(throwing: VNCClientError.connectionClosed)
                }
            }
        }
    }

    private func send(_ data: Data) async throws {
        guard let connection else { throw VNCClientError.connectionClosed }
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: data, completion: .contentProcessed { error in
                if let error {
                    continuation.resume(throwing: error)
                } else {
                    continuation.resume()
                }
            })
        }
    }

    private func finishWithError(_ error: Error) async {
        framesContinuation?.finish(throwing: error)
        framesContinuation = nil
        displayContinuation?.finish()
        displayContinuation = nil
        cursorContinuation?.finish()
        cursorContinuation = nil
        clipboardContinuation?.finish()
        clipboardContinuation = nil
        connection?.cancel()
        connection = nil
        framebuffer = nil
        connectionState = .disconnected
        latestFrame = nil
        latestCursorShape = nil
        displays = []
        updateRegion = nil
        needsFullFramebufferRefresh = false
        continuousUpdatesRegion = nil
        supportsContinuousUpdates = profile?.allowContinuousUpdates ?? false
        inferredDisplayCandidates = [:]
        hasExplicitDisplayLayout = false
        tightDecoder = VNCTightDecoder()
        zrleDecoder = VNCZRLEDecoder()
        log("Finished with error: \(error)")
    }

    private func shouldRetryAppleARDAuthentication(after error: Error) -> Bool {
        guard selectedSecurityType == 30 else { return false }
        guard let clientError = error as? VNCClientError else { return false }
        guard case .handshakeFailed(let message) = clientError else { return false }
        return message.localizedCaseInsensitiveContains("authentication or authorization failure")
    }

    private func preferredAppleARDSharedSecretModes(for profile: VNCConnectionProfile) -> [VNCAppleRemoteDesktopAuthentication.SharedSecretMode] {
        let key = Self.appleARDSharedSecretModeDefaultsKey(for: profile)
        let storedValue = UserDefaults.standard.string(forKey: key)
        let storedMode = storedValue.flatMap(VNCAppleRemoteDesktopAuthentication.SharedSecretMode.init(rawValue:))

        let preferred = storedMode ?? .fixedWidth
        switch preferred {
        case .fixedWidth:
            return [.fixedWidth, .minimal]
        case .minimal:
            return [.minimal, .fixedWidth]
        }
    }

    private func persistAppleARDSharedSecretMode(_ mode: VNCAppleRemoteDesktopAuthentication.SharedSecretMode, for profile: VNCConnectionProfile) {
        let key = Self.appleARDSharedSecretModeDefaultsKey(for: profile)
        UserDefaults.standard.set(mode.rawValue, forKey: key)
    }

    nonisolated private static func appleARDSharedSecretModeDefaultsKey(for profile: VNCConnectionProfile) -> String {
        "\(Constants.ardSharedSecretModeDefaultsKeyPrefix)\(profile.host.lowercased()):\(profile.port)"
    }

    private func resetConnectionForRetry() async {
        receiveTask?.cancel()
        receiveTask = nil
        connection?.cancel()
        connection = nil
        framebuffer = nil
        serverInfo = nil
        latestFrame = nil
        latestCursorShape = nil
        displays = []
        updateRegion = nil
        needsFullFramebufferRefresh = false
        continuousUpdatesRegion = nil
        selectedSecurityType = nil
        supportsContinuousUpdates = profile?.allowContinuousUpdates ?? false
        inferredDisplayCandidates = [:]
        hasExplicitDisplayLayout = false
        prefersAppleRemoteDesktopCompatibilityEncodings = false
        zlibDecoder = VNCZlibDecoder()
        tightDecoder = VNCTightDecoder()
        zrleDecoder = VNCZRLEDecoder()
        connectionState = .disconnected
    }

    private func recordPotentialDisplayRect(_ rect: VNCFramebufferUpdateRect) {
        guard prefersAppleRemoteDesktopCompatibilityEncodings,
              hasExplicitDisplayLayout == false else { return }
        guard let info = serverInfo else { return }

        let fullWidth = Int(info.framebufferWidth)
        let fullHeight = Int(info.framebufferHeight)
        guard fullWidth > 0, fullHeight > 0 else { return }

        let candidate = DisplayLayoutCandidate(
            x: Int(rect.x),
            y: Int(rect.y),
            width: Int(rect.width),
            height: Int(rect.height)
        )

        let fullFrame = CGRect(x: 0, y: 0, width: fullWidth, height: fullHeight)
        let candidateFrame = candidate.frame

        guard candidate.width >= 1024, candidate.height >= 768 else { return }
        guard candidateFrame != fullFrame else { return }
        guard fullFrame.contains(candidateFrame) else { return }

        let fullArea = fullWidth * fullHeight
        let candidateArea = candidate.width * candidate.height
        guard fullArea > 0, candidateArea * 4 >= fullArea else { return }
        guard touchesOuterBounds(candidateFrame, inside: fullFrame) else { return }

        inferredDisplayCandidates[candidate, default: 0] += 1
    }

    private func touchesOuterBounds(_ frame: CGRect, inside fullFrame: CGRect) -> Bool {
        frame.minX <= fullFrame.minX ||
        frame.minY <= fullFrame.minY ||
        frame.maxX >= fullFrame.maxX ||
        frame.maxY >= fullFrame.maxY
    }

    private func flushPendingDisplayCandidates() {
        guard prefersAppleRemoteDesktopCompatibilityEncodings, hasExplicitDisplayLayout == false else {
            return
        }
        // Already published — stop checking
        guard displays.count < 2 else { return }

        let allCandidates = inferredDisplayCandidates
            .map(\.key)
            .sorted {
                if $0.y == $1.y { return $0.x < $1.x }
                return $0.y < $1.y
            }

        guard allCandidates.count >= 2 else { return }

        let nonOverlapping = filterNonOverlapping(allCandidates)
        guard nonOverlapping.count >= 2 else { return }

        guard let info = serverInfo else { return }
        let desktopArea = Int(info.framebufferWidth) * Int(info.framebufferHeight)
        let inferredArea = nonOverlapping.reduce(0) { $0 + ($1.width * $1.height) }
        guard desktopArea > 0, inferredArea * 100 >= desktopArea * 75 else { return }

        publishInferredDisplays(from: nonOverlapping)
    }

    private func filterNonOverlapping(_ candidates: [DisplayLayoutCandidate]) -> [DisplayLayoutCandidate] {
        candidates.reduce(into: [DisplayLayoutCandidate]()) { result, candidate in
            let overlapsExisting = result.contains { existing in
                let intersection = existing.frame.intersection(candidate.frame)
                guard intersection.isNull == false else { return false }
                let intersectionArea = intersection.width * intersection.height
                let minArea = min(
                    existing.frame.width * existing.frame.height,
                    candidate.frame.width * candidate.frame.height
                )
                return minArea > 0 && intersectionArea / minArea > 0.1
            }
            if !overlapsExisting {
                result.append(candidate)
            }
        }
    }

    private func publishInferredDisplays(from candidates: [DisplayLayoutCandidate]) {
        // Find the largest display — most likely the macOS primary
        let largestArea = candidates.map { $0.width * $0.height }.max() ?? 0

        // Sort: primary (largest) first, then by position
        let sorted = candidates.sorted { lhs, rhs in
            let lhsArea = lhs.width * lhs.height
            let rhsArea = rhs.width * rhs.height
            let lhsIsPrimary = lhsArea == largestArea
            let rhsIsPrimary = rhsArea == largestArea
            if lhsIsPrimary != rhsIsPrimary { return lhsIsPrimary }
            if lhs.y != rhs.y { return lhs.y < rhs.y }
            return lhs.x < rhs.x
        }

        let inferredDisplays = sorted.enumerated().map { index, candidate in
            let isPrimary = (candidate.width * candidate.height) == largestArea
            return VNCDisplay(
                id: UInt32(index + 1),
                x: candidate.x,
                y: candidate.y,
                width: candidate.width,
                height: candidate.height,
                flags: isPrimary ? 1 : 0
            )
        }

        guard displays != inferredDisplays else { return }
        displays = inferredDisplays
        displayContinuation?.yield(inferredDisplays)
        print("[VNCDisplay] inferred \(inferredDisplays.count) displays from framebuffer rects: \(inferredDisplays.map { "#\($0.id)=\($0.x),\($0.y) \($0.width)x\($0.height)" }.joined(separator: " | "))")
    }

    func markExplicitDisplayLayoutReceived() {
        hasExplicitDisplayLayout = true
        inferredDisplayCandidates = [:]
    }

    private func region(for display: VNCDisplay) -> FrameUpdateRegion? {
        let originX = max(0, display.x)
        let originY = max(0, display.y)
        let width = max(0, display.width)
        let height = max(0, display.height)

        guard width > 0, height > 0 else { return nil }

        return FrameUpdateRegion(
            x: UInt16(clamping: originX),
            y: UInt16(clamping: originY),
            width: UInt16(clamping: width),
            height: UInt16(clamping: height)
        )
    }

    private func primaryDisplayRegion() -> FrameUpdateRegion? {
        let targetDisplay = displays.first(where: { $0.isPrimary }) ?? displays.first
        guard let display = targetDisplay else { return nil }
        return region(for: display)
    }

    func subscribeToPrimaryDisplay() async {
        if prefersAppleRemoteDesktopCompatibilityEncodings {
            updateRegion = nil
            log("Apple ARD compatibility mode: keeping full-desktop subscription for primary display")
            return
        }
        if let region = primaryDisplayRegion() {
            log("Auto-subscribing to primary display region x=\(region.x) y=\(region.y) w=\(region.width) h=\(region.height)")
            await updateSubscription(to: region, source: "primary-auto")
        } else {
            log("Primary display not identified; subscribing to entire desktop")
            await updateSubscription(to: nil, source: "primary-auto")
        }
    }

    func setDisplaySubscription(displayID: UInt32?) async {
        if prefersAppleRemoteDesktopCompatibilityEncodings {
            updateRegion = nil
            log("Apple ARD compatibility mode: ignoring server-side display selection displayID=\(displayID.map(String.init) ?? "nil")")
            return
        }
        if let id = displayID,
           let display = displays.first(where: { $0.id == id }),
           let region = region(for: display) {
            log("Applying subscription for display id=\(id) region x=\(region.x) y=\(region.y) w=\(region.width) h=\(region.height)")
            await updateSubscription(to: region, source: "user-selection")
        } else if displayID != nil {
            log("Requested subscription for unknown display id=\(displayID ?? 0); falling back to primary")
            await subscribeToPrimaryDisplay()
        } else {
            log("Subscribing to entire desktop")
            await updateSubscription(to: nil, source: "entire-desktop")
        }
    }

    private func makeConnectionParameters(for profile: VNCConnectionProfile) -> NWParameters {
        guard profile.useTLS else { return .tcp }

        let tlsOptions = NWProtocolTLS.Options()
        sec_protocol_options_set_min_tls_protocol_version(tlsOptions.securityProtocolOptions, .TLSv12)

        let parameters = NWParameters(tls: tlsOptions, tcp: NWProtocolTCP.Options())
        parameters.allowLocalEndpointReuse = true
        return parameters
    }
}
