import Foundation
import Compression

final class VNCTightDecoder {
    private struct StreamState {
        var needsReset: Bool = true
    }

    private var streams: [Int: StreamState] = [:]

    func resetStream(id: Int) {
        streams[id] = StreamState(needsReset: true)
    }

    func decompress(streamId: Int, data: Data, expectedSize: Int) throws -> Data {
        guard expectedSize > 0 else { return Data() }

        var state = streams[streamId, default: StreamState(needsReset: true)]
        if state.needsReset {
            state.needsReset = false
        }
        streams[streamId] = state

        var output = Data(count: expectedSize)
        let decodedSize = output.withUnsafeMutableBytes { destPtr -> Int in
            guard let destBase = destPtr.baseAddress else { return 0 }
            return data.withUnsafeBytes { srcPtr -> Int in
                guard let srcBase = srcPtr.baseAddress else { return 0 }
                return compression_decode_buffer(destBase.assumingMemoryBound(to: UInt8.self), expectedSize, srcBase.assumingMemoryBound(to: UInt8.self), data.count, nil, COMPRESSION_ZLIB)
            }
        }

        guard decodedSize == expectedSize else {
            throw TightDecodingError.decompressionFailed
        }
        return output
    }

    enum TightDecodingError: Error {
        case decompressionFailed
        case unsupportedSubencoding
    }
}
