import Foundation
import zlib

final class VNCZRLEDecoder {
    private var zStream = z_stream()
    private var isZStreamInitialized = false

    private enum DecodeError: Error {
        case malformedData(String)

        var localizedDescription: String {
            switch self {
            case .malformedData(let message):
                return message
            }
        }
    }

    init() {
        initializeZStreamIfNeeded()
    }

    deinit {
        if isZStreamInitialized {
            inflateEnd(&zStream)
        }
    }

    private struct Reader {
        let data: Data
        var offset: Int = 0

        var isAtEnd: Bool {
            offset >= data.count
        }

        mutating func readUInt8() throws -> UInt8 {
            guard offset < data.count else {
                throw DecodeError.malformedData("ZRLE 数据意外结束")
            }
            let value = data[offset]
            offset += 1
            return value
        }

        mutating func readBytes(count: Int) throws -> Data {
            guard count >= 0, offset + count <= data.count else {
                throw DecodeError.malformedData("ZRLE 数据长度不足")
            }
            let slice = data[offset..<(offset + count)]
            offset += count
            return Data(slice)
        }
    }

    func decode(
        rect: VNCFramebufferUpdateRect,
        compressedData: Data,
        bytesPerPixel: Int,
        framebuffer: VNCFramebuffer
    ) throws {
        guard bytesPerPixel == 1 || bytesPerPixel == 2 || bytesPerPixel == 4 else {
            throw VNCClientError.protocolViolation("ZRLE 不支持的像素格式: \(bytesPerPixel) 字节")
        }

        let cpixelBytes = bytesPerPixel == 4 ? 3 : bytesPerPixel
        let decompressed = try decompress(data: compressedData)
        var reader = Reader(data: decompressed)

        let rectWidth = Int(rect.width)
        let rectHeight = Int(rect.height)
        let tileSize = 64
        let rectBytes = rectWidth * rectHeight * bytesPerPixel
        var rectBuffer = Data(count: rectBytes)

        try rectBuffer.withUnsafeMutableBytes { rectPointer in
            guard let rectBase = rectPointer.baseAddress?.assumingMemoryBound(to: UInt8.self) else {
                throw VNCClientError.protocolViolation("ZRLE 目标缓冲区不可用")
            }

            for tileOriginY in stride(from: 0, to: rectHeight, by: tileSize) {
                let tileHeight = min(tileSize, rectHeight - tileOriginY)
                for tileOriginX in stride(from: 0, to: rectWidth, by: tileSize) {
                    let tileWidth = min(tileSize, rectWidth - tileOriginX)
                    let tileData = try decodeTile(
                        reader: &reader,
                        tileWidth: tileWidth,
                        tileHeight: tileHeight,
                        bytesPerPixel: bytesPerPixel,
                        cpixelBytes: cpixelBytes
                    )

                    try tileData.withUnsafeBytes { tilePointer in
                        guard let tileBase = tilePointer.baseAddress?.assumingMemoryBound(to: UInt8.self) else {
                            throw VNCClientError.protocolViolation("ZRLE tile 缓冲区不可用")
                        }

                        for row in 0..<tileHeight {
                            let destinationOffset = ((tileOriginY + row) * rectWidth + tileOriginX) * bytesPerPixel
                            let sourceOffset = row * tileWidth * bytesPerPixel
                            memcpy(
                                rectBase.advanced(by: destinationOffset),
                                tileBase.advanced(by: sourceOffset),
                                tileWidth * bytesPerPixel
                            )
                        }
                    }
                }
            }
        }

        framebuffer.update(rect: rect, payload: rectBuffer)
    }

