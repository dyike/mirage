import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

struct VNCSessionView: View {
    @ObservedObject var viewModel: VNCSessionViewModel
    @State private var isDragging = false
    @State private var baseZoomScale: CGFloat = 1.0
    @State private var isTextInputActive = false
    @State private var panGestureInitialOffset: CGPoint = .zero
    @State private var isPanGestureActive = false
    @State private var isPanModeEnabled = false
    @State private var isTrackpadModeEnabled = false
    @State private var isPointerHoldEnabled = false
    @State private var trackpadLastTranslation: CGSize = .zero
    @State private var isControlBarExpanded = false
    @State private var showStatusDetails = false
    @State private var didApplyInteractionDefaults = false
    @State private var lastAppliedZoomSignature = ""

    var body: some View {
        GeometryReader { geometry in
            let canPan = viewModel.canPan(in: geometry.size)
            ZStack(alignment: .topLeading) {
                Color.black
                    .ignoresSafeArea()

                if let image = viewModel.visibleFrame,
                   let metrics = viewModel.displayMetrics(for: geometry.size) {
                    RemoteDesktopImage(image: image, frame: metrics.displayFrame)
                } else {
                    PlaceholderView(state: viewModel.state)
                }

                StatusBadge(state: viewModel.state)
                    .padding(.top, 12)
                    .padding(.leading, 12)
                    .onTapGesture {
                        withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                            showStatusDetails.toggle()
                        }
                    }
                    .accessibilityAddTraits(.isButton)

                if showStatusDetails {
                    StatusOverlay(
                        state: viewModel.state,
                        profile: viewModel.profile,
                        serverInfo: viewModel.serverInfo,
                        lastUpdated: viewModel.lastUpdated,
                        displayDescription: viewModel.selectedDisplayDescription(),
                        onDismiss: {
                            withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                                showStatusDetails = false
                            }
                        }
                    )
                    .padding(.top, 12)
                    .padding(.leading, 68)
                    .transition(.move(edge: .leading).combined(with: .opacity))
                    .zIndex(2)
                }

                if viewModel.shouldShowPointerOverlay {
                    if let cursorOverlay = viewModel.remoteCursorOverlay(in: geometry.size) {
                        RemoteCursorView(image: cursorOverlay.image)
                            .frame(width: cursorOverlay.frame.width, height: cursorOverlay.frame.height)
                            .position(x: cursorOverlay.frame.midX, y: cursorOverlay.frame.midY)
                            .allowsHitTesting(false)
                            .accessibilityHidden(true)
                    } else if let pointerPosition = viewModel.pointerPosition(in: geometry.size) {
                        PointerIndicator(isPressed: viewModel.pointerIsPressed)
                            .offset(x: pointerPosition.x, y: pointerPosition.y)
                            .allowsHitTesting(false)
                            .accessibilityHidden(true)
                    }
                }

                KeyboardCaptureView(
                    isEnabled: !isTextInputActive,
                    onKeyDown: { viewModel.sendKeyEvent(key: $0, isDown: true) },
                    onKeyUp: { viewModel.sendKeyEvent(key: $0, isDown: false) }
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .allowsHitTesting(false)

                TextInputCaptureView(
                    isFirstResponder: $isTextInputActive,
                    onInsertText: { viewModel.sendText($0) },
                    onDeleteBackward: { viewModel.sendBackspace() }
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .allowsHitTesting(false)

                if viewModel.state == .connected {
                    VStack {
                        Spacer()
                        SessionControlBar(
                            isExpanded: $isControlBarExpanded,
                            zoomScale: viewModel.zoomScale,
                            setZoom: { scale in
                                viewModel.setZoom(scale: scale)
                                if !viewModel.canPan(in: geometry.size) {
                                    setPanMode(false)
                                    isPanGestureActive = false
                                }
                            },
                            isPanModeEnabled: isPanModeEnabled,
                            togglePanMode: { togglePanMode(canPan: canPan) },
                            canPan: canPan,
                            isTrackpadModeEnabled: isTrackpadModeEnabled,
                            toggleTrackpadMode: { toggleTrackpadMode() },
                            isPointerHoldEnabled: isPointerHoldEnabled,
                            togglePointerHold: { togglePointerHold() },
                            syncClipboard: { viewModel.syncClipboardToServer() }
                        )
                        .padding(.bottom, 24)
                    }
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                }
            }
            .contentShape(Rectangle())
            .gesture(
                dragGesture(in: geometry.size, canPan: canPan)
                    .simultaneously(with: magnificationGesture())
            )
            .simultaneousGesture(
                SpatialTapGesture()
                    .onEnded { value in
                        guard isTrackpadModeEnabled, !isPointerHoldEnabled else { return }
                        let tapPoint = value.location
                        if let metrics = viewModel.displayMetrics(for: geometry.size),
                           metrics.displayFrame.contains(tapPoint) {
                            viewModel.initializePointerIfNeeded()
                            viewModel.performClick()
                        }
                    }
            )
            .onChange(of: canPan) { newValue in
                if !newValue {
                    setPanMode(false)
                    isPanGestureActive = false
                }
            }
            .onChange(of: isPanModeEnabled) { newValue in
                if !newValue {
                    isPanGestureActive = false
                }
            }
            .onChange(of: viewModel.state) { newState in
                if newState != .connected {
                    withAnimation(.spring(response: 0.3, dampingFraction: 0.8)) {
                        isControlBarExpanded = false
                    }
                    setPanMode(false)
                    setTrackpadMode(false)
                    withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                        showStatusDetails = false
                    }
                    didApplyInteractionDefaults = false
                    lastAppliedZoomSignature = ""
                } else {
                    applyViewDefaultsIfNeeded(in: geometry.size)
                }
            }
            .onChange(of: viewModel.selectedDisplayDescription()) { _ in
                applyPreferredZoomIfNeeded(in: geometry.size, force: false)
            }
            .onChange(of: geometry.size) { newSize in
                applyViewDefaultsIfNeeded(in: newSize)
            }
        }
        .navigationTitle(viewModel.profile.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { toolbarContent }
        .alert(item: $viewModel.alertMessage) { alert in
            Alert(title: Text(alert.title), message: Text(alert.message), dismissButton: .default(Text("好的")))
        }
        .onAppear {
            baseZoomScale = viewModel.zoomScale
            didApplyInteractionDefaults = false
            lastAppliedZoomSignature = ""
        }
        .onChange(of: viewModel.zoomScale) { newValue in
            baseZoomScale = newValue
        }
        .onChange(of: viewModel.id) { _ in
            isTextInputActive = false
            setPanMode(false)
            setTrackpadMode(false)
            isControlBarExpanded = false
            didApplyInteractionDefaults = false
            lastAppliedZoomSignature = ""
        }
        #if canImport(UIKit)
        .overlay {
            GeometryReader { overlayGeometry in
                if isTrackpadModeEnabled {
                    TwoFingerScrollView(
                        interactiveFrameProvider: {
                            viewModel.displayMetrics(for: overlayGeometry.size)?.displayFrame ?? .zero
                        },
                        onScroll: { delta in
                            viewModel.handleScroll(delta: delta, in: overlayGeometry.size)
                        }
                    )
                    .frame(width: overlayGeometry.size.width, height: overlayGeometry.size.height)
                }
            }
        }
        #endif
    }

