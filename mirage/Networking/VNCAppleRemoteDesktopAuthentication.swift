import Foundation
import Security
import CryptoKit
import CommonCrypto

enum VNCAppleRemoteDesktopAuthentication {
    enum SharedSecretMode: String, Sendable {
        case minimal
        case fixedWidth
    }

    struct Challenge {
        let generator: Data
        let keySize: Int
        let prime: Data
        let peerKey: Data

        init?(generator: Data, keySize: Int, prime: Data, peerKey: Data) {
            guard generator.count == 2, keySize > 0, prime.count == keySize, peerKey.count == keySize else {
                return nil
            }

            self.generator = generator
            self.keySize = keySize
            self.prime = prime
            self.peerKey = peerKey
        }
    }

    struct Response {
        let cipherText: Data
        let publicKey: Data
    }

    enum Error: Swift.Error {
        case invalidChallenge
        case keyGenerationFailed
        case encryptionFailed
        case modPowFailed
    }

    static func makeResponse(
        username: String,
        password: String,
        challenge: Challenge,
        sharedSecretMode: SharedSecretMode
    ) throws -> Response {
        guard challenge.prime.contains(where: { $0 != 0 }),
              challenge.generator.contains(where: { $0 != 0 }),
              challenge.peerKey.contains(where: { $0 != 0 }) else {
            throw Error.invalidChallenge
        }

        let agreement = try makeKeyAgreement(
            generator: challenge.generator,
            prime: challenge.prime,
            peerKey: challenge.peerKey,
            keySize: challenge.keySize
        )
        let sharedSecret: Data
        switch sharedSecretMode {
        case .minimal:
            sharedSecret = agreement.sharedSecret
        case .fixedWidth:
            sharedSecret = Data(repeating: 0, count: max(0, challenge.keySize - agreement.sharedSecret.count)) + agreement.sharedSecret
        }
        let sharedSecretDigest = Insecure.MD5.hash(data: sharedSecret)
        let sharedSecretKey = Data(sharedSecretDigest)
        let credentials = try makeCredentialBlock(username: username, password: password)
        let cipherText = try aes128ECBEncrypt(credentials, key: sharedSecretKey)

        return Response(cipherText: cipherText, publicKey: agreement.publicKey)
    }
}

private extension VNCAppleRemoteDesktopAuthentication {
    struct KeyPairCacheKey: Hashable {
        let generator: Data
        let prime: Data
        let keySize: Int
    }

    struct KeyAgreement {
        let publicKey: Data
        let sharedSecret: Data
    }

    struct CachedKeyPair {
        let publicKey: Data
        let privateKey: Data
    }

    static let keyPairCache = ARDKeyPairCache()

    static func makeKeyAgreement(generator: Data, prime: Data, peerKey: Data, keySize: Int) throws -> KeyAgreement {
        let modulus = BigUInt(data: prime)
        guard modulus.isZero == false else {
            throw Error.invalidChallenge
        }

        let cacheKey = KeyPairCacheKey(generator: generator, prime: prime, keySize: keySize)
        let keyPair: CachedKeyPair
        if let cached = keyPairCache.keyPair(for: cacheKey) {
            keyPair = cached
        } else {
            let privateKey = try randomPrivateKey(width: privateKeyWidth(for: keySize))
            let publicKey = try BigUInt.modPow(base: generator, exponent: privateKey, modulus: modulus)
                .serialize(paddedTo: keySize)
            guard publicKey.count == keySize, publicKey.contains(where: { $0 != 0 }) else {
                throw Error.keyGenerationFailed
            }

            keyPair = CachedKeyPair(publicKey: publicKey, privateKey: privateKey)
            keyPairCache.store(keyPair, for: cacheKey)
        }

        let sharedSecret = try BigUInt.modPow(base: peerKey, exponent: keyPair.privateKey, modulus: modulus)
            .serialize()
        guard sharedSecret.isEmpty == false else {
            throw Error.keyGenerationFailed
        }

        return KeyAgreement(publicKey: keyPair.publicKey, sharedSecret: sharedSecret)
    }

