import SwiftUI
import Combine
#if canImport(UIKit)
import UIKit
#endif


@MainActor
final class VNCSessionViewModel: ObservableObject, Identifiable {
    private static let verboseLoggingEnabled = false

    enum DisplaySelection: Equatable {
        case entireDesktop
        case display(UInt32)
    }

    struct SessionOptions {
        let showPointerOverlay: Bool
        let defaultTrackpadMode: Bool
        let defaultZoomLevel: SettingsStore.ZoomLevel
        let displayStrategy: SettingsStore.DisplayStrategy
        let rememberedDisplayID: UInt32?
        let rememberedEntireDesktop: Bool
        let rememberedZoomScale: CGFloat?
        let onDisplaySelectionChanged: ((DisplaySelection) -> Void)?
        let onZoomScaleChanged: ((CGFloat) -> Void)?

        init(
            showPointerOverlay: Bool = true,
            defaultTrackpadMode: Bool = false,
            defaultZoomLevel: SettingsStore.ZoomLevel = .fit,
            displayStrategy: SettingsStore.DisplayStrategy = .primary,
            rememberedDisplayID: UInt32? = nil,
            rememberedEntireDesktop: Bool = false,
            rememberedZoomScale: CGFloat? = nil,
            onDisplaySelectionChanged: ((DisplaySelection) -> Void)? = nil,
            onZoomScaleChanged: ((CGFloat) -> Void)? = nil
        ) {
            self.showPointerOverlay = showPointerOverlay
            self.defaultTrackpadMode = defaultTrackpadMode
            self.defaultZoomLevel = defaultZoomLevel
            self.displayStrategy = displayStrategy
            self.rememberedDisplayID = rememberedDisplayID
            self.rememberedEntireDesktop = rememberedEntireDesktop
            self.rememberedZoomScale = rememberedZoomScale
            self.onDisplaySelectionChanged = onDisplaySelectionChanged
            self.onZoomScaleChanged = onZoomScaleChanged
        }
    }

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
        let remoteOrigin: CGPoint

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
            return CGPoint(x: remoteOrigin.x + relative.x, y: remoteOrigin.y + relative.y)
        }

        func convertToView(remotePoint: CGPoint) -> CGPoint? {
            let relative = CGPoint(
                x: remotePoint.x - remoteOrigin.x,
                y: remotePoint.y - remoteOrigin.y
            )
            guard relative.x >= 0, relative.y >= 0,
                  relative.x <= remoteSize.width,
                  relative.y <= remoteSize.height else {
                return nil
            }
            return CGPoint(
                x: origin.x + relative.x * scale,
                y: origin.y + relative.y * scale
            )
        }

        var displayFrame: CGRect {
            CGRect(origin: origin, size: imageSize)
        }
    }

    let id: UUID
    let profile: VNCConnectionProfile
    private let options: SessionOptions

    @Published private(set) var state: ViewState = .idle
    @Published private(set) var currentFrame: CGImage?
    @Published private(set) var visibleFrame: CGImage?
    @Published private(set) var serverInfo: VNCServerInit?
    @Published private(set) var lastUpdated: Date?
    @Published var alertMessage: AlertMessage?
    @Published private(set) var availableDisplays: [VNCDisplay] = []
    @Published private(set) var selectedDisplayID: UInt32?
    @Published private(set) var zoomScale: CGFloat = 1.0
    @Published private(set) var panOffset: CGPoint = .zero
    @Published private(set) var pointerLocation: CGPoint?
    @Published private(set) var pointerIsPressed = false
    @Published private(set) var remoteCursor: VNCCursorShape?
    @Published private(set) var lastRemoteClipboard: String?

    private var client = VNCClient()
    private var connectionTask: Task<Void, Never>?
    private var frameTask: Task<Void, Never>?
    private var displayTask: Task<Void, Never>?
    private var cursorTask: Task<Void, Never>?
    private var clipboardTask: Task<Void, Never>?
    private var pointerState = PointerState()
    private var hasUserSelectedDisplay = false
    private var scrollAccumulator: CGSize = .zero

    private struct PointerState {
        var lastRemotePoint: CGPoint?
    }

    convenience init(profile: VNCConnectionProfile) {
        self.init(profile: profile, options: .init())
    }

    init(profile: VNCConnectionProfile, options: SessionOptions) {
        self.profile = profile
        self.id = UUID()
        self.options = options
    }

    nonisolated private static func debugLog(_ message: String) {
        guard Self.verboseLoggingEnabled else { return }
        print("[VNCSession] \(message)")
    }

    deinit {
        Self.debugLog("deinit for \(profile.host):\(profile.port)")
        frameTask?.cancel()
        connectionTask?.cancel()
        displayTask?.cancel()
        cursorTask?.cancel()
        clipboardTask?.cancel()
        let currentClient = client
        Task { await currentClient.disconnect() }
    }

    func connect() {
        guard connectionTask == nil else { return }
        let previousClient = client
        client = VNCClient()
        Self.debugLog("connect requested for \(profile.host):\(profile.port)")
        state = .connecting
        alertMessage = nil
        hasUserSelectedDisplay = false
        pointerState = PointerState()
        pointerLocation = nil
        pointerIsPressed = false
        frameTask?.cancel()
        frameTask = nil
        displayTask?.cancel()
        displayTask = nil
        cursorTask?.cancel()
        cursorTask = nil
        clipboardTask?.cancel()
        clipboardTask = nil
        connectionTask?.cancel()
        connectionTask = nil
        currentFrame = nil
        visibleFrame = nil
        lastUpdated = nil
        serverInfo = nil
        availableDisplays = []
        selectedDisplayID = nil
        zoomScale = 1.0
        panOffset = .zero
        scrollAccumulator = .zero
        remoteCursor = nil
        lastRemoteClipboard = nil

        displayTask = Task { [weak self] in
            guard let self else { return }
            let displayStream = await self.client.makeDisplayStream()
            for await displays in displayStream {
                await MainActor.run {
                    let previousSelection = self.selectedDisplayID
                    self.availableDisplays = displays
                    if !self.hasUserSelectedDisplay {
                        self.selectedDisplayID = self.preferredDisplayID(from: displays)
                    } else if let selected = self.selectedDisplayID,
                              displays.contains(where: { $0.id == selected }) == false {
                        self.selectedDisplayID = self.preferredDisplayID(from: displays)
                    }
                    if previousSelection != self.selectedDisplayID {
                        self.pointerState = PointerState()
                        self.pointerLocation = nil
                        self.pointerIsPressed = false
                        self.currentFrame = nil
                        self.visibleFrame = nil
                    }
                    self.refreshVisibleFrame()
                    if self.state == .connected {
                        self.requestFramebufferForCurrentSelection()
                    }
                }
            }
            await MainActor.run {
                self.displayTask = nil
            }
        }

        frameTask = Task { [weak self] in
            guard let self else { return }
            Self.debugLog("frame stream started")
            let frameStream = await self.client.makeFrameStream()
            do {
                for try await frame in frameStream {
                    await MainActor.run {
                        self.currentFrame = frame.image
                        self.lastUpdated = frame.timestamp
                        self.refreshVisibleFrame()
                    }
                    Self.debugLog("received frame at \(frame.timestamp)")
                }
            } catch {
                await self.handle(error: error)
            }
            await MainActor.run {
                self.frameTask = nil
            }
            Self.debugLog("frame stream ended")
        }

        cursorTask = Task { [weak self] in
            guard let self else { return }
            let cursorStream = await self.client.makeCursorStream()
            for await cursor in cursorStream {
                await MainActor.run {
                    self.remoteCursor = cursor
                }
            }
            await MainActor.run {
                self.cursorTask = nil
            }
        }

        clipboardTask = Task { [weak self] in
            guard let self else { return }
            let clipboardStream = await self.client.makeClipboardStream()
            for await text in clipboardStream {
                await MainActor.run {
                    self.applyRemoteClipboard(text)
                }
            }
            await MainActor.run {
                self.clipboardTask = nil
            }
        }

        connectionTask = Task { [weak self] in
            guard let self else { return }
            do {
                if previousClient !== self.client {
                    await previousClient.disconnect()
                    try? await Task.sleep(nanoseconds: 200_000_000)
                }
                let info = try await self.client.connect(with: self.profile)
                await MainActor.run {
                    self.serverInfo = info
                    self.state = .connected
                    self.refreshVisibleFrame()
                    self.requestFramebufferForCurrentSelection()
                }
                Self.debugLog("connected with framebuffer \(info.framebufferWidth)x\(info.framebufferHeight)")
            } catch {
                await self.handle(error: error)
            }
            await MainActor.run {
                self.connectionTask = nil
            }
            Self.debugLog("connection task completed")
        }
    }

    func disconnect() {
        Self.debugLog("disconnect requested")
        connectionTask?.cancel()
        connectionTask = nil
        frameTask?.cancel()
        frameTask = nil
        displayTask?.cancel()
        displayTask = nil
        cursorTask?.cancel()
        cursorTask = nil
        clipboardTask?.cancel()
        clipboardTask = nil
        pointerState = PointerState()
        pointerLocation = nil
        pointerIsPressed = false

        Task { await client.disconnect() }
        state = .idle
        currentFrame = nil
        visibleFrame = nil
        lastUpdated = nil
        availableDisplays = []
        selectedDisplayID = nil
        serverInfo = nil
        hasUserSelectedDisplay = false
        zoomScale = 1.0
        panOffset = .zero
        scrollAccumulator = .zero
        lastRemoteClipboard = nil
    }

    func handlePointer(location: CGPoint, in viewSize: CGSize, phase: DragPhase) {
        guard let metrics = displayMetrics(for: viewSize) else { return }
        var targetPoint = metrics.convertToRemote(location: location)
        if targetPoint == nil, phase == .ended {
            targetPoint = pointerState.lastRemotePoint
        }
        guard let targetPoint else { return }

        pointerState.lastRemotePoint = targetPoint
        pointerLocation = targetPoint
        pointerIsPressed = phase != .ended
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

    func setKeyPressed(_ key: UInt32, pressed: Bool) {
        sendKeyEvent(key: key, isDown: pressed)
    }

    func tapKey(_ key: UInt32) {
        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendKeyEvent(key: key, down: true)
            try? await self.client.sendKeyEvent(key: key, down: false)
        }
    }

    func sendText(_ text: String) {
        guard !text.isEmpty else { return }
        Task { [weak self] in
            guard let self else { return }
            for scalar in text.unicodeScalars {
                guard let keysym = self.keysym(forTextScalar: scalar) else { continue }
                try? await self.client.sendKeyEvent(key: keysym, down: true)
                try? await self.client.sendKeyEvent(key: keysym, down: false)
            }
        }
    }

    func sendBackspace() {
        Task { [weak self] in
            guard let self else { return }
            let backspace: UInt32 = 0xFF08
            try? await self.client.sendKeyEvent(key: backspace, down: true)
            try? await self.client.sendKeyEvent(key: backspace, down: false)
        }
    }

    func displayMetrics(for viewSize: CGSize) -> RemoteDisplayMetrics? {
        let rect = currentDisplayRect()
        guard rect.width > 0, rect.height > 0 else { return nil }
        let remoteSize = CGSize(width: rect.width, height: rect.height)
        guard remoteSize.width > 0, remoteSize.height > 0 else { return nil }
        let baseScale = min(viewSize.width / remoteSize.width, viewSize.height / remoteSize.height)
        let appliedScale = baseScale * zoomScale
        let imageSize = CGSize(width: remoteSize.width * appliedScale, height: remoteSize.height * appliedScale)
        let origin = CGPoint(
            x: (viewSize.width - imageSize.width) / 2 + panOffset.x,
            y: (viewSize.height - imageSize.height) / 2 + panOffset.y
        )
        return RemoteDisplayMetrics(
            scale: appliedScale,
            origin: origin,
            imageSize: imageSize,
            remoteSize: remoteSize,
            remoteOrigin: CGPoint(x: rect.origin.x, y: rect.origin.y)
        )
    }

    func pointerPosition(in viewSize: CGSize) -> CGPoint? {
        guard let pointerLocation,
              let metrics = displayMetrics(for: viewSize),
              let viewPoint = metrics.convertToView(remotePoint: pointerLocation) else {
            return nil
        }
        return viewPoint
    }

    var shouldShowPointerOverlay: Bool {
        options.showPointerOverlay
    }

    var defaultTrackpadModeEnabled: Bool {
        options.defaultTrackpadMode
    }

    func remoteCursorOverlay(in viewSize: CGSize) -> RemoteCursorOverlay? {
        guard options.showPointerOverlay,
              let cursor = remoteCursor,
              let pointerPoint = pointerPosition(in: viewSize),
              let metrics = displayMetrics(for: viewSize) else {
            return nil
        }
        let scale = metrics.scale
        guard scale > 0 else { return nil }
        let width = CGFloat(cursor.image.width) * scale
        let height = CGFloat(cursor.image.height) * scale
        let origin = CGPoint(
            x: pointerPoint.x - cursor.hotspot.x * scale,
            y: pointerPoint.y - cursor.hotspot.y * scale
        )
        let frame = CGRect(origin: origin, size: CGSize(width: width, height: height))
        return RemoteCursorOverlay(image: cursor.image, frame: frame)
    }

    func initializePointerIfNeeded() {
        _ = ensurePointerLocation()
    }

    func movePointer(by viewTranslation: CGSize, in viewSize: CGSize, isPressed: Bool) {
        guard state == .connected else { return }
        guard viewTranslation.width != 0 || viewTranslation.height != 0 else {
            pointerIsPressed = isPressed
            return
        }
        guard let metrics = displayMetrics(for: viewSize), metrics.scale != 0 else { return }
        guard var location = ensurePointerLocation() else { return }

        let deltaX = viewTranslation.width / metrics.scale
        let deltaY = viewTranslation.height / metrics.scale
        location.x += deltaX
        location.y += deltaY

        let rect = currentDisplayRect()
        guard rect.width > 0, rect.height > 0 else { return }
        let minX = rect.minX
        let maxX = rect.maxX - 1
        let minY = rect.minY
        let maxY = rect.maxY - 1
        location.x = min(max(location.x, minX), maxX)
        location.y = min(max(location.y, minY), maxY)

        pointerLocation = location
        pointerState.lastRemotePoint = location
        pointerIsPressed = isPressed

        let clampedX = UInt16(clamping: Int(location.x.rounded()))
        let clampedY = UInt16(clamping: Int(location.y.rounded()))
        let mask: UInt8 = isPressed ? 1 : 0

        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: mask)
        }
    }

    func setPointerPressed(_ pressed: Bool) {
        guard state == .connected else { return }
        guard let location = ensurePointerLocation() else { return }
        pointerIsPressed = pressed
        pointerState.lastRemotePoint = location
        let clampedX = UInt16(clamping: Int(location.x.rounded()))
        let clampedY = UInt16(clamping: Int(location.y.rounded()))
        let mask: UInt8 = pressed ? 1 : 0
        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: mask)
        }
    }

    func handleScroll(delta viewDelta: CGSize, in viewSize: CGSize) {
        guard state == .connected else { return }
        guard let metrics = displayMetrics(for: viewSize), metrics.scale != 0 else { return }
        guard let location = ensurePointerLocation() else { return }

        let remoteDelta = CGSize(
            width: viewDelta.width / metrics.scale,
            height: viewDelta.height / metrics.scale
        )

        scrollAccumulator.width += remoteDelta.width
        scrollAccumulator.height += remoteDelta.height

        let verticalThreshold: CGFloat = 6
        let horizontalThreshold: CGFloat = 14

        let verticalSteps = extractScrollSteps(from: &scrollAccumulator.height, threshold: verticalThreshold)
        let horizontalSteps = extractScrollSteps(from: &scrollAccumulator.width, threshold: horizontalThreshold)

        guard verticalSteps != 0 || horizontalSteps != 0 else { return }

        let clampedX = UInt16(clamping: Int(location.x.rounded()))
        let clampedY = UInt16(clamping: Int(location.y.rounded()))

        Task { [weak self] in
            guard let self else { return }
            let client = self.client
            if verticalSteps != 0 {
                let mask: UInt8 = verticalSteps > 0 ? 0x10 : 0x08
                for _ in 0..<abs(verticalSteps) {
                    try? await client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: mask)
                    try? await client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: 0)
                }
            }
            if horizontalSteps != 0 {
                let mask: UInt8 = horizontalSteps > 0 ? 0x40 : 0x20
                for _ in 0..<abs(horizontalSteps) {
                    try? await client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: mask)
                    try? await client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: 0)
                }
            }
        }
    }

    func performClick(clickCount: Int = 1) {
        performPointerClick(buttonMask: 1, clickCount: clickCount)
    }

    func performSecondaryClick(clickCount: Int = 1) {
        performPointerClick(buttonMask: 0x04, clickCount: clickCount)
    }

    private func performPointerClick(buttonMask: UInt8, clickCount: Int) {
        guard state == .connected else { return }
        guard let location = ensurePointerLocation() else { return }
        let clampedX = UInt16(clamping: Int(location.x.rounded()))
        let clampedY = UInt16(clamping: Int(location.y.rounded()))

        Task { [weak self] in
            guard let self else { return }
            let iterations = max(1, clickCount)
            for _ in 0..<iterations {
                await MainActor.run { self.pointerIsPressed = true }
                try? await self.client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: buttonMask)
                try? await self.client.sendPointerEvent(x: clampedX, y: clampedY, buttonMask: 0)
            }
            await MainActor.run { self.pointerIsPressed = false }
        }
    }

    func syncClipboardToServer() {
        #if canImport(UIKit)
        guard let text = UIPasteboard.general.string, text.isEmpty == false else { return }
        Task { [weak self] in
            guard let self else { return }
            try? await self.client.sendClientCutText(text)
        }
        #endif
    }

    private func handle(error: Error) async {
        await client.disconnect()
        Self.debugLog("error: \(error)")
        await MainActor.run {
            let message: String
            if let vncError = error as? VNCClientError {
                message = vncError.errorDescription ?? "未知错误"
            } else {
                message = error.localizedDescription
            }
            let friendly = Self.sanitizeErrorMessage(message)
            self.alertMessage = AlertMessage(title: "连接错误", message: friendly)
            self.state = .error(friendly)
            self.currentFrame = nil
            self.visibleFrame = nil
            self.availableDisplays = []
            self.selectedDisplayID = nil
            self.hasUserSelectedDisplay = false
            self.pointerState = PointerState()
            self.pointerLocation = nil
            self.pointerIsPressed = false
            self.connectionTask = nil
            self.frameTask = nil
            self.displayTask = nil
            self.scrollAccumulator = .zero
        }
    }

    func selectDisplay(id: UInt32) {
        Self.debugLog("user selected display id=\(id)")
        selectedDisplayID = id
        pointerState = PointerState()
        pointerLocation = nil
        pointerIsPressed = false
        hasUserSelectedDisplay = true
        zoomScale = 1.0
        panOffset = .zero
        currentFrame = nil
        visibleFrame = nil
        refreshVisibleFrame()
        requestFramebufferForCurrentSelection()
        options.onDisplaySelectionChanged?(.display(id))
    }

    func selectEntireDesktop() {
        Self.debugLog("user selected entire desktop")
        selectedDisplayID = nil
        pointerState = PointerState()
        pointerLocation = nil
        pointerIsPressed = false
        hasUserSelectedDisplay = true
        zoomScale = 1.0
        panOffset = .zero
        currentFrame = nil
        visibleFrame = nil
        refreshVisibleFrame()
        requestFramebufferForCurrentSelection()
        options.onDisplaySelectionChanged?(.entireDesktop)
    }

    func setZoom(scale: CGFloat) {
        let clamped = max(1.0, min(4.0, scale))
        guard abs(clamped - zoomScale) > 0.001 else { return }
        zoomScale = clamped
        panOffset = .zero
        options.onZoomScaleChanged?(clamped)
    }

    func applyPreferredInitialZoom(in viewSize: CGSize) {
        guard let remoteSize = remoteDisplaySize(),
              remoteSize.width > 0,
              remoteSize.height > 0,
              viewSize.width > 0,
              viewSize.height > 0 else {
            return
        }

        let targetScale: CGFloat
        switch options.defaultZoomLevel {
        case .fit:
            targetScale = 1.0
        case .fill:
            let fitScale = min(viewSize.width / remoteSize.width, viewSize.height / remoteSize.height)
            let fillScale = max(viewSize.width / remoteSize.width, viewSize.height / remoteSize.height)
            targetScale = fitScale > 0 ? fillScale / fitScale : 1.0
        case .custom:
            targetScale = options.rememberedZoomScale ?? 1.0
        }

        setZoom(scale: targetScale)
    }

    func panLimits(for viewSize: CGSize) -> CGPoint {
        guard viewSize.width > 0, viewSize.height > 0,
              let remoteSize = remoteDisplaySize(),
              remoteSize.width > 0, remoteSize.height > 0 else {
            return .zero
        }

        let baseScale = min(viewSize.width / remoteSize.width, viewSize.height / remoteSize.height)
        let appliedScale = baseScale * zoomScale
        let imageWidth = remoteSize.width * appliedScale
        let imageHeight = remoteSize.height * appliedScale

        let limitX = max(0, (imageWidth - viewSize.width) / 2)
        let limitY = max(0, (imageHeight - viewSize.height) / 2)
        return CGPoint(x: limitX, y: limitY)
    }

    func canPan(in viewSize: CGSize) -> Bool {
        let limits = panLimits(for: viewSize)
        return limits.x > 0 || limits.y > 0
    }

    func updatePan(initialOffset: CGPoint, translation: CGSize, in viewSize: CGSize) {
        let limits = panLimits(for: viewSize)
        guard limits.x > 0 || limits.y > 0 else {
            panOffset = .zero
            return
        }

        let proposed = CGPoint(
            x: initialOffset.x + translation.width,
            y: initialOffset.y + translation.height
        )

        let clampedX = min(max(proposed.x, -limits.x), limits.x)
        let clampedY = min(max(proposed.y, -limits.y), limits.y)
        panOffset = CGPoint(x: clampedX, y: clampedY)
    }

    func updatePanForKeyboard(offsetY: CGFloat) {
        panOffset = CGPoint(x: panOffset.x, y: panOffset.y + offsetY)
    }

    func restorePan(to offset: CGPoint) {
        panOffset = offset
    }

    func selectedDisplayDescription() -> String {
        guard let id = selectedDisplayID,
              let display = availableDisplays.first(where: { $0.id == id }) else {
            if availableDisplays.count > 1 {
                return "整桌面 · \(availableDisplays.count) 块屏幕"
            }
            return "整桌面"
        }
        let index = availableDisplays.firstIndex(of: display).map { $0 + 1 } ?? 1
        let primary = display.isPrimary ? " · 主屏幕" : ""
        return "显示器 \(index)\(primary)"
    }

    func selectedDisplayResolution() -> String {
        if let id = selectedDisplayID,
           let display = availableDisplays.first(where: { $0.id == id }) {
            return "\(display.width) × \(display.height)"
        }
        if let serverInfo {
            return "\(serverInfo.framebufferWidth) × \(serverInfo.framebufferHeight)"
        }
        return "未知"
    }

    private func currentDisplayRect() -> CGRect {
        if let id = selectedDisplayID,
           let display = availableDisplays.first(where: { $0.id == id }) {
            return display.frame
        }

        if let serverInfo {
            return CGRect(
                x: 0,
                y: 0,
                width: Int(serverInfo.framebufferWidth),
                height: Int(serverInfo.framebufferHeight)
            )
        }

        return .zero
    }

    private func preferredDisplayID(from displays: [VNCDisplay]) -> UInt32? {
        switch options.displayStrategy {
        case .entireDesktop:
            return nil
        case .lastUsed:
            if options.rememberedEntireDesktop {
                return nil
            }
            if let rememberedDisplayID = options.rememberedDisplayID,
               displays.contains(where: { $0.id == rememberedDisplayID }) {
                return rememberedDisplayID
            }
        case .primary:
            break
        }

        if let primary = displays.first(where: { $0.isPrimary }) {
            return primary.id
        }

        if let originDisplay = displays.first(where: { $0.frame.contains(CGPoint.zero) }) {
            return originDisplay.id
        }

        if let largestDisplay = displays.max(by: { lhs, rhs in
            let lhsArea = lhs.width * lhs.height
            let rhsArea = rhs.width * rhs.height
            return lhsArea < rhsArea
        }) {
            return largestDisplay.id
        }

        return displays.first?.id
    }

    private func refreshVisibleFrame() {
        guard let currentFrame else {
            visibleFrame = nil
            return
        }
        let rect = currentDisplayRect()
        guard rect.width > 0, rect.height > 0 else {
            visibleFrame = currentFrame
            return
        }
        if rect.size == CGSize(width: currentFrame.width, height: currentFrame.height) {
            visibleFrame = currentFrame
            return
        }
        let originX = max(0, min(Int(rect.origin.x.rounded(.down)), currentFrame.width - 1))
        let originY = max(0, min(Int(rect.origin.y.rounded(.down)), currentFrame.height - 1))
        let maxWidth = currentFrame.width - originX
        let maxHeight = currentFrame.height - originY
        let targetWidth = max(0, min(Int(rect.width.rounded(.up)), maxWidth))
        let targetHeight = max(0, min(Int(rect.height.rounded(.up)), maxHeight))
        guard targetWidth > 0, targetHeight > 0 else {
            visibleFrame = currentFrame
            return
        }
        let cropRect = CGRect(
            x: originX,
            y: originY,
            width: targetWidth,
            height: targetHeight
        )
        if let cropped = currentFrame.cropping(to: cropRect) {
            visibleFrame = cropped
        } else {
            visibleFrame = currentFrame
        }
    }

    enum DragPhase {
        case began
        case changed
        case ended
    }

    private func remoteDisplaySize() -> CGSize? {
        let rect = currentDisplayRect()
        guard rect.width > 0, rect.height > 0 else { return nil }
        return CGSize(width: rect.width, height: rect.height)
    }

    private func requestFramebufferForCurrentSelection() {
        guard state == .connected else { return }
        let targetID = selectedDisplayID
        if let id = targetID,
           let display = availableDisplays.first(where: { $0.id == id }) {
            Self.debugLog("request subscription display id=\(id) frame=\(display.frame)")
        } else if let id = targetID {
            Self.debugLog("request subscription display id=\(id) (not found, fallback)")
        } else {
            Self.debugLog("request subscription entire desktop")
        }
        Task { [weak self] in
            guard let self else { return }
            await self.client.setDisplaySubscription(displayID: targetID)
        }
    }

    private func ensurePointerLocation() -> CGPoint? {
        if let pointerLocation {
            return pointerLocation
        }
        let rect = currentDisplayRect()
        guard rect.width > 0, rect.height > 0 else { return nil }
        let center = CGPoint(x: rect.midX, y: rect.midY)
        pointerLocation = center
        pointerState.lastRemotePoint = center
        return center
    }

    private func extractScrollSteps(from value: inout CGFloat, threshold: CGFloat) -> Int {
        guard threshold > 0 else { return 0 }
        let steps = Int(value / threshold)
        value -= CGFloat(steps) * threshold
        return steps
    }

    private func applyRemoteClipboard(_ text: String) {
        lastRemoteClipboard = text
        #if canImport(UIKit)
        UIPasteboard.general.string = text
        #endif
    }

    private func keysym(forTextScalar scalar: UnicodeScalar) -> UInt32? {
        switch scalar.value {
        case 0x0008:
            return 0xFF08
        case 0x0009:
            return 0xFF09
        case 0x000A, 0x000D:
            return 0xFF0D
        case 0x001B:
            return 0xFF1B
        case 0x007F:
            return 0xFFFF
        default:
            return UInt32(scalar.value)
        }
    }

    private static func sanitizeErrorMessage(_ message: String) -> String {
        guard message.contains("VNCClientError") else { return message }

        if let extracted = message.slice(between: "\"", and: "\"")?.trimmingCharacters(in: .whitespacesAndNewlines),
           extracted.isEmpty == false {
            return extracted
        }

        let mappings: [String: String] = [
            "protocolViolation": "协议错误",
            "authenticationRequired": "服务器需要密码",
            "authenticationFailed": "密码错误或认证失败",
            "connectionFailed": "连接服务器失败",
            "connectionClosed": "连接已关闭",
            "handshakeFailed": "握手失败",
            "unsupportedSecurityType": "服务器不支持当前认证方式"
        ]

        for (key, value) in mappings {
            if message.contains(key) {
                return value
            }
        }

        return "连接失败"
    }
}

extension VNCSessionViewModel {
    struct RemoteCursorOverlay {
        let image: CGImage
        let frame: CGRect
    }
}

private extension String {
    func slice(between start: String, and end: String) -> String? {
        guard let startRange = range(of: start) else { return nil }
        let searchStart = startRange.upperBound
        guard let endRange = range(of: end, range: searchStart..<endIndex) else { return nil }
        return String(self[searchStart..<endRange.lowerBound])
    }
}