    private func dragGesture(in viewSize: CGSize, canPan: Bool) -> some Gesture {
        DragGesture(minimumDistance: 0)
            .onChanged { value in
                if isTrackpadModeEnabled {
                    viewModel.initializePointerIfNeeded()
                    let delta = CGSize(
                        width: value.translation.width - trackpadLastTranslation.width,
                        height: value.translation.height - trackpadLastTranslation.height
                    )
                    trackpadLastTranslation = value.translation
                    isPanGestureActive = false
                    isDragging = false
                    if delta.width != 0 || delta.height != 0 {
                        viewModel.movePointer(by: delta, in: viewSize, isPressed: isPointerHoldEnabled)
                    }
                } else if isPanModeEnabled, canPan {
                    if !isPanGestureActive {
                        isPanGestureActive = true
                        panGestureInitialOffset = viewModel.panOffset
                    }
                    viewModel.updatePan(
                        initialOffset: panGestureInitialOffset,
                        translation: value.translation,
                        in: viewSize
                    )
                } else {
                    if !isDragging {
                        isDragging = true
                        viewModel.handlePointer(location: value.location, in: viewSize, phase: .began)
                    } else {
                        viewModel.handlePointer(location: value.location, in: viewSize, phase: .changed)
                    }
                }
            }
            .onEnded { value in
                if isTrackpadModeEnabled {
                    trackpadLastTranslation = .zero
                    if !isPointerHoldEnabled {
                        viewModel.setPointerPressed(false)
                    }
                } else if isPanModeEnabled, canPan {
                    isPanGestureActive = false
                } else {
                    viewModel.handlePointer(location: value.location, in: viewSize, phase: .ended)
                    isDragging = false
                }
            }
    }