    static func privateKeyWidth(for keySize: Int) -> Int {
        min(keySize, 32)
    }

    static func randomPrivateKey(width: Int) throws -> Data {
        precondition(width > 0)

        var bytes = Data(count: width)

        for _ in 0..<32 {
            let status = bytes.withUnsafeMutableBytes { randomBytes in
                guard let baseAddress = randomBytes.baseAddress else { return errSecParam }
                return SecRandomCopyBytes(kSecRandomDefault, width, baseAddress)
            }

            guard status == errSecSuccess else {
                throw Error.keyGenerationFailed
            }

            guard bytes.contains(where: { $0 != 0 }) else { continue }
            return bytes
        }

        throw Error.keyGenerationFailed
    }

    static func makeCredentialBlock(username: String, password: String) throws -> Data {
        let segmentLength = 64
        let maxCStringBytes = segmentLength - 1

        var block = Data(count: segmentLength * 2)
        let blockLength = block.count
        let status = block.withUnsafeMutableBytes { randomBytes in
            guard let baseAddress = randomBytes.baseAddress else { return errSecParam }
            return SecRandomCopyBytes(kSecRandomDefault, blockLength, baseAddress)
        }

        guard status == errSecSuccess else {
            throw Error.encryptionFailed
        }

        let usernameBytes = utf8Prefix(for: username, maxLength: maxCStringBytes)
        let passwordBytes = utf8Prefix(for: password, maxLength: maxCStringBytes)

        block.replaceSubrange(0..<usernameBytes.count, with: usernameBytes)
        block[usernameBytes.count] = 0

        let passwordStart = segmentLength
        block.replaceSubrange(passwordStart..<(passwordStart + passwordBytes.count), with: passwordBytes)
        block[passwordStart + passwordBytes.count] = 0

        return block
    }

    static func utf8Prefix(for string: String, maxLength: Int) -> Data {
        var result = Data()
        result.reserveCapacity(maxLength)

        for scalar in string.unicodeScalars {
            let encoded = String(scalar).data(using: .utf8) ?? Data()
            guard result.count + encoded.count <= maxLength else { break }
            result.append(encoded)
        }

        return result
    }

    static func aes128ECBEncrypt(_ plaintext: Data, key: Data) throws -> Data {
        guard key.count == kCCKeySizeAES128, plaintext.count.isMultiple(of: kCCBlockSizeAES128) else {
            throw Error.encryptionFailed
        }

        var output = Data(count: plaintext.count + kCCBlockSizeAES128)
        let outputCapacity = output.count
        var outputLength = 0

        let status = output.withUnsafeMutableBytes { outputBytes in
            plaintext.withUnsafeBytes { plaintextBytes in
                key.withUnsafeBytes { keyBytes in
                    CCCrypt(
                        CCOperation(kCCEncrypt),
                        CCAlgorithm(kCCAlgorithmAES),
                        CCOptions(kCCOptionECBMode),
                        keyBytes.baseAddress,
                        key.count,
                        nil,
                        plaintextBytes.baseAddress,
                        plaintext.count,
                        outputBytes.baseAddress,
                        outputCapacity,
                        &outputLength
                    )
                }
            }
        }

        guard status == kCCSuccess else {
            throw Error.encryptionFailed
        }

        output.removeSubrange(outputLength..<output.count)
        return output
    }
}

private final class ARDKeyPairCache {
    private let lock = NSLock()
    private var storage: [VNCAppleRemoteDesktopAuthentication.KeyPairCacheKey: VNCAppleRemoteDesktopAuthentication.CachedKeyPair] = [:]

    func keyPair(for key: VNCAppleRemoteDesktopAuthentication.KeyPairCacheKey) -> VNCAppleRemoteDesktopAuthentication.CachedKeyPair? {
        lock.lock()
        defer { lock.unlock() }
        return storage[key]
    }

