import Foundation
import ImageIO
import CoreGraphics

extension VNCClient {
    func handleRawEncoding(rect: VNCFramebufferUpdateRect) async throws {
        let bytesPerPixel = framebuffer?.pixelFormat.bytesPerPixel
            ?? serverInfo?.pixelFormat.bytesPerPixel
            ?? VNCPixelFormat.clientPreferred.bytesPerPixel
        let bytesToRead = Int(rect.width) * Int(rect.height) * bytesPerPixel
        let payload = try await receiveExactly(bytesToRead)
        guard let framebuffer else { return }
        framebuffer.update(rect: rect, payload: payload)
    }

    func handleCopyRect(rect: VNCFramebufferUpdateRect) async throws {
        let payload = try await receiveExactly(4)
        var copy = payload
        guard let srcX = copy.consumeUInt16(),
              let srcY = copy.consumeUInt16() else {
            throw VNCClientError.protocolViolation("CopyRect 数据格式错误")
        }
        guard let framebuffer else { return }
        framebuffer.copy(rect: rect, fromX: Int(srcX), fromY: Int(srcY))
    }

    func handleTightEncoding(rect: VNCFramebufferUpdateRect) async throws {
        let clientBpp = framebuffer?.pixelFormat.bytesPerPixel
            ?? serverInfo?.pixelFormat.bytesPerPixel
            ?? VNCPixelFormat.clientPreferred.bytesPerPixel
        let serverBpp = serverInfo?.pixelFormat.bytesPerPixel ?? clientBpp

        let control = try await receiveExactly(1)[0]
        let compType = control & 0xF0     // bits 7..4: 0xxx basic, 0x80 fill, 0x90 jpeg
        let resetBits = control & 0x0F    // bits 3..0: reset zlib streams

        // Reset streams per bit
        for i in 0..<4 {
            if (resetBits & (1 << i)) != 0 { tightDecoder.resetStream(id: i) }
        }

        switch compType {
        case 0x80: // Fill
            let colorBytes = try await receiveExactly(serverBpp)
            guard let framebuffer else { return }
            framebuffer.fill(rect: rect, with: colorBytes)
            return

        case 0x90: // JPEG
            let jpegLen = try await readCompactLength()
            let jpegData = try await receiveExactly(jpegLen)
            let bgra = try decodeJPEGToBGRA(jpegData, width: Int(rect.width), height: Int(rect.height))
            guard let framebuffer else { return }
            framebuffer.update(rect: rect, payload: bgra)
            return

        default: // Basic (zlib + optional filter)
            let filterPresent = (control & 0x40) != 0
            let streamId = Int((control >> 4) & 0x03)

            if filterPresent {
                let filterId = try await receiveExactly(1)[0]
                guard filterId == 0 else {
                    throw VNCClientError.protocolViolation("Tight 滤镜 \(filterId) 暂未实现")
                }
            }

            let compressedSize = try await readCompactLength()
            let compressedData = try await receiveExactly(compressedSize)
            let expectedSize = Int(rect.width) * Int(rect.height) * serverBpp
            let decompressed = try tightDecoder.decompress(streamId: streamId, data: compressedData, expectedSize: expectedSize)

            // 如果服务端与客户端像素格式不同，这里应转换；简化前提：bpp 相同或已在协商中一致。
            guard let framebuffer else { return }
            framebuffer.update(rect: rect, payload: decompressed)
        }
    }