    private func decodeTile(
        reader: inout Reader,
        tileWidth: Int,
        tileHeight: Int,
        bytesPerPixel: Int,
        cpixelBytes: Int
    ) throws -> Data {
        let subencoding = try reader.readUInt8()
        let isRLE = (subencoding & 0x80) != 0
        let paletteSize = Int(subencoding & 0x7F)
        let tilePixelCount = tileWidth * tileHeight

        if !isRLE && paletteSize == 0 {
            return try decodeRawTile(
                reader: &reader,
                pixelCount: tilePixelCount,
                bytesPerPixel: bytesPerPixel,
                cpixelBytes: cpixelBytes
            )
        }

        if !isRLE && paletteSize == 1 {
            let color = try readCPixel(reader: &reader, bytesPerPixel: bytesPerPixel, cpixelBytes: cpixelBytes)
            return repeatedPixels(color, count: tilePixelCount)
        }

        let palette = try readPalette(
            reader: &reader,
            count: paletteSize,
            bytesPerPixel: bytesPerPixel,
            cpixelBytes: cpixelBytes
        )

        if !isRLE && (2...16).contains(paletteSize) {
            return try decodePackedPaletteTile(
                reader: &reader,
                palette: palette,
                tileWidth: tileWidth,
                tileHeight: tileHeight,
                bytesPerPixel: bytesPerPixel
            )
        }

        if isRLE && paletteSize == 0 {
            return try decodePlainRLETile(
                reader: &reader,
                pixelCount: tilePixelCount,
                bytesPerPixel: bytesPerPixel,
                cpixelBytes: cpixelBytes
            )
        }

        if isRLE && (2...127).contains(paletteSize) {
            return try decodePaletteRLETile(
                reader: &reader,
                palette: palette,
                pixelCount: tilePixelCount,
                bytesPerPixel: bytesPerPixel
            )
        }

        throw VNCClientError.protocolViolation("ZRLE 不支持的 tile 子编码: \(subencoding)")
    }

    private func decodeRawTile(
        reader: inout Reader,
        pixelCount: Int,
        bytesPerPixel: Int,
        cpixelBytes: Int
    ) throws -> Data {
        var output = Data()
        output.reserveCapacity(pixelCount * bytesPerPixel)
        for _ in 0..<pixelCount {
            output.append(try readCPixel(reader: &reader, bytesPerPixel: bytesPerPixel, cpixelBytes: cpixelBytes))
        }
        return output
    }

    private func decodePackedPaletteTile(
        reader: inout Reader,
        palette: [Data],
        tileWidth: Int,
        tileHeight: Int,
        bytesPerPixel: Int
    ) throws -> Data {
        let bitsPerIndex: Int
        switch palette.count {
        case 2:
            bitsPerIndex = 1
        case 3...4:
            bitsPerIndex = 2
        case 5...16:
            bitsPerIndex = 4
        default:
            throw VNCClientError.protocolViolation("ZRLE palette 大小无效: \(palette.count)")
        }

        let rowBytes = (tileWidth * bitsPerIndex + 7) / 8
        var output = Data()
        output.reserveCapacity(tileWidth * tileHeight * bytesPerPixel)

        for _ in 0..<tileHeight {
            let packedRow = try reader.readBytes(count: rowBytes)
            for column in 0..<tileWidth {
                let bitOffset = column * bitsPerIndex
                let byteIndex = bitOffset / 8
                let intraByteOffset = bitOffset % 8
                let shift = 8 - intraByteOffset - bitsPerIndex
                let mask = UInt8((1 << bitsPerIndex) - 1)
                let paletteIndex = Int((packedRow[packedRow.startIndex + byteIndex] >> shift) & mask)
                guard palette.indices.contains(paletteIndex) else {
                    throw VNCClientError.protocolViolation("ZRLE palette 索引越界: \(paletteIndex)")
                }
                output.append(palette[paletteIndex])
            }
        }

        return output
    }

    private func decodePlainRLETile(
        reader: inout Reader,
        pixelCount: Int,
        bytesPerPixel: Int,
        cpixelBytes: Int
    ) throws -> Data {
        var output = Data()
        output.reserveCapacity(pixelCount * bytesPerPixel)

        while output.count < pixelCount * bytesPerPixel {
            let pixel = try readCPixel(reader: &reader, bytesPerPixel: bytesPerPixel, cpixelBytes: cpixelBytes)
            let runLength = try readRunLength(reader: &reader)
            output.append(repeatedPixels(pixel, count: runLength))
        }

        guard output.count == pixelCount * bytesPerPixel else {
            throw VNCClientError.protocolViolation("ZRLE Plain RLE 解码后的像素数量异常")
        }
        return output
    }

