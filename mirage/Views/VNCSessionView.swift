import SwiftUI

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

                StatusOverlay(
                    state: viewModel.state,
                    profile: viewModel.profile,
                    serverInfo: viewModel.serverInfo,
                    lastUpdated: viewModel.lastUpdated,
                    displayDescription: viewModel.selectedDisplayDescription()
                )

                if let pointerPosition = viewModel.pointerPosition(in: geometry.size) {
                    PointerIndicator(isPressed: viewModel.pointerIsPressed)
                        .offset(x: pointerPosition.x, y: pointerPosition.y)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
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
                        HStack {
                            Spacer()
                            ZoomControl(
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
                                togglePointerHold: { togglePointerHold() }
                            )
                        }
                        .padding()
                    }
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
                    setPanMode(false)
                    setTrackpadMode(false)
                }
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
        }
        .onChange(of: viewModel.zoomScale) { newValue in
            baseZoomScale = newValue
        }
        .onChange(of: viewModel.id) { _ in
            isTextInputActive = false
            setPanMode(false)
            setTrackpadMode(false)
        }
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
        isPanModeEnabled = enabled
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
            isTrackpadModeEnabled = true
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
            isTrackpadModeEnabled = false
        }
    }

    private func togglePointerHold() {
        setPointerHold(!isPointerHoldEnabled)
    }

    private func setPointerHold(_ enabled: Bool) {
        if isPointerHoldEnabled == enabled { return }
        if enabled && !isTrackpadModeEnabled { return }

        isPointerHoldEnabled = enabled
        if enabled {
            viewModel.initializePointerIfNeeded()
        }
        viewModel.setPointerPressed(enabled)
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
            .frame(width: frame.width, height: frame.height)
            .position(x: frame.midX, y: frame.midY)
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

private struct ZoomControl: View {
    let zoomScale: CGFloat
    let setZoom: (CGFloat) -> Void
    let isPanModeEnabled: Bool
    let togglePanMode: () -> Void
    let canPan: Bool
    let isTrackpadModeEnabled: Bool
    let toggleTrackpadMode: () -> Void
    let isPointerHoldEnabled: Bool
    let togglePointerHold: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            Button {
                let newValue = max(1.0, zoomScale - 0.25)
                setZoom(newValue)
            } label: {
                Image(systemName: "minus.magnifyingglass")
            }

            Slider(
                value: Binding(
                    get: { zoomScale },
                    set: { value in setZoom(value) }
                ),
                in: 1.0...4.0,
                step: 0.05
            )
            .frame(width: 160)

            Button {
                let newValue = min(4.0, zoomScale + 0.25)
                setZoom(newValue)
            } label: {
                Image(systemName: "plus.magnifyingglass")
            }

            Button(action: togglePanMode) {
                Image(systemName: isPanModeEnabled ? "hand.draw.fill" : "hand.draw")
            }
            .buttonStyle(.borderless)
            .padding(.leading, 4)
            .contentShape(Rectangle())
            .accessibilityLabel("拖动视图")
            .accessibilityValue(isPanModeEnabled ? "已开启" : "未开启")
            .accessibilityHint("开启后可拖动浏览放大后的画面")
            .opacity(canPan ? 1.0 : 0.4)
            .disabled(!canPan)

            Button(action: toggleTrackpadMode) {
                Image(systemName: isTrackpadModeEnabled ? "rectangle.and.hand.point.up.left.fill" : "rectangle.and.hand.point.up.left")
            }
            .buttonStyle(.borderless)
            .contentShape(Rectangle())
            .accessibilityLabel("触控板模式")
            .accessibilityValue(isTrackpadModeEnabled ? "已开启" : "未开启")
            .accessibilityHint("开启后可用拖拽与点按控制远程鼠标")

            Button(action: togglePointerHold) {
                Image(systemName: isPointerHoldEnabled ? "hand.tap.fill" : "hand.tap")
            }
            .buttonStyle(.borderless)
            .contentShape(Rectangle())
            .accessibilityLabel("鼠标按键锁定")
            .accessibilityValue(isPointerHoldEnabled ? "已按下" : "未按下")
            .accessibilityHint("开启后持续按住远程鼠标左键")
            .opacity(isTrackpadModeEnabled ? 1.0 : 0.4)
            .disabled(!isTrackpadModeEnabled)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .background(.ultraThinMaterial, in: Capsule())
        .shadow(radius: 8, y: 4)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("缩放与输入控制")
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
            case .error(let message):
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.largeTitle)
                    .foregroundStyle(.yellow)
                Text(message)
                    .multilineTextAlignment(.center)
                    .foregroundStyle(.secondary)
            default:
                Image(systemName: "display")
                    .font(.largeTitle)
                    .foregroundStyle(.secondary)
                Text("等待连接")
                    .foregroundStyle(.secondary)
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

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label(stateDescription, systemImage: stateIcon)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(.ultraThinMaterial, in: Capsule())

            if let serverInfo {
                Text("分辨率: \(serverInfo.framebufferWidth) × \(serverInfo.framebufferHeight)")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                Text(serverInfo.desktopName)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }

            Text("目标: \(profile.host):\(profile.port)")
                .font(.footnote)
                .foregroundStyle(.secondary)

            Text(displayDescription)
                .font(.footnote)
                .foregroundStyle(.secondary)

            if let lastUpdated {
                Text("更新时间: \(lastUpdated.formatted(.dateTime.hour().minute().second()))")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(.ultraThinMaterial)
        )
        .padding(.top)
        .padding(.leading)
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