    private func magnificationGesture() -> some Gesture {
        MagnificationGesture()
            .onChanged { value in
                let newScale = baseZoomScale * value
                viewModel.setZoom(scale: newScale)
            }
            .onEnded { _ in
                baseZoomScale = viewModel.zoomScale
            }
    }

    private func togglePanMode(canPan: Bool) {
        guard canPan else { return }
        setPanMode(!isPanModeEnabled)
    }

    private func setPanMode(_ enabled: Bool) {
        if isPanModeEnabled == enabled { return }
        withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
            isPanModeEnabled = enabled
            if enabled {
                isControlBarExpanded = true
            }
        }
        if enabled {
            setTrackpadMode(false)
        } else {
            isPanGestureActive = false
        }
    }

    private func toggleTrackpadMode() {
        setTrackpadMode(!isTrackpadModeEnabled)
    }

    private func setTrackpadMode(_ enabled: Bool) {
        if isTrackpadModeEnabled == enabled { return }

        if enabled {
            setPanMode(false)
            trackpadLastTranslation = .zero
            isPanGestureActive = false
            isDragging = false
            withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                isTrackpadModeEnabled = true
                isControlBarExpanded = true
            }
            viewModel.initializePointerIfNeeded()
        } else {
            trackpadLastTranslation = .zero
            isPanGestureActive = false
            isDragging = false
            if isPointerHoldEnabled {
                setPointerHold(false)
            } else {
                viewModel.setPointerPressed(false)
            }
            withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                isTrackpadModeEnabled = false
            }
        }
    }

    private func togglePointerHold() {
        setPointerHold(!isPointerHoldEnabled)
    }

    private func setPointerHold(_ enabled: Bool) {
        if isPointerHoldEnabled == enabled { return }
        if enabled && !isTrackpadModeEnabled { return }

        withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
            isPointerHoldEnabled = enabled
        }
        if enabled {
            viewModel.initializePointerIfNeeded()
        }
        viewModel.setPointerPressed(enabled)
    }

    private func applyViewDefaultsIfNeeded(in viewSize: CGSize) {
        guard viewModel.state == .connected else { return }

        if !didApplyInteractionDefaults {
            didApplyInteractionDefaults = true
            setTrackpadMode(viewModel.defaultTrackpadModeEnabled)
        }

        applyPreferredZoomIfNeeded(in: viewSize, force: false)
    }

    private func applyPreferredZoomIfNeeded(in viewSize: CGSize, force: Bool) {
        guard viewModel.state == .connected else { return }
        let signature = "\(viewModel.selectedDisplayDescription())|\(Int(viewSize.width))x\(Int(viewSize.height))"
        guard force || signature != lastAppliedZoomSignature else { return }
        viewModel.applyPreferredInitialZoom(in: viewSize)
        baseZoomScale = viewModel.zoomScale
        lastAppliedZoomSignature = signature
    }

    @ToolbarContentBuilder
    private var toolbarContent: some ToolbarContent {
        ToolbarItem(placement: .navigationBarLeading) {
            if viewModel.state == .connected {
                Menu {
                    Button {
                        viewModel.selectEntireDesktop()
                    } label: {
                        HStack {
                            Text("整桌面")
                            if viewModel.selectedDisplayID == nil {
                                Image(systemName: "checkmark")
                            }
                        }
                    }
                    Divider()
                    if viewModel.availableDisplays.isEmpty {
                        Text("暂无其他显示器")
                            .foregroundStyle(.secondary)
                    } else {
                        ForEach(viewModel.availableDisplays) { display in
                            Button {
                                viewModel.selectDisplay(id: display.id)
                            } label: {
                                HStack {
                                    Text("显示器 \(viewModel.availableDisplays.firstIndex(of: display).map { $0 + 1 } ?? 1) · \(display.width)x\(display.height)")
                                    if viewModel.selectedDisplayID == display.id {
                                        Image(systemName: "checkmark")
                                    }
                                }
                            }
                        }
                    }
                } label: {
                    Label("显示器", systemImage: "display.2")
                }
            }
        }

        ToolbarItemGroup(placement: .navigationBarTrailing) {
            Button {
                isTextInputActive.toggle()
            } label: {
                Image(systemName: "keyboard")
            }
            if case .error = viewModel.state {
                Button("重试") {
                    viewModel.connect()
                }
            }
            Button("断开") {
                viewModel.disconnect()
            }
            .disabled(viewModel.state != .connected)
        }
    }
}

