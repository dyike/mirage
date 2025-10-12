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
        guard bytesPerPixel > 0 else { return }

        let rectWidth = Int(rect.width)
        let rectHeight = Int(rect.height)
        let originX = Int(rect.x)
        let originY = Int(rect.y)

        guard rectWidth > 0, rectHeight > 0 else { return }

        let expectedBytes = rectWidth * rectHeight * bytesPerPixel
        guard payload.count >= expectedBytes else { return }

        let maxCopyWidth = min(rectWidth, max(0, width - originX))
        let maxCopyHeight = min(rectHeight, max(0, height - originY))
        guard maxCopyWidth > 0, maxCopyHeight > 0 else { return }

        let totalWidth = width

        payload.withUnsafeBytes { srcPtr in
            storage.withUnsafeMutableBytes { dstPtr in
                guard let srcBase = srcPtr.baseAddress, let dstBase = dstPtr.baseAddress else { return }

                for row in 0..<maxCopyHeight {
                    let destinationRow = originY + row
                    let destinationOffset = (destinationRow * totalWidth + originX) * bytesPerPixel
                    let sourceOffset = row * rectWidth * bytesPerPixel
                    memcpy(
                        dstBase.advanced(by: destinationOffset),
                        srcBase.advanced(by: sourceOffset),
                        maxCopyWidth * bytesPerPixel
                    )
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
