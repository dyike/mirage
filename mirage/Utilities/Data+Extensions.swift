import Foundation

extension Data {
    mutating func consume(count: Int) -> Data? {
        guard count <= self.count else { return nil }
        let slice = self.prefix(count)
        self.removeFirst(count)
        return slice
    }

    mutating func consumeUInt8() -> UInt8? {
        consume(count: 1)?.first
    }

    mutating func consumeUInt16() -> UInt16? {
        guard let bytes = consume(count: 2) else { return nil }
        return bytes.withUnsafeBytes { $0.load(as: UInt16.self).bigEndian }
    }

    mutating func consumeUInt32() -> UInt32? {
        guard let bytes = consume(count: 4) else { return nil }
        return bytes.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
    }

    mutating func consumeInt16() -> Int16? {
        guard let bytes = consume(count: 2) else { return nil }
        let raw = bytes.withUnsafeBytes { $0.load(as: UInt16.self).bigEndian }
        return Int16(bitPattern: raw)
    }

    mutating func consumeInt32() -> Int32? {
        guard let bytes = consume(count: 4) else { return nil }
        return bytes.withUnsafeBytes { Int32(bitPattern: $0.load(as: UInt32.self).bigEndian) }
    }
}

extension FixedWidthInteger {
    var bigEndianBytes: [UInt8] {
        withUnsafeBytes(of: bigEndian, Array.init)
    }
}