private struct RemoteDesktopImage: View {
    let image: CGImage
    let frame: CGRect

    var body: some View {
        Image(decorative: image, scale: 1, orientation: .up)
            .resizable()
            .interpolation(.none)
            .frame(width: frame.width, height: frame.height, alignment: .topLeading)
            .offset(x: frame.origin.x, y: frame.origin.y)
            .shadow(radius: 4, y: 2)
            .transition(.opacity.combined(with: .scale))
    }
}

private struct PointerIndicator: View {
    let isPressed: Bool

    private let pointerSize = CGSize(width: 18, height: 26)

    var body: some View {
        PointerShape()
            .fill(isPressed ? Color.accentColor : .white)
            .overlay(
                PointerShape()
                    .stroke(Color.black.opacity(0.6), lineWidth: 1)
            )
            .frame(width: pointerSize.width, height: pointerSize.height, alignment: .topLeading)
            .shadow(color: .black.opacity(0.35), radius: 2, x: 1, y: 1)
            .accessibilityLabel("鼠标指针")
            .accessibilityValue(isPressed ? "按下" : "未按下")
    }
}

private struct PointerShape: Shape {
    func path(in rect: CGRect) -> Path {
        var path = Path()
        path.move(to: .zero)
        path.addLine(to: CGPoint(x: 0, y: rect.height))
        path.addLine(to: CGPoint(x: rect.width * 0.38, y: rect.height * 0.76))
        path.addLine(to: CGPoint(x: rect.width * 0.52, y: rect.height))
        path.addLine(to: CGPoint(x: rect.width * 0.68, y: rect.height * 0.88))
        path.addLine(to: CGPoint(x: rect.width * 0.48, y: rect.height * 0.56))
        path.addLine(to: CGPoint(x: rect.width, y: rect.height * 0.56))
        path.closeSubpath()
        return path
    }
}

#if canImport(UIKit)
private struct TwoFingerScrollView: UIViewRepresentable {
    let interactiveFrameProvider: () -> CGRect
    let onScroll: (CGSize) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    func makeUIView(context: Context) -> SurfaceView {
        let view = SurfaceView(coordinator: context.coordinator)
        view.backgroundColor = .clear
        view.isMultipleTouchEnabled = true
        return view
    }

    func updateUIView(_ uiView: SurfaceView, context: Context) {
        context.coordinator.parent = self
    }

    final class SurfaceView: UIView {
        var coordinator: Coordinator

        init(coordinator: Coordinator) {
            self.coordinator = coordinator
            super.init(frame: .zero)
            setupRecognizer()
        }

        required init?(coder: NSCoder) {
            fatalError("init(coder:) has not been implemented")
        }

        private func setupRecognizer() {
            let pan = UIPanGestureRecognizer(target: coordinator, action: #selector(Coordinator.handlePan(_:)))
            pan.minimumNumberOfTouches = 2
            pan.maximumNumberOfTouches = 2
            pan.delegate = coordinator
            addGestureRecognizer(pan)
        }
    }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var parent: TwoFingerScrollView
        private var lastTranslation: CGPoint = .zero

        init(parent: TwoFingerScrollView) {
            self.parent = parent
        }

        @objc func handlePan(_ recognizer: UIPanGestureRecognizer) {
            guard let view = recognizer.view else { return }
            let translation = recognizer.translation(in: view)
            let delta = CGSize(
                width: translation.x - lastTranslation.x,
                height: translation.y - lastTranslation.y
            )

            switch recognizer.state {
            case .began:
                lastTranslation = translation
            case .changed:
                if delta != .zero {
                    parent.onScroll(delta)
                }
                lastTranslation = translation
            case .ended, .cancelled, .failed:
                lastTranslation = .zero
            default:
                break
            }
        }

        func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
            guard let view = gestureRecognizer.view else { return false }
            let location = gestureRecognizer.location(in: view)
            let frame = parent.interactiveFrameProvider()
            return frame.contains(location)
        }

        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            guard let view = gestureRecognizer.view else { return false }
            let location = touch.location(in: view)
            let frame = parent.interactiveFrameProvider()
            return frame.contains(location)
        }
    }
}
#endif