    func store(_ keyPair: VNCAppleRemoteDesktopAuthentication.CachedKeyPair, for key: VNCAppleRemoteDesktopAuthentication.KeyPairCacheKey) {
        lock.lock()
        storage[key] = keyPair
        lock.unlock()
    }
}

private struct BigUInt {
    private var words: [UInt32]

    init() {
        words = []
    }

    init(_ value: UInt32) {
        words = value == 0 ? [] : [value]
    }

    init(data: Data) {
        guard data.isEmpty == false else {
            words = []
            return
        }

        var storage: [UInt32] = []
        storage.reserveCapacity((data.count + 3) / 4)

        var currentWord: UInt32 = 0
        var byteOffset = 0
        for byte in data.reversed() {
            currentWord |= UInt32(byte) << (byteOffset * 8)
            byteOffset += 1
            if byteOffset == 4 {
                storage.append(currentWord)
                currentWord = 0
                byteOffset = 0
            }
        }

        if byteOffset > 0 {
            storage.append(currentWord)
        }

        words = storage
        normalize()
    }

    var isZero: Bool {
        words.isEmpty
    }

    var isOdd: Bool {
        words.first.map { ($0 & 1) == 1 } ?? false
    }

    func serialize(paddedTo targetLength: Int? = nil) -> Data {
        var data = Data()
        data.reserveCapacity(max(words.count * 4, targetLength ?? 0))

        for word in words.reversed() {
            data.append(UInt8((word >> 24) & 0xFF))
            data.append(UInt8((word >> 16) & 0xFF))
            data.append(UInt8((word >> 8) & 0xFF))
            data.append(UInt8(word & 0xFF))
        }

        if let firstNonZero = data.firstIndex(where: { $0 != 0 }) {
            data.removeSubrange(0..<firstNonZero)
        } else {
            data.removeAll(keepingCapacity: true)
        }

        if let targetLength {
            if data.count > targetLength {
                return Data()
            }
            if data.count < targetLength {
                return Data(repeating: 0, count: targetLength - data.count) + data
            }
        }

        return data
    }

    static func modPow(base: Data, exponent: Data, modulus: BigUInt) throws -> BigUInt {
        guard modulus.isZero == false else {
            throw VNCAppleRemoteDesktopAuthentication.Error.modPowFailed
        }

        var result = BigUInt(1)
        var factor = BigUInt(data: base).remainder(dividingBy: modulus)
        var power = BigUInt(data: exponent)

        while power.isZero == false {
            if power.isOdd {
                result = modMultiply(result, factor, modulus: modulus)
            }

            power.shiftRightOneBit()
            if power.isZero == false {
                factor = modMultiply(factor, factor, modulus: modulus)
            }
        }

        return result
    }

    private mutating func normalize() {
        while let last = words.last, last == 0 {
            words.removeLast()
        }
    }

    private func compare(to other: BigUInt) -> ComparisonResult {
        if words.count != other.words.count {
            return words.count < other.words.count ? .orderedAscending : .orderedDescending
        }

        guard words.isEmpty == false else {
            return .orderedSame
        }

        for index in stride(from: words.count - 1, through: 0, by: -1) {
            if words[index] != other.words[index] {
                return words[index] < other.words[index] ? .orderedAscending : .orderedDescending
            }
        }

        return .orderedSame
    }

    private func adding(_ other: BigUInt) -> BigUInt {
        let count = max(words.count, other.words.count)
        var result: [UInt32] = []
        result.reserveCapacity(count + 1)

        var carry: UInt64 = 0
        for index in 0..<count {
            let lhs = index < words.count ? UInt64(words[index]) : 0
            let rhs = index < other.words.count ? UInt64(other.words[index]) : 0
            let sum = lhs + rhs + carry
            result.append(UInt32(sum & 0xFFFF_FFFF))
            carry = sum >> 32
        }

        if carry > 0 {
            result.append(UInt32(carry))
        }

        var value = BigUInt()
        value.words = result
        value.normalize()
        return value
    }

