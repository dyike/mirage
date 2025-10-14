import Foundation

extension VNCClient {
    func handleRawEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { throw VNCClientError.protocolViolation("尚未初始化帧缓冲") }
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel
        let bytesToRead = Int(rect.width) * Int(rect.height) * bytesPerPixel
        let payload = try await receiveExactly(bytesToRead)
        framebuffer.update(rect: rect, payload: payload)
    }

    func handleTightEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { throw VNCClientError.protocolViolation("尚未初始化帧缓冲") }
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel

        let controlByte = try await receiveExactly(1)[0]
        let streamId = Int(controlByte & 0x0F)
        if (controlByte & 0x80) != 0 {
            tightDecoder.resetStream(id: streamId)
        }

        if (controlByte & 0x40) != 0 {
            if (controlByte & 0x01) != 0 {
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

    func handleDesktopSize(rect: VNCFramebufferUpdateRect) async throws {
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
            guard let identifier = await entryCopy.consumeUInt32(),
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

    func readCompactLength() async throws -> Int {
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
}