private struct StatusBadge: View {
    let state: VNCSessionViewModel.ViewState

    var body: some View {
        Image(systemName: icon)
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(color)
            .padding(10)
            .background(
                Circle()
                    .fill(Color(.systemBackground).opacity(0.75))
                    .overlay(
                        Circle()
                            .strokeBorder(color.opacity(0.35))
                    )
            )
            .shadow(color: Color.black.opacity(0.18), radius: 6, y: 3)
            .accessibilityLabel(title)
    }

    private var icon: String {
        switch state {
        case .idle:
            return "pause.circle"
        case .connecting:
            return "hourglass"
        case .connected:
            return "checkmark.seal"
        case .error:
            return "exclamationmark.triangle"
        }
    }

    private var title: String {
        switch state {
        case .idle:
            return "未连接"
        case .connecting:
            return "连接中"
        case .connected:
            return "已连接"
        case .error:
            return "连接错误"
        }
    }

    private var color: Color {
        switch state {
        case .idle:
            return .secondary
        case .connecting:
            return .blue
        case .connected:
            return .green
        case .error:
            return .red
        }
    }
}

private struct SessionControlBar: View {
    @Binding var isExpanded: Bool
    let zoomScale: CGFloat
    let setZoom: (CGFloat) -> Void
    let isPanModeEnabled: Bool
    let togglePanMode: () -> Void
    let canPan: Bool
    let isTrackpadModeEnabled: Bool
    let toggleTrackpadMode: () -> Void
    let isPointerHoldEnabled: Bool
    let togglePointerHold: () -> Void
    let syncClipboard: () -> Void

    var body: some View {
        VStack(spacing: 6) {
            if isExpanded {
                controlPanel
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }

            Button {
                withAnimation(.spring(response: 0.3, dampingFraction: 0.8)) {
                    isExpanded.toggle()
                }
            } label: {
                Image(systemName: isExpanded ? "chevron.down" : "slider.horizontal.3")
                    .font(.system(size: 16, weight: .semibold))
                    .padding(10)
                    .foregroundStyle(.primary)
                    .background(.ultraThinMaterial, in: Circle())
                    .shadow(color: Color.black.opacity(0.18), radius: 6, y: 3)
            }
            .accessibilityLabel(isExpanded ? "收起控制栏" : "展开控制栏")
        }
    }

    private var controlPanel: some View {
        HStack(spacing: 14) {
            controlButton(
                systemName: isPanModeEnabled ? "hand.draw.fill" : "hand.draw",
                label: "拖动浏览",
                isActive: isPanModeEnabled,
                isEnabled: canPan,
                action: togglePanMode
            )

            zoomControls

            controlButton(
                systemName: isTrackpadModeEnabled ? "rectangle.and.hand.point.up.left.fill" : "rectangle.and.hand.point.up.left",
                label: "触控板模式",
                isActive: isTrackpadModeEnabled,
                action: toggleTrackpadMode
            )

            controlButton(
                systemName: isPointerHoldEnabled ? "hand.tap.fill" : "hand.tap",
                label: "按键锁定",
                isActive: isPointerHoldEnabled,
                isEnabled: isTrackpadModeEnabled,
                action: togglePointerHold
            )

            controlButton(
                systemName: "doc.on.doc",
                label: "推送剪贴板",
                isActive: false,
                action: syncClipboard
            )
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(.ultraThinMaterial, in: Capsule())
        .shadow(color: Color.black.opacity(0.2), radius: 10, y: 6)
        .accessibilityElement(children: .contain)
    }

    private var zoomControls: some View {
        HStack(spacing: 10) {
            Button {
                setZoom(max(1.0, (zoomScale - 0.25).rounded(to: 2)))
            } label: {
                Image(systemName: "minus.magnifyingglass")
            }
            .buttonStyle(.plain)
            .disabled(zoomScale <= 1.01)

            Text("\(zoomScale, specifier: "%.2f")x")
                .font(.caption.monospacedDigit())
                .frame(width: 44)
                .padding(.horizontal, 5)
                .padding(.vertical, 3)
                .background(Color.secondary.opacity(0.12), in: Capsule())

            Button {
                setZoom(min(4.0, (zoomScale + 0.25).rounded(to: 2)))
            } label: {
                Image(systemName: "plus.magnifyingglass")
            }
            .buttonStyle(.plain)
            .disabled(zoomScale >= 3.99)
        }
    }

    private func controlButton(
        systemName: String,
        label: String,
        isActive: Bool,
        isEnabled: Bool = true,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            Image(systemName: systemName)
                .font(.system(size: 16, weight: .semibold))
                .padding(8)
                .frame(minWidth: 32, minHeight: 32)
                .background(isActive ? Color.accentColor.opacity(0.18) : Color.clear, in: Circle())
        }
        .buttonStyle(.plain)
        .contentShape(Circle())
        .disabled(!isEnabled)
        .opacity(isEnabled ? 1.0 : 0.4)
        .accessibilityLabel(label)
        .accessibilityValue(isActive ? "已开启" : "未开启")
    }
}

