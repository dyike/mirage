import Foundation
import zlib

final class VNCZlibDecoder {
    private var zStream = z_stream()
    private var isZStreamInitialized = false

    init() {
        initializeZStreamIfNeeded()
    }

    deinit {
        if isZStreamInitialized {
            inflateEnd(&zStream)
        }
    }

    func decompress(data: Data, expectedSize: Int) throws -> Data {
        guard expectedSize >= 0 else {
            throw VNCClientError.protocolViolation("Zlib 期望长度无效: \(expectedSize)")
        }
        guard expectedSize > 0 else { return Data() }
        try ensureZStreamInitialized()

        var output = Data(count: expectedSize)

        try data.withUnsafeBytes { sourceBuffer in
            guard let sourceBase = sourceBuffer.baseAddress?.assumingMemoryBound(to: Bytef.self) else {
                throw VNCClientError.protocolViolation("Zlib 解压源缓冲区不可用")
            }

            var written = 0
            zStream.total_out = 0
            zStream.next_in = UnsafeMutablePointer(mutating: sourceBase)
            zStream.avail_in = uInt(data.count)

            try output.withUnsafeMutableBytes { destinationBuffer in
                guard let destinationBase = destinationBuffer.baseAddress?.assumingMemoryBound(to: Bytef.self) else {
                    throw VNCClientError.protocolViolation("Zlib 解压目标缓冲区不可用")
                }

                while written < expectedSize {
                    let remaining = expectedSize - written
                    zStream.next_out = destinationBase.advanced(by: written)
                    zStream.avail_out = uInt(remaining)

                    let status = inflate(&zStream, Z_NO_FLUSH)
                    let produced = remaining - Int(zStream.avail_out)
                    written += produced

                    if status == Z_STREAM_END {
                        break
                    }

                    guard status == Z_OK else {
                        let consumed = data.count - Int(zStream.avail_in)
                        throw VNCClientError.protocolViolation("Zlib 解压失败: zlib=\(status) consumed=\(consumed)/\(data.count)")
                    }

                    if zStream.avail_in == 0 && produced == 0 {
                        break
                    }
                }
            }

            let consumed = data.count - Int(zStream.avail_in)
            guard written == expectedSize else {
                throw VNCClientError.protocolViolation("Zlib 解压失败，期望 \(expectedSize) 字节，实际 \(written) 字节，consumed=\(consumed)/\(data.count)")
            }
        }

        return output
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
            throw VNCClientError.protocolViolation("Zlib 解压初始化失败")
        }
    }
}
