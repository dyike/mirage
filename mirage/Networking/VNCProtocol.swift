import Foundation
import CoreGraphics

enum VNCClientError: LocalizedError {
    case unableToResolveHost
    case connectionFailed(Error?)
    case handshakeFailed(String)
    case unsupportedSecurityType(String?)
    case authenticationRequired(String?)
    case authenticationFailed
    case protocolViolation(String)
    case connectionClosed

    var errorDescription: String? {
        switch self {
        case .unableToResolveHost:
            return "无法解析服务器地址"
        case .connectionFailed(let error):
            return "连接服务器失败: \(error?.localizedDescription ?? "未知错误")"
        case .handshakeFailed(let reason):
            return "握手失败: \(reason)"
        case .unsupportedSecurityType(let details):
            if let details, details.isEmpty == false {
                return "服务器不支持当前客户端的认证方式: \(details)"
            }
            return "服务器不支持当前客户端的认证方式"
        case .authenticationRequired(let details):
            if let details, details.isEmpty == false {
                return details
            }
            return "服务器需要密码"
        case .authenticationFailed:
            return "密码错误或认证失败"
        case .protocolViolation(let message):
            return "协议错误: \(message)"
        case .connectionClosed:
            return "连接已关闭"
        }
    }
}

struct VNCPixelFormat: Sendable {
    var bitsPerPixel: UInt8
    var depth: UInt8
    var bigEndianFlag: UInt8
    var trueColourFlag: UInt8
    var redMax: UInt16
    var greenMax: UInt16
    var blueMax: UInt16
    var redShift: UInt8
    var greenShift: UInt8
    var blueShift: UInt8
    var padding: (UInt8, UInt8, UInt8)

    static let clientPreferred = VNCPixelFormat(
        bitsPerPixel: 32,
        depth: 24,
        bigEndianFlag: 0,
        trueColourFlag: 1,
        redMax: 255,
        greenMax: 255,
        blueMax: 255,
        redShift: 16,
        greenShift: 8,
        blueShift: 0,
        padding: (0, 0, 0)
    )
}

extension VNCPixelFormat {
    var bytesPerPixel: Int { Int(bitsPerPixel) / 8 }

    func encode() -> Data {
        var data = Data()
        data.append(bitsPerPixel)
        data.append(depth)
        data.append(bigEndianFlag)
        data.append(trueColourFlag)
        data.append(contentsOf: redMax.bigEndianBytes)
        data.append(contentsOf: greenMax.bigEndianBytes)
        data.append(contentsOf: blueMax.bigEndianBytes)
        data.append(redShift)
        data.append(greenShift)
        data.append(blueShift)
        data.append(padding.0)
        data.append(padding.1)
        data.append(padding.2)
        return data
    }
}

struct VNCServerInit: Sendable {
    let framebufferWidth: UInt16
    let framebufferHeight: UInt16
    let pixelFormat: VNCPixelFormat
    let desktopName: String
}

struct VNCFrame: Sendable {
    let image: CGImage
    let timestamp: Date
}

struct VNCCursorShape: Sendable {
    let image: CGImage
    let hotspot: CGPoint
}

struct VNCDisplay: Sendable, Identifiable, Equatable {
    let id: UInt32
    let x: Int
    let y: Int
    let width: Int
    let height: Int
    let flags: UInt32

    var size: CGSize { CGSize(width: width, height: height) }

    var frame: CGRect { CGRect(x: x, y: y, width: width, height: height) }

    var isPrimary: Bool {
        (flags & 0x1) != 0
    }
}

struct VNCFramebufferUpdateRect: Sendable {
    let x: UInt16
    let y: UInt16
    let width: UInt16
    let height: UInt16
    let encoding: Int32
}

enum VNCEncodingType {
    static func name(for encoding: Int32) -> String {
        switch encoding {
        case 0:
            return "Raw"
        case 1:
            return "CopyRect"
        case 6:
            return "Zlib"
        case 7:
            return "Tight"
        case 16:
            return "ZRLE"
        case Int32(bitPattern: 0xFFFFFEC6):
            return "CursorWithAlpha"
        case Int32(bitPattern: 0xFFFFFEC7):
            return "ContinuousUpdates"
        case Int32(bitPattern: 0xFFFFFEC8):
            return "Fence"
        case Int32(bitPattern: 0xFFFFFF21):
            return "DesktopSize"
        case Int32(bitPattern: 0xFFFFFEFF):
            return "DesktopSizeLegacy"
        case Int32(bitPattern: 0xFFFFFECC):
            return "ExtendedDesktopSize"
        case Int32(bitPattern: 0xFFFFFEFE):
            return "ExtendedDesktopSizeLegacy"
        default:
            return "Encoding\(encoding)"
        }
    }
}

enum VNCSecurityType {
    static func name(for type: UInt32) -> String {
        switch type {
        case 0:
            return "Invalid"
        case 1:
            return "None"
        case 2:
            return "VNCAuth"
        case 16:
            return "Tight"
        case 18:
            return "TLS"
        case 19:
            return "VeNCrypt"
        case 20:
            return "SASL"
        case 21:
            return "MD5"
        case 22:
            return "xvp"
        case 30:
            return "AppleRemoteDesktop"
        case 31:
            return "Apple31"
        case 32:
            return "Apple32"
        case 33:
            return "Apple33"
        case 34:
            return "Apple34"
        case 35:
            return "Apple35"
        case 36:
            return "Apple36"
        case 256:
            return "Plain"
        case 257:
            return "TLSNone"
        case 258:
            return "TLSVnc"
        case 259:
            return "TLSPlain"
        case 260:
            return "X509None"
        case 261:
            return "X509Vnc"
        case 262:
            return "X509Plain"
        default:
            return "Type\(type)"
        }
    }

    static func describeList<S: Sequence>(_ values: S) -> String where S.Element == UInt32 {
        values
            .map { "\(name(for: $0))(\($0))" }
            .joined(separator: ", ")
    }
}