private struct RemoteCursorView: View {
    let image: CGImage

    var body: some View {
        Image(decorative: image, scale: 1.0, orientation: .up)
            .resizable()
    }
}

private extension CGFloat {
    func rounded(to decimals: Int) -> CGFloat {
        guard decimals >= 0 else { return self }
        let multiplier = pow(10.0, CGFloat(decimals))
        return (self * multiplier).rounded() / multiplier
    }
}

private struct PlaceholderView: View {
    let state: VNCSessionViewModel.ViewState

    var body: some View {
        VStack(spacing: 12) {
            switch state {
            case .connecting:
                ProgressView("正在建立连接…")
                    .progressViewStyle(.circular)
            case .error:
                EmptyView()
            case .idle:
                EmptyView()
            case .connected:
                EmptyView()
            }
        }
        .padding()
    }
}

private struct StatusOverlay: View {
    let state: VNCSessionViewModel.ViewState
    let profile: VNCConnectionProfile
    let serverInfo: VNCServerInit?
    let lastUpdated: Date?
    let displayDescription: String
    let onDismiss: () -> Void

    private struct InfoRow: Identifiable {
        let id: String
        let icon: String
        let text: String
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: stateIcon)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(statusColor)
                Text(stateDescription)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(.primary)
                Spacer(minLength: 0)
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(.secondary)
                        .padding(8)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("关闭状态详情")
            }

            if let lastUpdated {
                HStack(spacing: 4) {
                    Image(systemName: "clock")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    Text(lastUpdated.formatted(.dateTime.hour().minute().second()))
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }

            ForEach(details) { row in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: row.icon)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Text(row.text)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: 240, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .fill(.ultraThinMaterial)
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .strokeBorder(Color.primary.opacity(0.08))
                )
        )
        .shadow(color: Color.black.opacity(0.15), radius: 8, y: 4)
    }

    private var statusColor: Color {
        switch state {
        case .idle:
            return .secondary
        case .connecting:
            return .blue
        case .connected:
            return .green
        case .error:
            return .red
        }
    }

    private var details: [InfoRow] {
        switch state {
        case .error(let message):
            return [InfoRow(id: "error", icon: "exclamationmark.triangle", text: message)]
        default:
            var rows: [InfoRow] = []
            if let serverInfo {
                rows.append(InfoRow(id: "resolution", icon: "display", text: "分辨率 \(serverInfo.framebufferWidth) × \(serverInfo.framebufferHeight)"))
                if serverInfo.desktopName.isEmpty == false {
                    rows.append(InfoRow(id: "name", icon: "text.alignleft", text: serverInfo.desktopName))
                }
            }
            rows.append(InfoRow(id: "endpoint", icon: "network", text: "\(profile.host):\(profile.port)"))
            rows.append(InfoRow(id: "display", icon: "rectangle.on.rectangle", text: displayDescription))
            return rows
        }
    }

    private var stateDescription: String {
        switch state {
        case .idle:
            return "未连接"
        case .connecting:
            return "连接中"
        case .connected:
            return "已连接"
        case .error:
            return "连接错误"
        }
    }

    private var stateIcon: String {
        switch state {
        case .idle:
            return "pause.circle"
        case .connecting:
            return "hourglass"
        case .connected:
            return "checkmark.circle"
        case .error:
            return "exclamationmark.triangle"
        }
    }
}

#if DEBUG
struct VNCSessionView_Previews: PreviewProvider {
    @MainActor static var previews: some View {
        NavigationStack {
            VNCSessionView(viewModel: .init(
                profile: .init(name: "测试", host: "192.168.5.82", port: 5900, requiresPassword: false)
            ))
        }
    }
}
#endif
