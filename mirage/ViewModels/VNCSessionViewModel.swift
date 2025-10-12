import SwiftUI
import Combine


@MainActor
final class VNCSessionViewModel: ObservableObject, Identifiable {
    enum ViewState: Equatable {
        case idle
        case connecting
        case connected
        case error(String)
    }

    struct AlertMessage: Identifiable, Equatable {
        let id = UUID()
        let title: String
        let message: String
    }

    struct RemoteDisplayMetrics {
        let scale: CGFloat
        let origin: CGPoint
        let imageSize: CGSize
        let remoteSize: CGSize

        func convertToRemote(location: CGPoint) -> CGPoint? {
            let relative = CGPoint(
                x: (location.x - origin.x) / scale,
                y: (location.y - origin.y) / scale
            )
            guard relative.x >= 0, relative.y >= 0,
                  relative.x < remoteSize.width,
                  relative.y < remoteSize.height else {
                return nil
            }
            return relative
        }

        var displayFrame: CGRect {
            CGRect(origin: origin, size: imageSize)
        }
    }

    let id: UUID
    let profile: VNCConnectionProfile

    @Published private(set) var state: ViewState = .idle
    @Published private(set) var currentFrame: CGImage?
    @Published private(set) var serverInfo: VNCServerInit?
    @Published private(set) var lastUpdated: Date?
    @Published var alertMessage: AlertMessage?

    private let client = VNCClient()
    private var connectionTask: Task<Void, Never>?
    private var frameTask: Task<Void, Never>?
    private var pointerState = PointerState()

    private struct PointerState {
        var lastRemotePoint: CGPoint?
    }

    init(profile: VNCConnectionProfile) {
        self.profile = profile
        self.id = profile.id
    }

    deinit {
        print("[VNCSession] deinit for \(profile.host):\(profile.port)")
        frameTask?.cancel()
        connectionTask?.cancel()
        let currentClient = client
        Task { await currentClient.disconnect() }
    }

    func connect() {
        guard connectionTask == nil else { return }
        print("[VNCSession] connect requested for \(profile.host):\(profile.port)")
        state = .connecting
        alertMessage = nil

        frameTask = Task { [weak self] in
            guard let self else { return }
            print("[VNCSession] frame stream started")
            let frameStream = await self.client.makeFrameStream()
            do {
                for try await frame in frameStream {
                    await MainActor.run {
                        self.currentFrame = frame.image
                        self.lastUpdated = frame.timestamp
                    }
                    print("[VNCSession] received frame at \(frame.timestamp)")
                }
            } catch {
                await self.handle(error: error)
            }
            await MainActor.run {
                self.frameTask = nil
            }
            print("[VNCSession] frame stream ended")
        }

        connectionTask = Task { [weak self] in
            guard let self else { return }
            do {
                let info = try await self.client.connect(with: self.profile)
                await MainActor.run {
                    self.serverInfo = info
                    self.state = .connected
                }
                print("[VNCSession] connected with framebuffer \(info.framebufferWidth)x\(info.framebufferHeight)")
            } catch {
                await self.handle(error: error)
            }
            await MainActor.run {
                self.connectionTask = nil
            }
            print("[VNCSession] connection task completed")
        }
    }

    func disconnect() {
        print("[VNCSession] disconnect requested")
        connectionTask?.cancel()
        connectionTask = nil
        frameTask?.cancel()
        frameTask = nil
        pointerState = PointerState()

        Task { await client.disconnect() }
        state = .idle
    }

    func handlePointer(location: CGPoint, in viewSize: CGSize, phase: DragPhase) {
        guard let metrics = displayMetrics(for: viewSize) else { return }
        var targetPoint = metrics.convertToRemote(location: location)
        if targetPoint == nil, phase == .ended {
            targetPoint = pointerState.lastRemotePoint
        }
        guard let targetPoint else { return }

        pointerState.lastRemotePoint = targetPoint
        let xValue = max(0, min(targetPoint.x, CGFloat(UInt16.max)))
        let yValue = max(0, min(targetPoint.y, CGFloat(UInt16.max)))
        let clampedX = UInt16(xValue.rounded())
        let clampedY = UInt16(yValue.rounded())
        let isPressed = phase != .ended
        let buttonMask: UInt8 = isPressed ? 1 : 0

        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: buttonMask)
        }
    }

    func sendKeyEvent(key: UInt32, isDown: Bool) {
        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendKeyEvent(key: key, down: isDown)
        }
    }

    func displayMetrics(for viewSize: CGSize) -> RemoteDisplayMetrics? {
        guard let serverInfo else { return nil }
        let remoteSize = CGSize(
            width: CGFloat(serverInfo.framebufferWidth),
            height: CGFloat(serverInfo.framebufferHeight)
        )
        guard remoteSize.width > 0, remoteSize.height > 0 else { return nil }
        let scale = min(viewSize.width / remoteSize.width, viewSize.height / remoteSize.height)
        let imageSize = CGSize(width: remoteSize.width * scale, height: remoteSize.height * scale)
        let origin = CGPoint(
            x: (viewSize.width - imageSize.width) / 2,
            y: (viewSize.height - imageSize.height) / 2
        )
        return RemoteDisplayMetrics(scale: scale, origin: origin, imageSize: imageSize, remoteSize: remoteSize)
    }

    private func handle(error: Error) async {
        await client.disconnect()
        print("[VNCSession] error: \(error)")
        await MainActor.run {
            let message: String
            if let vncError = error as? VNCClientError {
                message = vncError.errorDescription ?? "未知错误"
            } else {
                message = error.localizedDescription
            }
            self.alertMessage = AlertMessage(title: "连接错误", message: message)
            self.state = .error(message)
            self.currentFrame = nil
            self.connectionTask = nil
            self.frameTask = nil
        }
    }

    enum DragPhase {
        case began
        case changed
        case ended
    }
}