    private func multiplied(by other: BigUInt) -> BigUInt {
        guard isZero == false, other.isZero == false else {
            return BigUInt()
        }

        var result = [UInt32](repeating: 0, count: words.count + other.words.count)

        for lhsIndex in 0..<words.count {
            var carry: UInt64 = 0
            let lhs = UInt64(words[lhsIndex])

            for rhsIndex in 0..<other.words.count {
                let resultIndex = lhsIndex + rhsIndex
                let rhs = UInt64(other.words[rhsIndex])
                let partial = lhs * rhs + UInt64(result[resultIndex]) + carry
                result[resultIndex] = UInt32(partial & 0xFFFF_FFFF)
                carry = partial >> 32
            }

            var carryIndex = lhsIndex + other.words.count
            while carry > 0 {
                let partial = UInt64(result[carryIndex]) + carry
                result[carryIndex] = UInt32(partial & 0xFFFF_FFFF)
                carry = partial >> 32
                carryIndex += 1
            }
        }

        var value = BigUInt()
        value.words = result
        value.normalize()
        return value
    }

    private func bitWidth() -> Int {
        guard let last = words.last else { return 0 }
        return ((words.count - 1) * 32) + (32 - last.leadingZeroBitCount)
    }

    private func shiftedLeft(by bits: Int) -> BigUInt {
        guard bits > 0, isZero == false else { return self }

        let wordShift = bits / 32
        let bitShift = bits % 32
        var result = [UInt32](repeating: 0, count: words.count + wordShift + (bitShift == 0 ? 0 : 1))

        var carry: UInt64 = 0
        for index in 0..<words.count {
            let value = (UInt64(words[index]) << bitShift) | carry
            result[index + wordShift] = UInt32(value & 0xFFFF_FFFF)
            carry = value >> 32
        }

        if carry > 0 {
            result[words.count + wordShift] = UInt32(carry)
        }

        var value = BigUInt()
        value.words = result
        value.normalize()
        return value
    }

    private mutating func shiftRightOneBit() {
        guard words.isEmpty == false else { return }

        var carry: UInt32 = 0
        for index in stride(from: words.count - 1, through: 0, by: -1) {
            let nextCarry = words[index] & 1
            words[index] = (words[index] >> 1) | (carry << 31)
            carry = nextCarry
        }

        normalize()
    }

    private func remainder(dividingBy modulus: BigUInt) -> BigUInt {
        guard compare(to: modulus) != .orderedAscending else {
            return self
        }

        var remainder = self
        let shift = remainder.bitWidth() - modulus.bitWidth()
        var shiftedModulus = modulus.shiftedLeft(by: shift)

        for _ in stride(from: shift, through: 0, by: -1) {
            if remainder.compare(to: shiftedModulus) != .orderedAscending {
                remainder = remainder.subtracting(shiftedModulus)
            }
            shiftedModulus.shiftRightOneBit()
        }

        return remainder
    }

    private func subtracting(_ other: BigUInt) -> BigUInt {
        precondition(compare(to: other) != .orderedAscending)

        var result = words
        var borrow: UInt64 = 0

        for index in 0..<result.count {
            let lhs = UInt64(result[index])
            let rhs = UInt64(index < other.words.count ? other.words[index] : 0) + borrow
            if lhs >= rhs {
                result[index] = UInt32(lhs - rhs)
                borrow = 0
            } else {
                result[index] = UInt32((UInt64(1) << 32) + lhs - rhs)
                borrow = 1
            }
        }

        var value = BigUInt()
        value.words = result
        value.normalize()
        return value
    }

    private static func modMultiply(_ lhs: BigUInt, _ rhs: BigUInt, modulus: BigUInt) -> BigUInt {
        lhs.multiplied(by: rhs).remainder(dividingBy: modulus)
    }
}