    private func decodePaletteRLETile(
        reader: inout Reader,
        palette: [Data],
        pixelCount: Int,
        bytesPerPixel: Int
    ) throws -> Data {
        var output = Data()
        output.reserveCapacity(pixelCount * bytesPerPixel)

        while output.count < pixelCount * bytesPerPixel {
            let indexByte = try reader.readUInt8()
            let hasRunLength = (indexByte & 0x80) != 0
            let paletteIndex = Int(indexByte & 0x7F)
            guard palette.indices.contains(paletteIndex) else {
                throw VNCClientError.protocolViolation("ZRLE Palette RLE 索引越界: \(paletteIndex)")
            }

            let runLength = hasRunLength ? try readRunLength(reader: &reader) : 1
            output.append(repeatedPixels(palette[paletteIndex], count: runLength))
        }

        guard output.count == pixelCount * bytesPerPixel else {
            throw VNCClientError.protocolViolation("ZRLE Palette RLE 解码后的像素数量异常")
        }
        return output
    }

    private func readPalette(
        reader: inout Reader,
        count: Int,
        bytesPerPixel: Int,
        cpixelBytes: Int
    ) throws -> [Data] {
        guard count >= 0 else {
            throw VNCClientError.protocolViolation("ZRLE palette 数量无效: \(count)")
        }

        var palette: [Data] = []
        palette.reserveCapacity(count)
        for _ in 0..<count {
            palette.append(try readCPixel(reader: &reader, bytesPerPixel: bytesPerPixel, cpixelBytes: cpixelBytes))
        }
        return palette
    }

    private func readCPixel(
        reader: inout Reader,
        bytesPerPixel: Int,
        cpixelBytes: Int
    ) throws -> Data {
        let raw = try reader.readBytes(count: cpixelBytes)
        if bytesPerPixel == cpixelBytes {
            return raw
        }

        var pixel = Data(count: bytesPerPixel)
        pixel.replaceSubrange(0..<cpixelBytes, with: raw)
        return pixel
    }

    private func readRunLength(reader: inout Reader) throws -> Int {
        var length = 1
        while true {
            let next = Int(try reader.readUInt8())
            length += next
            if next < 255 {
                return length
            }
        }
    }

    private func repeatedPixels(_ pixel: Data, count: Int) -> Data {
        guard count > 0 else { return Data() }
        var output = Data()
        output.reserveCapacity(pixel.count * count)
        for _ in 0..<count {
            output.append(pixel)
        }
        return output
    }

    private func decompress(data: Data) throws -> Data {
        guard !data.isEmpty else { return Data() }
        try ensureZStreamInitialized()
        let outputChunkSize = 64 * 1024
        var output = Data()
        output.reserveCapacity(max(data.count * 4, outputChunkSize))

        return try data.withUnsafeBytes { sourceBuffer in
            guard let sourceBase = sourceBuffer.baseAddress?.assumingMemoryBound(to: Bytef.self) else {
                throw VNCClientError.protocolViolation("ZRLE 解压源缓冲区不可用")
            }

            zStream.next_in = UnsafeMutablePointer(mutating: sourceBase)
            zStream.avail_in = uInt(data.count)

            let destinationBuffer = UnsafeMutablePointer<Bytef>.allocate(capacity: outputChunkSize)
            defer {
                destinationBuffer.deallocate()
            }

            while true {
                zStream.next_out = destinationBuffer
                zStream.avail_out = uInt(outputChunkSize)

                let status = inflate(&zStream, Z_NO_FLUSH)
                let produced = outputChunkSize - Int(zStream.avail_out)
                if produced > 0 {
                    output.append(destinationBuffer, count: produced)
                }

                if status == Z_STREAM_END || zStream.avail_in == 0 {
                    break
                }

                guard status == Z_OK else {
                    let consumed = data.count - Int(zStream.avail_in)
                    throw VNCClientError.protocolViolation("ZRLE 解压失败: zlib=\(status) consumed=\(consumed)/\(data.count)")
                }
            }

            return output
        }
    }

    private func initializeZStreamIfNeeded() {
        guard isZStreamInitialized == false else { return }
        var version = ZLIB_VERSION
        let status = withUnsafeMutablePointer(to: &version) { versionPtr in
            inflateInit_(&zStream, versionPtr, Int32(MemoryLayout<z_stream>.size))
        }
        if status == Z_OK {
            isZStreamInitialized = true
        }
    }

    private func ensureZStreamInitialized() throws {
        if isZStreamInitialized == false {
            initializeZStreamIfNeeded()
        }
        guard isZStreamInitialized else {
            throw VNCClientError.protocolViolation("ZRLE 解压初始化失败")
        }
    }
}
