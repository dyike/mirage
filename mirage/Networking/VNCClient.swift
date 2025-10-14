import Foundation
import Network
import CoreGraphics

actor VNCClient {
    private enum Constants {
        static let protocolVersion = "RFB 003.008\n"
    }

    enum ConnectionState {
        case idle
        case connecting
        case connected(VNCServerInit)
        case disconnecting
        case disconnected
    }

    private var connection: NWConnection?
    private var framebuffer: VNCFramebuffer?
    private var connectionState: ConnectionState = .idle
    private var framesContinuation: AsyncThrowingStream<VNCFrame, Error>.Continuation?
    private var displays: [VNCDisplay] = []
    private var displayContinuation: AsyncStream<[VNCDisplay]>.Continuation?
    private var receiveTask: Task<Void, Never>?
    private var profile: VNCConnectionProfile?
    private var serverInfo: VNCServerInit?
    private var isCancelled = false
    private var updateRegion: FrameUpdateRegion?
    private var tightDecoder = VNCTightDecoder()

    private let queue = DispatchQueue(label: "com.mirage.vnc.connection", qos: .userInitiated)

    private(set) var latestFrame: VNCFrame?

    private struct FrameUpdateRegion {
        let x: UInt16
        let y: UInt16
        let width: UInt16
        let height: UInt16
    }

    nonisolated private func log(_ message: String) {
        print("[VNCClient] \(message)")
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

        isCancelled = false
        connectionState = .connecting
        self.profile = profile
        log("Creating NWConnection")

        let nwConnection = NWConnection(
            host: NWEndpoint.Host(profile.host),
            port: NWEndpoint.Port(rawValue: profile.port) ?? NWEndpoint.Port(rawValue: 5900)!,
            using: .tcp
        )
        connection = nwConnection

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

        return serverInit
    }

    func disconnect() async {
        log("Disconnect requested")
        isCancelled = true
        connectionState = .disconnecting
        receiveTask?.cancel()
        receiveTask = nil
        connection?.cancel()
        connection = nil
        framesContinuation?.finish()
        framesContinuation = nil
        displays = []
        displayContinuation?.finish()
        displayContinuation = nil
        framebuffer = nil
        serverInfo = nil
        profile = nil
        latestFrame = nil
        tightDecoder = VNCTightDecoder()
        updateRegion = nil
        connectionState = .disconnected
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

    func sendFramebufferUpdateRequest(incremental: Bool, x: UInt16 = 0, y: UInt16 = 0, width: UInt16? = nil, height: UInt16? = nil) async throws {
        guard let serverInfo else { return }

        var regionX = x
        var regionY = y
        var regionWidth = width ?? serverInfo.framebufferWidth
        var regionHeight = height ?? serverInfo.framebufferHeight

        if incremental,
           width == nil,
           height == nil,
           x == 0,
           y == 0,
           let storedRegion = updateRegion {
            regionX = storedRegion.x
            regionY = storedRegion.y
            regionWidth = storedRegion.width
            regionHeight = storedRegion.height
        }

        if !incremental {
            if regionX == 0,
               regionY == 0,
               regionWidth == serverInfo.framebufferWidth,
               regionHeight == serverInfo.framebufferHeight {
                updateRegion = nil
            } else {
                updateRegion = FrameUpdateRegion(
                    x: regionX,
                    y: regionY,
                    width: regionWidth,
                    height: regionHeight
                )
            }
        }

        var payload = Data()
        payload.append(3)
        payload.append(incremental ? 1 : 0)
        appendBigEndian(regionX, to: &payload)
        appendBigEndian(regionY, to: &payload)
        appendBigEndian(regionWidth, to: &payload)
        appendBigEndian(regionHeight, to: &payload)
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
        if securityType != 1 && securityType != 2 {
            throw VNCClientError.unsupportedSecurityType
        }
        log("Negotiated security type: \(securityType)")

        if minor >= 7 {
            try await expectSecurityResult()
        }

        try await send(Data([1])) // shared flag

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
                try await performVNCAuthentication()
                return 2
            default:
                throw VNCClientError.unsupportedSecurityType
            }
        default:
            let numberTypesData = try await receiveExactly(1)
            guard let numberOfTypes = numberTypesData.first, numberOfTypes > 0 else {
                throw VNCClientError.handshakeFailed("服务器未提供可用的安全类型")
            }
            let typesData = try await receiveExactly(Int(numberOfTypes))
            log("Server security types: \(typesData.map { String($0) }.joined(separator: ","))")
            let requiresPassword = profile?.requiresPassword ?? false
            let hasPassword = (profile?.password?.isEmpty == false)

            if (requiresPassword || hasPassword), typesData.contains(2) {
                log("Selecting security type 2 with password")
                try await send(Data([2]))
                try await performVNCAuthentication()
                return 2
            }

            if typesData.contains(1) {
                log("Selecting security type 1 (none)")
                try await send(Data([1]))
                return 1
            }

            if typesData.contains(2) {
                guard hasPassword else {
                    throw VNCClientError.authenticationRequired
                }
                log("Fallback to security type 2 with provided password")
                try await send(Data([2]))
                try await performVNCAuthentication()
                return 2
            }

            throw VNCClientError.unsupportedSecurityType
        }
    }

    private func performVNCAuthentication() async throws {
        guard let password = profile?.password, !password.isEmpty else {
            throw VNCClientError.authenticationRequired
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

    private func expectSecurityResult() async throws {
        let resultData = try await receiveExactly(4)
        let result = resultData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
        guard result == 0 else {
            let messageLengthData = try await receiveExactly(4)
            let messageLength = messageLengthData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
            let messageData = try await receiveExactly(Int(messageLength))
            let message = String(data: messageData, encoding: .utf8) ?? "服务器拒绝连接"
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
                _ = try await receiveExactly(Int(length))
            default:
                throw VNCClientError.protocolViolation("暂不支持的消息类型: \(messageType)")
            }
        }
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
            switch rect.encoding {
            case 0: // Raw
                log("Handling raw rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleRawEncoding(rect: rect)
            case 7: // Tight
                log("Handling tight rect x=\(rect.x) y=\(rect.y) w=\(rect.width) h=\(rect.height)")
                try await handleTightEncoding(rect: rect)
            case Int32(bitPattern: 0xFFFFFEFF), Int32(bitPattern: 0xFFFFFEFE):
                try await handleDesktopSize(rect: rect)
            default:
                throw VNCClientError.protocolViolation("暂不支持的编码: \(rect.encoding)")
            }
        }

        if let image = framebuffer?.makeImage() {
            let frame = VNCFrame(image: image, timestamp: Date())
            latestFrame = frame
            framesContinuation?.yield(frame)
            log("Delivered frame at \(frame.timestamp)")
        }

        try await sendFramebufferUpdateRequest(incremental: true)
        log("Requested incremental framebuffer update")
    }

    private func handleRawEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { throw VNCClientError.protocolViolation("尚未初始化帧缓冲") }
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel
        let bytesToRead = Int(rect.width) * Int(rect.height) * bytesPerPixel
        let payload = try await receiveExactly(bytesToRead)
        framebuffer.update(rect: rect, payload: payload)
    }

    private func handleTightEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { throw VNCClientError.protocolViolation("尚未初始化帧缓冲") }
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel

        let controlByte = try await receiveExactly(1)[0]
        let streamId = Int(controlByte & 0x0F)
        if (controlByte & 0x80) != 0 {
            tightDecoder.resetStream(id: streamId)
        }

        if (controlByte & 0x40) != 0 {
            if (controlByte & 0x01) != 0 {
                // Fill rectangle with solid color
                let colorBytes = try await receiveExactly(bytesPerPixel)
                framebuffer.fill(rect: rect, with: colorBytes)
                return
            } else {
                throw VNCClientError.protocolViolation("Tight 特殊子编码暂不支持")
            }
        }

        if (controlByte & 0x20) != 0 {
            let filter = try await receiveExactly(1)[0]
            guard filter == 0 else {
                throw VNCClientError.protocolViolation("Tight 滤镜 \(filter) 暂未实现")
            }
        }

        let compressedSize = try await readCompactLength()
        let compressedData = try await receiveExactly(compressedSize)
        let expectedSize = Int(rect.width) * Int(rect.height) * bytesPerPixel

        let decompressed = try tightDecoder.decompress(streamId: streamId, data: compressedData, expectedSize: expectedSize)
        framebuffer.update(rect: rect, payload: decompressed)
    }

    private func handleDesktopSize(rect: VNCFramebufferUpdateRect) async throws {
        log("Handling desktop size update")
        let header = try await receiveExactly(4)
        log("Desktop size raw header bytes: \(header.map { String(format: "%02X", $0) }.joined(separator: " "))")
        var headerCopy = header
        guard let screenCount = headerCopy.consumeUInt16() else {
            throw VNCClientError.protocolViolation("无法解析显示器数量")
        }
        _ = headerCopy.consumeUInt16() // padding
        log("Desktop size reports \(screenCount) displays")

        var newDisplays: [VNCDisplay] = []
        for index in 0..<screenCount {
            let entry = try await receiveExactly(16)
            var entryCopy = entry
            guard let identifier = entryCopy.consumeUInt32(),
                  let xRaw = entryCopy.consumeInt16(),
                  let yRaw = entryCopy.consumeInt16(),
                  let width = entryCopy.consumeUInt16(),
                  let height = entryCopy.consumeUInt16(),
                  let flags = entryCopy.consumeUInt32() else {
                continue
            }

            let display = VNCDisplay(
                id: identifier,
                x: Int(xRaw),
                y: Int(yRaw),
                width: Int(width),
                height: Int(height),
                flags: flags
            )
            newDisplays.append(display)
            log("Display #\(index + 1): id=\(identifier) origin=(\(xRaw),\(yRaw)) size=\(width)x\(height) flags=0x\(String(flags, radix: 16))")
        }

        if newDisplays.count > 1 {
            newDisplays.sort { lhs, rhs in
                if lhs.y == rhs.y {
                    return lhs.x < rhs.x
                }
                return lhs.y < rhs.y
            }
        }

        if newDisplays.isEmpty {
            let fallback = VNCDisplay(
                id: 0,
                x: Int(rect.x),
                y: Int(rect.y),
                width: Int(rect.width),
                height: Int(rect.height),
                flags: 0
            )
            newDisplays = [fallback]
        }

        displays = newDisplays
        displayContinuation?.yield(newDisplays)

        if let existingInfo = serverInfo {
            let updatedInfo = VNCServerInit(
                framebufferWidth: rect.width,
                framebufferHeight: rect.height,
                pixelFormat: existingInfo.pixelFormat,
                desktopName: existingInfo.desktopName
            )
            serverInfo = updatedInfo
        }

        if framebuffer == nil || framebuffer?.width != Int(rect.width) || framebuffer?.height != Int(rect.height) {
            let pixelFormat = framebuffer?.pixelFormat ?? VNCPixelFormat.clientPreferred
            framebuffer = VNCFramebuffer(
                width: Int(rect.width),
                height: Int(rect.height),
                pixelFormat: pixelFormat
            )
            latestFrame = nil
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

        let pseudoEncodings: [Int32] = [
            Int32(bitPattern: 0xFFFFFEFF), // DesktopSize
            Int32(bitPattern: 0xFFFFFEFE)  // ExtendedDesktopSize
        ]
        for pseudo in pseudoEncodings where !encodings.contains(pseudo) {
            encodings.append(pseudo)
        }
        var payload = Data()
        payload.append(2)
        payload.append(0)
        appendBigEndian(UInt16(encodings.count), to: &payload)
        for encoding in encodings {
            appendBigEndian(UInt32(bitPattern: encoding), to: &payload)
        }
        try await send(payload)
    }

    private func readCompactLength() async throws -> Int {
        let first = try await receiveExactly(1)[0]
        var length = Int(first & 0x7F)
        if (first & 0x80) != 0 {
            let second = try await receiveExactly(1)[0]
            length |= Int(second & 0x7F) << 7
            if (second & 0x80) != 0 {
                let third = try await receiveExactly(1)[0]
                length |= Int(third) << 14
            }
        }
        return length
    }

    private func receiveExactly(_ length: Int) async throws -> Data {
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
        connection?.cancel()
        connection = nil
        framebuffer = nil
        connectionState = .disconnected
        latestFrame = nil
        displays = []
        updateRegion = nil
        log("Finished with error: \(error)")
    }

    private func requestExtendedDesktopInfo() async throws {
        guard let info = serverInfo else { return }
        log("Requesting extended desktop info via SetDesktopSize")
        do {
            let fallbackDisplay = VNCDisplay(
                id: 0,
                x: 0,
                y: 0,
                width: Int(info.framebufferWidth),
                height: Int(info.framebufferHeight),
                flags: 1
            )
            let descriptors = displays.isEmpty ? [fallbackDisplay] : displays
            try await sendSetDesktopSize(width: info.framebufferWidth, height: info.framebufferHeight, screens: descriptors)
        } catch {
            log("SetDesktopSize request failed: \(error)")
        }
    }
}
