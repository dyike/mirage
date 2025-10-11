import Foundation
import CoreGraphics

final class VNCFramebuffer {
    private(set) var width: Int
    private(set) var height: Int
    private(set) var pixelFormat: VNCPixelFormat
    private var storage: Data

    init(width: Int, height: Int, pixelFormat: VNCPixelFormat) {
        self.width = width
        self.height = height
        self.pixelFormat = pixelFormat
        self.storage = Data(count: width * height * pixelFormat.bytesPerPixel)
    }

    func update(rect: VNCFramebufferUpdateRect, payload: Data) {
        let bytesPerPixel = pixelFormat.bytesPerPixel
        let totalWidth = width
        payload.withUnsafeBytes { srcPtr in
            storage.withUnsafeMutableBytes { dstPtr in
                guard let srcBase = srcPtr.baseAddress, let dstBase = dstPtr.baseAddress else { return }
                for row in 0..<Int(rect.height) {
                    let destinationRow = Int(rect.y) + row
                    let destinationOffset = (destinationRow * totalWidth + Int(rect.x)) * bytesPerPixel
                    let sourceOffset = row * Int(rect.width) * bytesPerPixel
                    memcpy(dstBase.advanced(by: destinationOffset), srcBase.advanced(by: sourceOffset), Int(rect.width) * bytesPerPixel)
                }
            }
        }
    }

    func makeImage() -> CGImage? {
        let bytesPerRow = width * pixelFormat.bytesPerPixel
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.noneSkipFirst.rawValue)
            .union(.byteOrder32Little)
        guard let provider = CGDataProvider(data: storage as CFData) else { return nil }
        return CGImage(
            width: width,
            height: height,
            bitsPerComponent: 8,
            bitsPerPixel: pixelFormat.bytesPerPixel * 8,
            bytesPerRow: bytesPerRow,
            space: colorSpace,
            bitmapInfo: bitmapInfo,
            provider: provider,
            decode: nil,
            shouldInterpolate: true,
            intent: .defaultIntent
        )
    }
}
