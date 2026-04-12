import Foundation
import Security
import CryptoKit
import CommonCrypto
import JavaScriptCore

enum VNCAppleRemoteDesktopAuthentication {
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
        case scriptUnavailable
        case modPowFailed
    }

    static func makeResponse(username: String, password: String, challenge: Challenge) throws -> Response {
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
        let sharedSecretDigest = Insecure.MD5.hash(data: agreement.sharedSecret)
        let sharedSecretKey = Data(sharedSecretDigest)
        let credentials = try makeCredentialBlock(username: username, password: password)
        let cipherText = try aes128ECBEncrypt(credentials, key: sharedSecretKey)

        return Response(cipherText: cipherText, publicKey: agreement.publicKey)
    }
}

private extension VNCAppleRemoteDesktopAuthentication {
    struct KeyAgreement {
        let publicKey: Data
        let sharedSecret: Data
    }

    static func makeKeyAgreement(generator: Data, prime: Data, peerKey: Data, keySize: Int) throws -> KeyAgreement {
        let runtime = try BigIntRuntime.shared()

        for _ in 0..<128 {
            let privateKey = try randomPrivateKey(lessThan: prime, width: keySize)
            let publicKey = try runtime.modPow(base: generator, exponent: privateKey, modulus: prime)
            guard publicKey.count == keySize else { continue }

            let sharedSecret = try runtime.modPow(base: peerKey, exponent: privateKey, modulus: prime)
            guard sharedSecret.isEmpty == false else { continue }

            return KeyAgreement(publicKey: publicKey, sharedSecret: sharedSecret)
        }

        throw Error.keyGenerationFailed
    }

    static func randomPrivateKey(lessThan upperBound: Data, width: Int) throws -> Data {
        precondition(width > 0)

        var bytes = Data(count: width)

        for _ in 0..<512 {
            let status = bytes.withUnsafeMutableBytes { randomBytes in
                guard let baseAddress = randomBytes.baseAddress else { return errSecParam }
                return SecRandomCopyBytes(kSecRandomDefault, width, baseAddress)
            }

            guard status == errSecSuccess else {
                throw Error.keyGenerationFailed
            }

            guard bytes.first != 0, bytes.lexicographicallyPrecedes(upperBound) else { continue }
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

private final class BigIntRuntime {
    private static let script = """
    function mirageHexToBigInt(hex) {
      if (!hex || hex.length === 0) { return 0n; }
      return BigInt('0x' + hex);
    }

    function mirageBigIntToHex(value) {
      if (value === 0n) { return ''; }
      let hex = value.toString(16);
      return (hex.length % 2 === 0) ? hex : '0' + hex;
    }

    function mirageModPow(baseHex, exponentHex, modulusHex) {
      let base = mirageHexToBigInt(baseHex);
      let exponent = mirageHexToBigInt(exponentHex);
      let modulus = mirageHexToBigInt(modulusHex);

      if (modulus === 0n) { return null; }

      let result = 1n;
      base = base % modulus;

      while (exponent > 0n) {
        if ((exponent & 1n) === 1n) {
          result = (result * base) % modulus;
        }

        exponent >>= 1n;
        base = (base * base) % modulus;
      }

      return mirageBigIntToHex(result);
    }
    """

    private let context: JSContext
    private let modPowFunction: JSValue

    private init?() {
        guard let context = JSContext() else { return nil }
        context.evaluateScript(Self.script)
        guard let modPow = context.objectForKeyedSubscript("mirageModPow"), modPow.isObject else {
            return nil
        }

        self.context = context
        self.modPowFunction = modPow
    }

    static func shared() throws -> BigIntRuntime {
        if let runtime = Cached.instance {
            return runtime
        }

        guard let runtime = BigIntRuntime() else {
            throw VNCAppleRemoteDesktopAuthentication.Error.scriptUnavailable
        }

        Cached.instance = runtime
        return runtime
    }

    func modPow(base: Data, exponent: Data, modulus: Data) throws -> Data {
        let args = [base.hexString, exponent.hexString, modulus.hexString]
        guard let value = modPowFunction.call(withArguments: args),
              value.isNull == false,
              value.isUndefined == false,
              let hex = value.toString() else {
            throw VNCAppleRemoteDesktopAuthentication.Error.modPowFailed
        }

        return Data(hexString: hex)
    }

    private enum Cached {
        static var instance: BigIntRuntime?
    }
}

private extension Data {
    var hexString: String {
        map { String(format: "%02x", $0) }.joined()
    }

    init(hexString: String) {
        let normalized = hexString.count.isMultiple(of: 2) ? hexString : "0" + hexString
        var result = Data()
        result.reserveCapacity(normalized.count / 2)

        var index = normalized.startIndex
        while index < normalized.endIndex {
            let next = normalized.index(index, offsetBy: 2)
            let byteString = normalized[index..<next]
            let byte = UInt8(byteString, radix: 16) ?? 0
            result.append(byte)
            index = next
        }

        self = result
    }
}