    func handleDesktopSize(rect: VNCFramebufferUpdateRect) async throws {
        let desktopSizeEncodings: Set<Int32> = [
            Int32(bitPattern: 0xFFFFFF21),
            Int32(bitPattern: 0xFFFFFEFF)
        ]

        let extendedDesktopSizeEncodings: Set<Int32> = [
            Int32(bitPattern: 0xFFFFFECC),
            Int32(bitPattern: 0xFFFFFEFE)
        ]

        if desktopSizeEncodings.contains(rect.encoding) {
            log("Handling basic desktop size update to \(rect.width)x\(rect.height)")
            let display = VNCDisplay(
                id: 0,
                x: Int(rect.x),
                y: Int(rect.y),
                width: Int(rect.width),
                height: Int(rect.height),
                flags: 1
            )
            applyDesktopResize(width: rect.width, height: rect.height, displays: [display])
            await subscribeToPrimaryDisplay()
            return
        }

        guard extendedDesktopSizeEncodings.contains(rect.encoding) else {
            throw VNCClientError.protocolViolation("暂不支持的桌面尺寸编码: \(rect.encoding)")
        }

        markExplicitDisplayLayoutReceived()
        log("Handling extended desktop size update")
        let header = try await receiveExactly(4)
        log("Extended desktop header bytes: \(header.map { String(format: "%02X", $0) }.joined(separator: " "))")
        var headerCopy = header
        guard let screenCount = headerCopy.consumeUInt16() else {
            throw VNCClientError.protocolViolation("无法解析显示器数量")
        }
        _ = headerCopy.consumeUInt16() // padding
        log("Extended desktop reports \(screenCount) displays")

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
                flags: 1
            )
            newDisplays = [fallback]
        }

        applyDesktopResize(width: rect.width, height: rect.height, displays: newDisplays)
        await subscribeToPrimaryDisplay()
    }

    private func applyDesktopResize(width: UInt16, height: UInt16, displays newDisplays: [VNCDisplay]) {
        displays = newDisplays
        displayContinuation?.yield(newDisplays)

        if let existingInfo = serverInfo {
            let updatedInfo = VNCServerInit(
                framebufferWidth: width,
                framebufferHeight: height,
                pixelFormat: existingInfo.pixelFormat,
                desktopName: existingInfo.desktopName
            )
            serverInfo = updatedInfo
        }

        let pixelFormat = framebuffer?.pixelFormat ?? VNCPixelFormat.clientPreferred
        framebuffer = VNCFramebuffer(
            width: Int(width),
            height: Int(height),
            pixelFormat: pixelFormat
        )
        latestFrame = nil
        updateRegion = nil
        needsFullFramebufferRefresh = true
    }

    private func decodeJPEGToBGRA(_ data: Data, width: Int, height: Int) throws -> Data {
        guard let src = CGImageSourceCreateWithData(data as CFData, nil),
              let img = CGImageSourceCreateImageAtIndex(src, 0, nil) else {
            throw VNCClientError.protocolViolation("JPEG 解码失败")
        }
        guard img.width == width && img.height == height else {
            throw VNCClientError.protocolViolation("JPEG 尺寸不匹配，期望 \(width)x\(height)，实际 \(img.width)x\(img.height)")
        }
        let bytesPerRow = width * 4
        var out = Data(count: height * bytesPerRow)
        try out.withUnsafeMutableBytes { buf in
            guard let ctx = CGContext(data: buf.baseAddress,
                                      width: width,
                                      height: height,
                                      bitsPerComponent: 8,
                                      bytesPerRow: bytesPerRow,
                                      space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Little.rawValue) else {
                throw VNCClientError.protocolViolation("创建 CGContext 失败")
            }
            ctx.draw(img, in: CGRect(x: 0, y: 0, width: width, height: height))
        }
        return out
    }

    func handleZlibEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { return }
        let header = try await receiveExactly(4)
        let compressedSize = header.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
        guard compressedSize > 0 else {
            throw VNCClientError.protocolViolation("Zlib rect 长度为 0")
        }
        let compressed = try await receiveExactly(Int(compressedSize))
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel
        let expectedBytes = Int(rect.width) * Int(rect.height) * bytesPerPixel
        guard expectedBytes > 0 else { return }
        let decoded = try zlibDecoder.decompress(data: compressed, expectedSize: expectedBytes)
        framebuffer.update(rect: rect, payload: decoded)
    }

    func handleZRLEEncoding(rect: VNCFramebufferUpdateRect) async throws {
        guard let framebuffer else { return }
        let header = try await receiveExactly(4)
        let compressedSize = header.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
        guard compressedSize > 0 else {
            throw VNCClientError.protocolViolation("ZRLE rect 长度为 0")
        }
        let compressed = try await receiveExactly(Int(compressedSize))
        let bytesPerPixel = framebuffer.pixelFormat.bytesPerPixel
        try zrleDecoder.decode(
            rect: rect,
            compressedData: compressed,
            bytesPerPixel: bytesPerPixel,
            framebuffer: framebuffer
        )
    }

    func handleCursorShape(rect: VNCFramebufferUpdateRect) async throws {
        let width = Int(rect.width)
        let height = Int(rect.height)
        guard width > 0, height > 0 else { return }

        let hotspotData = try await receiveExactly(4)
        var hotspotCopy = hotspotData
        guard let hotX = hotspotCopy.consumeUInt16(),
              let hotY = hotspotCopy.consumeUInt16() else {
            throw VNCClientError.protocolViolation("CursorWithAlpha 热点解析失败")
        }

        let pixelCount = width * height
        guard pixelCount > 0 else { return }
        let payloadSize = pixelCount * 4
        let pixelBytes = try await receiveExactly(payloadSize)
        guard let image = makeCursorImage(width: width, height: height, rgbaData: pixelBytes) else {
            throw VNCClientError.protocolViolation("无法构建远程光标图像")
        }

        let cursor = VNCCursorShape(
            image: image,
            hotspot: CGPoint(x: Int(hotX), y: Int(hotY))
        )
        latestCursorShape = cursor
        cursorContinuation?.yield(cursor)
    }

    private func makeCursorImage(width: Int, height: Int, rgbaData: Data) -> CGImage? {
        let bytesPerRow = width * 4
        guard let provider = CGDataProvider(data: rgbaData as CFData) else { return nil }
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue)
            .union(.byteOrder32Big)
        return CGImage(
            width: width,
            height: height,
            bitsPerComponent: 8,
            bitsPerPixel: 32,
            bytesPerRow: bytesPerRow,
            space: colorSpace,
            bitmapInfo: bitmapInfo,
            provider: provider,
            decode: nil,
            shouldInterpolate: true,
            intent: .defaultIntent
        )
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
