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
    private var receiveTask: Task<Void, Never>?
    private var profile: VNCConnectionProfile?
    private var serverInfo: VNCServerInit?
    private var isCancelled = false

    private let queue = DispatchQueue(label: "com.mirage.vnc.connection", qos: .userInitiated)

    private(set) var latestFrame: VNCFrame?

    func currentState() -> ConnectionState {
        connectionState
    }

    func makeFrameStream() -> AsyncThrowingStream<VNCFrame, Error> {
        AsyncThrowingStream { continuation in
            framesContinuation = continuation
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
            throw VNCClientError.handshakeFailed("已有连接正在进行")
        }

        isCancelled = false
        connectionState = .connecting
        self.profile = profile

        let nwConnection = NWConnection(
            host: NWEndpoint.Host(profile.host),
            port: NWEndpoint.Port(rawValue: profile.port) ?? NWEndpoint.Port(rawValue: 5900)!,
            using: .tcp
        )
        connection = nwConnection

        try await startConnection(nwConnection)
        let serverInit = try await performHandshake()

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
                try await self.messageLoop()
            } catch {
                await self.finishWithError(error)
            }
        }

        try await sendFramebufferUpdateRequest(incremental: false)

        return serverInit
    }

    func disconnect() async {
        isCancelled = true
        connectionState = .disconnecting
        receiveTask?.cancel()
        receiveTask = nil
        connection?.cancel()
        connection = nil
        framesContinuation?.finish()
        framesContinuation = nil
        framebuffer = nil
        serverInfo = nil
        profile = nil
        latestFrame = nil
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
        let requestWidth = width ?? serverInfo.framebufferWidth
        let requestHeight = height ?? serverInfo.framebufferHeight
        var payload = Data()
        payload.append(3)
        payload.append(incremental ? 1 : 0)
        appendBigEndian(x, to: &payload)
        appendBigEndian(y, to: &payload)
        appendBigEndian(requestWidth, to: &payload)
        appendBigEndian(requestHeight, to: &payload)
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
                continuation.resume(returning: ())
            }

            func resumeFailure(_ error: Error) {
                guard !didResume else { return }
                didResume = true
                connection.stateUpdateHandler = nil
                continuation.resume(throwing: error)
            }

            connection.stateUpdateHandler = { state in
                switch state {
                case .ready:
                    resumeSuccess()
                case .failed(let error):
                    resumeFailure(VNCClientError.connectionFailed(error))
                case .cancelled:
                    resumeFailure(VNCClientError.connectionClosed)
                default:
                    break
                }
            }

            connection.start(queue: queue)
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

        try await send(Data(Constants.protocolVersion.utf8))

        let versionComponents = serverVersion.split(separator: " ")
        let versionString = versionComponents.last ?? "003.003"
        let versionNumbers = versionString.split(separator: ".").compactMap { Int($0) }
        let major = versionNumbers.first ?? 3
        let minor = versionNumbers.dropFirst().first ?? 3

        let securityType = try await negotiateSecurity(major: major, minor: minor)
        if securityType == 2 {
            throw VNCClientError.unsupportedSecurityType
        }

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
            guard securityTypeRaw == 1 else {
                throw VNCClientError.unsupportedSecurityType
            }
            return 1
        default:
            let numberTypesData = try await receiveExactly(1)
            guard let numberOfTypes = numberTypesData.first, numberOfTypes > 0 else {
                throw VNCClientError.handshakeFailed("服务器未提供可用的安全类型")
            }
            let typesData = try await receiveExactly(Int(numberOfTypes))
            if typesData.contains(1) {
                try await send(Data([1]))
                return 1
            } else if typesData.contains(2) {
                throw VNCClientError.authenticationRequired
            } else {
                throw VNCClientError.unsupportedSecurityType
            }
        }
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
    }

    private func receiveServerInit() async throws -> VNCServerInit {
        let headerData = try await receiveExactly(24)
        var mutable = headerData
        guard let width = mutable.consumeUInt16(),
              let height = mutable.consumeUInt16() else {
            throw VNCClientError.protocolViolation("无法解析帧缓冲尺寸")
        }

        guard let pixelBytes = mutable.consume(count: 16) else {
            throw VNCClientError.protocolViolation("无法解析像素格式")
        }
        _ = try decodePixelFormat(from: pixelBytes) // 记录服务器提供的格式，后续使用客户端偏好格式

        let nameLengthData = try await receiveExactly(4)
        let nameLength = nameLengthData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
        let nameData = try await receiveExactly(Int(nameLength))
        let name = String(data: nameData, encoding: .utf8) ?? "Unnamed"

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
                try await handleRawEncoding(rect: rect)
            default:
                throw VNCClientError.protocolViolation("暂不支持的编码: \(rect.encoding)")
            }
        }

        if let image = framebuffer?.makeImage() {
            let frame = VNCFrame(image: image, timestamp: Date())
            latestFrame = frame
            framesContinuation?.yield(frame)
        }

        try await sendFramebufferUpdateRequest(incremental: true)
    }

    private func handleRawEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { throw VNCClientError.protocolViolation("尚未初始化帧缓冲") }
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel
        let bytesToRead = Int(rect.width) * Int(rect.height) * bytesPerPixel
        let payload = try await receiveExactly(bytesToRead)
        framebuffer.update(rect: rect, payload: payload)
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
        let encodings = configuredEncodings.isEmpty ? [Int32(0)] : configuredEncodings
        var payload = Data()
        payload.append(2)
        payload.append(0)
        appendBigEndian(UInt16(encodings.count), to: &payload)
        for encoding in encodings {
            appendBigEndian(UInt32(bitPattern: encoding), to: &payload)
        }
        try await send(payload)
    }

    private func receiveExactly(_ length: Int) async throws -> Data {
        var buffer = Data()
        buffer.reserveCapacity(length)
        while buffer.count < length {
            let chunk = try await receive(max: length - buffer.count)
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
        connection?.cancel()
        connection = nil
        framebuffer = nil
        connectionState = .disconnected
        latestFrame = nil
    }
}
