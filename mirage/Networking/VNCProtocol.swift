import Foundation
import CoreGraphics

enum VNCClientError: LocalizedError {
    case unableToResolveHost
    case connectionFailed(Error?)
    case handshakeFailed(String)
    case unsupportedSecurityType
    case authenticationRequired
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
        case .unsupportedSecurityType:
            return "服务器不支持当前客户端的认证方式"
        case .authenticationRequired:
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

struct VNCPixelFormat: Sendable, Equatable {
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
    static func == (lhs: VNCPixelFormat, rhs: VNCPixelFormat) -> Bool {
        lhs.bitsPerPixel == rhs.bitsPerPixel &&
        lhs.depth == rhs.depth &&
        lhs.bigEndianFlag == rhs.bigEndianFlag &&
        lhs.trueColourFlag == rhs.trueColourFlag &&
        lhs.redMax == rhs.redMax &&
        lhs.greenMax == rhs.greenMax &&
        lhs.blueMax == rhs.blueMax &&
        lhs.redShift == rhs.redShift &&
        lhs.greenShift == rhs.greenShift &&
        lhs.blueShift == rhs.blueShift &&
        lhs.padding.0 == rhs.padding.0 &&
        lhs.padding.1 == rhs.padding.1 &&
        lhs.padding.2 == rhs.padding.2
    }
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

struct VNCServerInit: Sendable, Equatable {
    let framebufferWidth: UInt16
    let framebufferHeight: UInt16
    let pixelFormat: VNCPixelFormat
    let desktopName: String
}

extension VNCServerInit {
    static func == (lhs: VNCServerInit, rhs: VNCServerInit) -> Bool {
        lhs.framebufferWidth == rhs.framebufferWidth &&
        lhs.framebufferHeight == rhs.framebufferHeight &&
        lhs.pixelFormat == rhs.pixelFormat &&
        lhs.desktopName == rhs.desktopName
    }
}

struct VNCFrame: Sendable {
    let image: CGImage
    let timestamp: Date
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
