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

    func fill(rect: VNCFramebufferUpdateRect, with pixelBytes: Data) {
        let bytesPerPixel = pixelFormat.bytesPerPixel
        guard bytesPerPixel > 0, pixelBytes.count >= bytesPerPixel else { return }

        let rectWidth = Int(rect.width)
        let rectHeight = Int(rect.height)
        let originX = Int(rect.x)
        let originY = Int(rect.y)

        guard rectWidth > 0, rectHeight > 0 else { return }

        storage.withUnsafeMutableBytes { dstPtr in
            guard let dstBase = dstPtr.baseAddress else { return }

            let totalWidth = width
            pixelBytes.withUnsafeBytes { colorPtr in
                guard let colorBase = colorPtr.baseAddress else { return }

                for row in 0..<rectHeight {
                    let destinationRow = originY + row
                    let rowOffset = (destinationRow * totalWidth + originX) * bytesPerPixel
                    let rowPointer = dstBase.advanced(by: rowOffset)
                    for column in 0..<rectWidth {
                        memcpy(rowPointer.advanced(by: column * bytesPerPixel), colorBase, bytesPerPixel)
                    }
                }
            }
        }
    }

    func copy(rect: VNCFramebufferUpdateRect, fromX: Int, fromY: Int) {
        let bytesPerPixel = pixelFormat.bytesPerPixel
        guard bytesPerPixel > 0 else { return }

        let rectWidth = Int(rect.width)
        let rectHeight = Int(rect.height)
        let destinationX = Int(rect.x)
        let destinationY = Int(rect.y)

        guard rectWidth > 0, rectHeight > 0 else { return }
        guard destinationX >= 0, destinationY >= 0, fromX >= 0, fromY >= 0 else { return }
        guard destinationX + rectWidth <= width,
              destinationY + rectHeight <= height,
              fromX + rectWidth <= width,
              fromY + rectHeight <= height else { return }

        storage.withUnsafeMutableBytes { bytes in
            guard let base = bytes.baseAddress else { return }
            for row in 0..<rectHeight {
                let srcRow = fromY + row
                let dstRow = destinationY + row
                let sourceOffset = (srcRow * width + fromX) * bytesPerPixel
                let destinationOffset = (dstRow * width + destinationX) * bytesPerPixel
                memmove(
                    base.advanced(by: destinationOffset),
                    base.advanced(by: sourceOffset),
                    rectWidth * bytesPerPixel
                )
            }
        }
    }

    func makeImage(croppingTo rect: CGRect? = nil) -> CGImage? {
        let bytesPerRow = width * pixelFormat.bytesPerPixel
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.noneSkipFirst.rawValue)
            .union(.byteOrder32Little)
        guard let provider = CGDataProvider(data: storage as CFData) else { return nil }
        guard let image = CGImage(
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
        ) else {
            return nil
        }

        guard let rect else { return image }

        let normalizedRect = CGRect(
            x: max(0, min(rect.origin.x.rounded(.down), CGFloat(width - 1))),
            y: max(0, min(rect.origin.y.rounded(.down), CGFloat(height - 1))),
            width: max(0, min(rect.width.rounded(.up), CGFloat(width))),
            height: max(0, min(rect.height.rounded(.up), CGFloat(height)))
        ).integral

        guard normalizedRect.width > 0, normalizedRect.height > 0 else {
            return image
        }

        return image.cropping(to: normalizedRect) ?? image
    }
}
