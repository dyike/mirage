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
    @State private var isControlBarExpanded = false
    @State private var showStatusDetails = false
    @State private var showDisplayPicker = false
    @State private var didApplyInteractionDefaults = false
    @State private var lastAppliedZoomSignature = ""
    @State private var keyboardHeight: CGFloat = 0
    @State private var panOffsetBeforeKeyboard: CGPoint?
    @State private var controlOrbPosition: CGPoint?
    @State private var activeKeyboardModifiers: Set<KeyboardModifierKey> = []
    @State private var isTransientTrackpadHoldActive = false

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
                        resolutionDescription: viewModel.selectedDisplayResolution(),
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
                    } else if isTrackpadModeEnabled,
                              let pointerPosition = viewModel.pointerPosition(in: geometry.size) {
                        PointerIndicator(isPressed: viewModel.pointerIsPressed)
                            .position(x: pointerPosition.x, y: pointerPosition.y)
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

                #if canImport(UIKit)
                if isTrackpadModeEnabled {
                    let pointerShouldBePressed = isPointerHoldEnabled || isTransientTrackpadHoldActive
                    TwoFingerScrollView(
                        interactiveFrameProvider: {
                            viewModel.displayMetrics(for: geometry.size)?.displayFrame ?? .zero
                        },
                        onPointerMove: { delta in
                            viewModel.initializePointerIfNeeded()
                            viewModel.movePointer(by: delta, in: geometry.size, isPressed: pointerShouldBePressed)
                        },
                        onTap: {
                            viewModel.initializePointerIfNeeded()
                            if !isPointerHoldEnabled {
                                viewModel.performClick()
                            }
                        },
                        onDoubleTap: {
                            viewModel.initializePointerIfNeeded()
                            if !isPointerHoldEnabled {
                                viewModel.performClick(clickCount: 2)
                            }
                        },
                        onSecondaryTap: {
                            viewModel.initializePointerIfNeeded()
                            viewModel.performSecondaryClick()
                        },
                        onLongPressStateChanged: { isPressed in
                            guard !isPointerHoldEnabled else { return }
                            isTransientTrackpadHoldActive = isPressed
                            viewModel.initializePointerIfNeeded()
                            viewModel.setPointerPressed(isPressed)
                        },
                        onScroll: { delta in
                            viewModel.handleScroll(delta: delta, in: geometry.size)
                        }
                    )
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                #endif
            }
            .contentShape(Rectangle())
            .gesture(
                dragGesture(in: geometry.size, canPan: canPan)
                    .simultaneously(with: magnificationGesture())
            )
            .simultaneousGesture(
                SpatialTapGesture()
                    .onEnded { value in
                        guard !isTrackpadModeEnabled, !isPointerHoldEnabled else { return }
                        let tapPoint = value.location
                        if let metrics = viewModel.displayMetrics(for: geometry.size),
                           metrics.displayFrame.contains(tapPoint) {
                            viewModel.initializePointerIfNeeded()
                            viewModel.performClick()
                        }
                    }
            )
            .overlay(alignment: .topLeading) {
                if viewModel.state == .connected {
                    SessionControlBar(
                        isExpanded: $isControlBarExpanded,
                        position: $controlOrbPosition,
                        containerSize: geometry.size,
                        isKeyboardActive: isTextInputActive,
                        toggleKeyboard: { toggleKeyboardInput() },
                        openDisplayPicker: { showDisplayPicker = true },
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
                    .transition(.opacity)
                }
            }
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
                    controlOrbPosition = nil
                    setKeyboardInput(false)
                    isTransientTrackpadHoldActive = false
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
        .ignoresSafeArea(.keyboard)
        .navigationTitle(viewModel.profile.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { toolbarContent }
        .sheet(isPresented: $showDisplayPicker) {
            DisplayPickerSheet(
                displays: viewModel.availableDisplays,
                selectedDisplayID: viewModel.selectedDisplayID,
                serverInfo: viewModel.serverInfo,
                onSelectEntireDesktop: {
                    viewModel.selectEntireDesktop()
                    showDisplayPicker = false
                },
                onSelectDisplay: { id in
                    viewModel.selectDisplay(id: id)
                    showDisplayPicker = false
                }
            )
        }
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
            setKeyboardInput(false)
            setPanMode(false)
            setTrackpadMode(false)
            isControlBarExpanded = false
            didApplyInteractionDefaults = false
            lastAppliedZoomSignature = ""
            controlOrbPosition = nil
            isTransientTrackpadHoldActive = false
        }
        .overlay(alignment: .bottom) {
            if viewModel.state == .connected, isTextInputActive {
                KeyboardShortcutBar(
                    activeModifiers: activeKeyboardModifiers,
                    onToggleModifier: { modifier in
                        toggleKeyboardModifier(modifier)
                    },
                    onSendKey: { key in
                        sendKeyboardShortcut(key)
                    }
                )
                .padding(.horizontal, 16)
                .padding(.bottom, max(keyboardHeight, 0) + 12)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        #if canImport(UIKit)
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { notification in
            guard let frame = notification.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect else { return }
            let height = frame.height
            guard height > 0, keyboardHeight == 0 else { return }
            keyboardHeight = height
            panOffsetBeforeKeyboard = viewModel.panOffset
            // Shift image up so its bottom edge sits at the keyboard top
            withAnimation(.easeOut(duration: 0.25)) {
                viewModel.updatePanForKeyboard(offsetY: -(height / 2))
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            guard keyboardHeight > 0 else { return }
            keyboardHeight = 0
            if let savedOffset = panOffsetBeforeKeyboard {
                withAnimation(.easeOut(duration: 0.25)) {
                    viewModel.restorePan(to: savedOffset)
                }
                panOffsetBeforeKeyboard = nil
            }
        }
        #endif
    }

    private func dragGesture(in viewSize: CGSize, canPan: Bool) -> some Gesture {
        DragGesture(minimumDistance: 0)
            .onChanged { value in
                if isTrackpadModeEnabled {
                    return
                } else if keyboardHeight > 0 {
                    // Keyboard visible: drag always pans the image (any mode)
                    if !isPanGestureActive {
                        isPanGestureActive = true
                        panGestureInitialOffset = viewModel.panOffset
                    }
                    let proposed = CGPoint(
                        x: panGestureInitialOffset.x + value.translation.width,
                        y: panGestureInitialOffset.y + value.translation.height
                    )
                    viewModel.restorePan(to: proposed)
                } else if isPanModeEnabled {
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
                    isPanGestureActive = false
                    isDragging = false
                } else if keyboardHeight > 0 {
                    isPanGestureActive = false
                } else if isPanModeEnabled {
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
            isPanGestureActive = false
            isDragging = false
            withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
                isTrackpadModeEnabled = true
                isControlBarExpanded = false
            }
            viewModel.initializePointerIfNeeded()
        } else {
            isPanGestureActive = false
            isDragging = false
            if isPointerHoldEnabled {
                setPointerHold(false)
            } else {
                isTransientTrackpadHoldActive = false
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

    private func toggleKeyboardInput() {
        setKeyboardInput(!isTextInputActive)
    }

    private func setKeyboardInput(_ enabled: Bool) {
        if !enabled {
            releaseActiveKeyboardModifiers()
        }
        isTextInputActive = enabled
    }

    private func toggleKeyboardModifier(_ modifier: KeyboardModifierKey) {
        let isActive = activeKeyboardModifiers.contains(modifier)
        if isActive {
            activeKeyboardModifiers.remove(modifier)
        } else {
            activeKeyboardModifiers.insert(modifier)
        }
        viewModel.setKeyPressed(modifier.keysym, pressed: !isActive)
    }

    private func sendKeyboardShortcut(_ key: KeyboardShortcutKey) {
        viewModel.tapKey(key.keysym)
    }

    private func releaseActiveKeyboardModifiers() {
        guard activeKeyboardModifiers.isEmpty == false else { return }
        let modifiers = activeKeyboardModifiers
        activeKeyboardModifiers.removeAll()
        for modifier in modifiers {
            viewModel.setKeyPressed(modifier.keysym, pressed: false)
        }
    }

    private func setPointerHold(_ enabled: Bool) {
        if isPointerHoldEnabled == enabled { return }
        if enabled && !isTrackpadModeEnabled { return }

        withAnimation(.spring(response: 0.3, dampingFraction: 0.85)) {
            isPointerHoldEnabled = enabled
        }
        if enabled {
            isTransientTrackpadHoldActive = false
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
                Button {
                    showDisplayPicker = true
                } label: {
                    Label("显示器", systemImage: "display.2")
                }
            }
        }

        ToolbarItemGroup(placement: .navigationBarTrailing) {
            Button {
                toggleKeyboardInput()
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

private struct DisplayPickerSheet: View {
    let displays: [VNCDisplay]
    let selectedDisplayID: UInt32?
    let serverInfo: VNCServerInit?
    let onSelectEntireDesktop: () -> Void
    let onSelectDisplay: (UInt32) -> Void

    @Environment(\.dismiss) private var dismiss

    private var desktopSizeText: String {
        if let serverInfo {
            return "\(serverInfo.framebufferWidth)x\(serverInfo.framebufferHeight)"
        }
        let bounds = desktopBounds
        guard bounds.width > 0, bounds.height > 0 else { return "自动" }
        return "\(Int(bounds.width))x\(Int(bounds.height))"
    }

    private var desktopBounds: CGRect {
        let frames = displays.map(\.frame)
        guard let first = frames.first else {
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

        return frames.dropFirst().reduce(first) { partial, frame in
            partial.union(frame)
        }
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("桌面选择")
                            .font(.title2.weight(.semibold))
                        Text("和 macOS 屏幕共享一样，先看屏幕布局，再切到整桌面或单独显示器。")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }

                    DisplayLayoutPreview(
                        displays: displays,
                        selectedDisplayID: selectedDisplayID,
                        onSelectEntireDesktop: {
                            onSelectEntireDesktop()
                            dismiss()
                        },
                        onSelectDisplay: { id in
                            onSelectDisplay(id)
                            dismiss()
                        }
                    )

                    VStack(spacing: 12) {
                        DisplayChoiceCard(
                            title: "整桌面",
                            subtitle: desktopSizeText,
                            badge: displays.count > 1 ? "\(displays.count) 块屏幕" : "当前桌面",
                            systemImage: "rectangle.on.rectangle",
                            isSelected: selectedDisplayID == nil,
                            action: {
                                onSelectEntireDesktop()
                                dismiss()
                            }
                        )

                        ForEach(Array(displays.enumerated()), id: \.element.id) { index, display in
                            DisplayChoiceCard(
                                title: "显示器 \(index + 1)",
                                subtitle: "\(display.width)x\(display.height)",
                                badge: display.isPrimary ? "主屏幕" : nil,
                                systemImage: "display",
                                isSelected: selectedDisplayID == display.id,
                                action: {
                                    onSelectDisplay(display.id)
                                    dismiss()
                                }
                            )
                        }
                    }
                }
                .padding(20)
            }
            .background(Color(.systemGroupedBackground))
            .navigationTitle("显示器")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .navigationBarTrailing) {
                    Button("关闭") {
                        dismiss()
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}

private struct DisplayLayoutPreview: View {
    let displays: [VNCDisplay]
    let selectedDisplayID: UInt32?
    let onSelectEntireDesktop: () -> Void
    let onSelectDisplay: (UInt32) -> Void

    private var desktopBounds: CGRect {
        guard let first = displays.first?.frame else { return .zero }
        return displays.dropFirst().map(\.frame).reduce(first) { partial, frame in
            partial.union(frame)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Label("屏幕布局", systemImage: "macwindow.on.rectangle")
                    .font(.headline)
                Spacer()
                if selectedDisplayID == nil {
                    Text("当前: 整桌面")
                        .font(.footnote.weight(.medium))
                        .foregroundStyle(.secondary)
                } else if let index = displays.firstIndex(where: { $0.id == selectedDisplayID }) {
                    Text("当前: 显示器 \(index + 1)")
                        .font(.footnote.weight(.medium))
                        .foregroundStyle(.secondary)
                }
            }

            GeometryReader { geometry in
                let canvasRect = CGRect(origin: .zero, size: geometry.size)

                ZStack {
                    RoundedRectangle(cornerRadius: 28, style: .continuous)
                        .fill(
                            LinearGradient(
                                colors: [
                                    Color(red: 0.11, green: 0.15, blue: 0.21),
                                    Color(red: 0.20, green: 0.26, blue: 0.35)
                                ],
                                startPoint: .topLeading,
                                endPoint: .bottomTrailing
                            )
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: 28, style: .continuous)
                                .stroke(Color.white.opacity(0.08), lineWidth: 1)
                        )
                        .onTapGesture {
                            onSelectEntireDesktop()
                        }

                    if displays.isEmpty {
                        ContentUnavailableView(
                            "暂无显示器布局",
                            systemImage: "display.trianglebadge.exclamationmark",
                            description: Text("连接后这里会显示远端屏幕排列。")
                        )
                        .foregroundStyle(.white.opacity(0.8))
                        .padding()
                    } else {
                        ForEach(Array(displays.enumerated()), id: \.element.id) { index, display in
                            let frame = normalizedFrame(
                                for: display.frame,
                                in: desktopBounds,
                                canvas: canvasRect.insetBy(dx: 16, dy: 16)
                            )
                            DisplayPreviewTile(
                                index: index + 1,
                                display: display,
                                isSelected: selectedDisplayID == display.id
                            )
                            .frame(width: frame.width, height: frame.height)
                            .position(x: frame.midX, y: frame.midY)
                            .onTapGesture {
                                onSelectDisplay(display.id)
                            }
                        }
                    }
                }
            }
            .frame(height: 240)

            Text("点击上方任意屏幕可直接切换，点背景则返回整桌面。")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
    }

    private func normalizedFrame(for frame: CGRect, in bounds: CGRect, canvas: CGRect) -> CGRect {
        guard bounds.width > 0, bounds.height > 0, canvas.width > 0, canvas.height > 0 else {
            return canvas
        }

        let scale = min(canvas.width / bounds.width, canvas.height / bounds.height)
        let scaledWidth = bounds.width * scale
        let scaledHeight = bounds.height * scale
        let offsetX = canvas.minX + (canvas.width - scaledWidth) / 2
        let offsetY = canvas.minY + (canvas.height - scaledHeight) / 2

        return CGRect(
            x: offsetX + (frame.minX - bounds.minX) * scale,
            y: offsetY + (frame.minY - bounds.minY) * scale,
            width: max(56, frame.width * scale),
            height: max(40, frame.height * scale)
        )
    }
}

private struct DisplayPreviewTile: View {
    let index: Int
    let display: VNCDisplay
    let isSelected: Bool

    var body: some View {
        ZStack(alignment: .topLeading) {
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .fill(
                    LinearGradient(
                        colors: isSelected
                            ? [Color(red: 0.49, green: 0.76, blue: 0.99), Color(red: 0.17, green: 0.50, blue: 0.92)]
                            : [Color.white.opacity(0.18), Color.white.opacity(0.10)],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 18, style: .continuous)
                        .stroke(isSelected ? Color.white.opacity(0.9) : Color.white.opacity(0.16), lineWidth: isSelected ? 2 : 1)
                )

            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text("显示器 \(index)")
                        .font(.headline.weight(.semibold))
                    if display.isPrimary {
                        Text("主")
                            .font(.caption2.weight(.bold))
                            .padding(.horizontal, 6)
                            .padding(.vertical, 3)
                            .background(Capsule().fill(Color.black.opacity(0.18)))
                    }
                }

                Spacer(minLength: 0)

                Text("\(display.width)x\(display.height)")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.white.opacity(0.86))
            }
            .foregroundStyle(.white)
            .padding(12)
        }
        .shadow(color: .black.opacity(isSelected ? 0.22 : 0.12), radius: isSelected ? 16 : 10, y: 8)
    }
}

private struct DisplayChoiceCard: View {
    let title: String
    let subtitle: String
    let badge: String?
    let systemImage: String
    let isSelected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 14) {
                ZStack {
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .fill(isSelected ? Color.accentColor : Color(.secondarySystemGroupedBackground))
                        .frame(width: 52, height: 52)
                    Image(systemName: systemImage)
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(isSelected ? .white : .primary)
                }

                VStack(alignment: .leading, spacing: 5) {
                    HStack(spacing: 8) {
                        Text(title)
                            .font(.body.weight(.semibold))
                            .foregroundStyle(.primary)
                        if let badge {
                            Text(badge)
                                .font(.caption.weight(.medium))
                                .padding(.horizontal, 8)
                                .padding(.vertical, 3)
                                .background(Capsule().fill(Color(.tertiarySystemFill)))
                                .foregroundStyle(.secondary)
                        }
                    }
                    Text(subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }

                Spacer()

                Image(systemName: isSelected ? "checkmark.circle.fill" : "chevron.right")
                    .font(.title3)
                    .foregroundStyle(isSelected ? Color.accentColor : Color.secondary.opacity(0.5))
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                RoundedRectangle(cornerRadius: 22, style: .continuous)
                    .fill(Color(.systemBackground))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 22, style: .continuous)
                    .stroke(isSelected ? Color.accentColor.opacity(0.35) : Color.black.opacity(0.06), lineWidth: 1)
            )
        }
        .buttonStyle(.plain)
    }
}

private enum KeyboardModifierKey: String, CaseIterable, Hashable, Identifiable {
    case command
    case control
    case option
    case shift

    var id: String { rawValue }

    var title: String {
        switch self {
        case .command: return "Cmd"
        case .control: return "Ctrl"
        case .option: return "Opt"
        case .shift: return "Shift"
        }
    }

    var symbol: String {
        switch self {
        case .command: return "⌘"
        case .control: return "⌃"
        case .option: return "⌥"
        case .shift: return "⇧"
        }
    }

    var keysym: UInt32 {
        switch self {
        case .command: 0xFFE7
        case .control: 0xFFE3
        case .option: 0xFFE9
        case .shift: 0xFFE1
        }
    }
}

private enum KeyboardShortcutKey: String, CaseIterable, Identifiable {
    case escape
    case tab
    case delete
    case up
    case down
    case left
    case right
    case enter

    var id: String { rawValue }

    var title: String {
        switch self {
        case .escape: return "Esc"
        case .tab: return "Tab"
        case .delete: return "⌫"
        case .up: return "↑"
        case .down: return "↓"
        case .left: return "←"
        case .right: return "→"
        case .enter: return "↩"
        }
    }

    var keysym: UInt32 {
        switch self {
        case .escape: 0xFF1B
        case .tab: 0xFF09
        case .delete: 0xFFFF
        case .up: 0xFF52
        case .down: 0xFF54
        case .left: 0xFF51
        case .right: 0xFF53
        case .enter: 0xFF0D
        }
    }
}

private struct KeyboardShortcutBar: View {
    let activeModifiers: Set<KeyboardModifierKey>
    let onToggleModifier: (KeyboardModifierKey) -> Void
    let onSendKey: (KeyboardShortcutKey) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 10) {
                ForEach(KeyboardModifierKey.allCases) { modifier in
                    shortcutButton(
                        title: modifier.symbol,
                        subtitle: modifier.title,
                        isActive: activeModifiers.contains(modifier),
                        action: { onToggleModifier(modifier) }
                    )
                }

                Divider()
                    .frame(height: 24)

                ForEach(KeyboardShortcutKey.allCases) { key in
                    shortcutButton(
                        title: key.title,
                        subtitle: nil,
                        isActive: false,
                        action: { onSendKey(key) }
                    )
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
        }
        .background(.ultraThinMaterial, in: Capsule())
        .overlay(
            Capsule()
                .strokeBorder(Color.white.opacity(0.16))
        )
        .shadow(color: .black.opacity(0.18), radius: 12, y: 6)
    }

    private func shortcutButton(
        title: String,
        subtitle: String?,
        isActive: Bool,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            VStack(spacing: subtitle == nil ? 0 : 2) {
                Text(title)
                    .font(.system(size: 15, weight: .semibold, design: .rounded))
                if let subtitle {
                    Text(subtitle)
                        .font(.caption2.weight(.medium))
                }
            }
            .foregroundStyle(isActive ? Color.white : Color.primary)
            .frame(minWidth: subtitle == nil ? 40 : 52, minHeight: 38)
            .padding(.horizontal, subtitle == nil ? 4 : 8)
            .background(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .fill(isActive ? Color.accentColor : Color(.systemBackground).opacity(0.82))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(Color.white.opacity(isActive ? 0.10 : 0.14))
            )
        }
        .buttonStyle(.plain)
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

    private let pointerSize = CGSize(width: 14, height: 20)

    var body: some View {
        PointerShape()
            .fill(isPressed ? Color.accentColor : .black)
            .overlay(
                PointerShape()
                    .stroke(isPressed ? Color.white.opacity(0.45) : Color.white.opacity(0.22), lineWidth: 0.8)
            )
            .frame(width: pointerSize.width, height: pointerSize.height, alignment: .topLeading)
            .shadow(color: .black.opacity(0.28), radius: 1.5, x: 0.8, y: 0.8)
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
    let onPointerMove: (CGSize) -> Void
    let onTap: () -> Void
    let onDoubleTap: () -> Void
    let onSecondaryTap: () -> Void
    let onLongPressStateChanged: (Bool) -> Void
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
        private var trackedSingleTouch: UITouch?
        private var singleTouchStartLocation: CGPoint?
        private var singleTouchLastLocation: CGPoint?
        private var singleTouchDidMove = false
        private let longPressMovementThreshold: CGFloat = 10
        private let longPressDelay: TimeInterval = 0.35
        private var pendingLongPressWorkItem: DispatchWorkItem?
        private var isLongPressActive = false

        init(coordinator: Coordinator) {
            self.coordinator = coordinator
            super.init(frame: .zero)
            setupRecognizer()
        }

        required init?(coder: NSCoder) {
            fatalError("init(coder:) has not been implemented")
        }

        private func setupRecognizer() {
            let singleTap = UITapGestureRecognizer(target: coordinator, action: #selector(Coordinator.handleSingleTapGesture(_:)))
            singleTap.numberOfTouchesRequired = 1
            singleTap.numberOfTapsRequired = 1
            singleTap.delegate = coordinator
            singleTap.cancelsTouchesInView = false

            let doubleTap = UITapGestureRecognizer(target: coordinator, action: #selector(Coordinator.handleDoubleTapGesture(_:)))
            doubleTap.numberOfTouchesRequired = 1
            doubleTap.numberOfTapsRequired = 2
            doubleTap.delegate = coordinator
            doubleTap.cancelsTouchesInView = false
            singleTap.require(toFail: doubleTap)

            let pan = UIPanGestureRecognizer(target: coordinator, action: #selector(Coordinator.handlePan(_:)))
            pan.minimumNumberOfTouches = 2
            pan.maximumNumberOfTouches = 2
            pan.delegate = coordinator
            pan.cancelsTouchesInView = false
            pan.delaysTouchesBegan = false
            pan.delaysTouchesEnded = false

            let secondaryTap = UITapGestureRecognizer(target: coordinator, action: #selector(Coordinator.handleSecondaryTap(_:)))
            secondaryTap.numberOfTouchesRequired = 2
            secondaryTap.numberOfTapsRequired = 1
            secondaryTap.delegate = coordinator
            secondaryTap.cancelsTouchesInView = false
            secondaryTap.require(toFail: pan)

            addGestureRecognizer(singleTap)
            addGestureRecognizer(doubleTap)
            addGestureRecognizer(pan)
            addGestureRecognizer(secondaryTap)
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            super.touchesBegan(touches, with: event)

            guard trackedSingleTouch == nil,
                  activeTouchCount(in: event) == 1,
                  let touch = touches.first else {
                return
            }

            let location = touch.location(in: self)
            guard coordinator.isLocationInteractive(location, in: self) else {
                resetSingleTouchTracking()
                return
            }

            trackedSingleTouch = touch
            singleTouchStartLocation = location
            singleTouchLastLocation = location
            singleTouchDidMove = false
            scheduleLongPress()
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            super.touchesMoved(touches, with: event)

            guard activeTouchCount(in: event) == 1,
                  let touch = trackedTouch(in: touches),
                  let lastLocation = singleTouchLastLocation else {
                endLongPressIfNeeded()
                resetSingleTouchTracking()
                return
            }

            let location = touch.location(in: self)
            let delta = CGSize(
                width: location.x - lastLocation.x,
                height: location.y - lastLocation.y
            )

            let movementFromStart = hypot(location.x - (singleTouchStartLocation?.x ?? location.x),
                                          location.y - (singleTouchStartLocation?.y ?? location.y))
            if !isLongPressActive && movementFromStart > longPressMovementThreshold {
                cancelPendingLongPress()
            }

            if delta != .zero {
                coordinator.handlePointerMove(delta)
                singleTouchDidMove = true
            }

            singleTouchLastLocation = location
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            super.touchesEnded(touches, with: event)

            defer { resetSingleTouchTracking() }

            if isLongPressActive {
                coordinator.handleLongPressStateChanged(false)
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            super.touchesCancelled(touches, with: event)
            if isLongPressActive {
                coordinator.handleLongPressStateChanged(false)
            }
            resetSingleTouchTracking()
        }

        private func scheduleLongPress() {
            cancelPendingLongPress()
            let workItem = DispatchWorkItem { [weak self] in
                guard let self,
                      self.trackedSingleTouch != nil,
                      self.singleTouchDidMove == false else {
                    return
                }
                self.isLongPressActive = true
                self.coordinator.handleLongPressStateChanged(true)
            }
            pendingLongPressWorkItem = workItem
            DispatchQueue.main.asyncAfter(deadline: .now() + longPressDelay, execute: workItem)
        }

        private func endLongPressIfNeeded() {
            guard isLongPressActive else { return }
            coordinator.handleLongPressStateChanged(false)
        }

        private func cancelPendingLongPress() {
            pendingLongPressWorkItem?.cancel()
            pendingLongPressWorkItem = nil
        }

        private func trackedTouch(in touches: Set<UITouch>) -> UITouch? {
            guard let trackedSingleTouch else { return nil }
            return touches.first(where: { $0 === trackedSingleTouch })
        }

        private func activeTouchCount(in event: UIEvent?) -> Int {
            guard let allTouches = event?.allTouches else { return 0 }
            return allTouches.reduce(into: 0) { count, touch in
                switch touch.phase {
                case .began, .moved, .stationary:
                    count += 1
                default:
                    break
                }
            }
        }

        private func resetSingleTouchTracking() {
            cancelPendingLongPress()
            trackedSingleTouch = nil
            singleTouchStartLocation = nil
            singleTouchLastLocation = nil
            singleTouchDidMove = false
            isLongPressActive = false
        }
    }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var parent: TwoFingerScrollView
        private var lastTranslation: CGPoint = .zero
        private var inertiaWorkItem: DispatchWorkItem?
        private let inertiaFrameInterval: TimeInterval = 1.0 / 60.0
        private let inertiaVelocityThreshold: CGFloat = 120
        private let inertiaDecay: CGFloat = 0.9
        private let inertiaStepScale: CGFloat = 0.022

        init(parent: TwoFingerScrollView) {
            self.parent = parent
        }

        func handleSingleTap() {
            parent.onTap()
        }

        func handleDoubleTap() {
            parent.onDoubleTap()
        }

        @objc func handleSingleTapGesture(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended,
                  shouldHandle(recognizer: recognizer) else { return }
            parent.onTap()
        }

        @objc func handleDoubleTapGesture(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended,
                  shouldHandle(recognizer: recognizer) else { return }
            parent.onDoubleTap()
        }

        func handleSecondaryTap() {
            parent.onSecondaryTap()
        }

        func handleLongPressStateChanged(_ isPressed: Bool) {
            parent.onLongPressStateChanged(isPressed)
        }

        func handlePointerMove(_ delta: CGSize) {
            if delta != .zero {
                parent.onPointerMove(delta)
            }
        }

        @objc func handlePan(_ recognizer: UIPanGestureRecognizer) {
            guard shouldHandle(recognizer: recognizer),
                  let view = recognizer.view else {
                if recognizer.state == .ended || recognizer.state == .cancelled || recognizer.state == .failed {
                    lastTranslation = .zero
                }
                return
            }
            let translation = recognizer.translation(in: view)
            let delta = CGSize(
                width: translation.x - lastTranslation.x,
                height: translation.y - lastTranslation.y
            )

            switch recognizer.state {
            case .began:
                cancelScrollInertia()
                lastTranslation = translation
            case .changed:
                if delta != .zero {
                    parent.onScroll(delta)
                }
                lastTranslation = translation
            case .ended, .cancelled, .failed:
                let velocity = recognizer.velocity(in: view)
                startScrollInertia(with: velocity)
                lastTranslation = .zero
            default:
                break
            }
        }

        @objc func handleSecondaryTap(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended,
                  shouldHandle(recognizer: recognizer) else { return }
            parent.onSecondaryTap()
        }

        func isLocationInteractive(_ location: CGPoint, in view: UIView) -> Bool {
            let frame = effectiveInteractiveFrame(in: view)
            return frame.contains(location)
        }

        private func effectiveInteractiveFrame(in view: UIView) -> CGRect {
            let proposedFrame = parent.interactiveFrameProvider()
            let bounds = view.bounds
            guard bounds.isEmpty == false else { return proposedFrame }
            let clippedFrame = proposedFrame.intersection(bounds)
            if clippedFrame.width < 44 || clippedFrame.height < 44 {
                return bounds
            }
            return clippedFrame.insetBy(dx: -24, dy: -24).intersection(bounds)
        }

        private func shouldHandle(recognizer: UIGestureRecognizer) -> Bool {
            guard let view = recognizer.view else { return false }
            let location = recognizer.location(in: view)
            return isLocationInteractive(location, in: view)
        }

        func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
            shouldHandle(recognizer: gestureRecognizer)
        }

        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            guard let view = gestureRecognizer.view else { return false }
            let location = touch.location(in: view)
            let frame = effectiveInteractiveFrame(in: view)
            return frame.contains(location)
        }

        private func startScrollInertia(with velocity: CGPoint) {
            let initialVelocity = CGSize(width: velocity.x, height: velocity.y)
            guard max(abs(initialVelocity.width), abs(initialVelocity.height)) >= inertiaVelocityThreshold else {
                cancelScrollInertia()
                return
            }

            cancelScrollInertia()
            scheduleScrollInertiaStep(velocity: initialVelocity)
        }

        private func scheduleScrollInertiaStep(velocity: CGSize) {
            let workItem = DispatchWorkItem { [weak self] in
                guard let self else { return }

                let delta = CGSize(
                    width: velocity.width * self.inertiaStepScale,
                    height: velocity.height * self.inertiaStepScale
                )
                if delta != .zero {
                    self.parent.onScroll(delta)
                }

                let nextVelocity = CGSize(
                    width: velocity.width * self.inertiaDecay,
                    height: velocity.height * self.inertiaDecay
                )
                if max(abs(nextVelocity.width), abs(nextVelocity.height)) >= self.inertiaVelocityThreshold {
                    self.scheduleScrollInertiaStep(velocity: nextVelocity)
                } else {
                    self.inertiaWorkItem = nil
                }
            }

            inertiaWorkItem = workItem
            DispatchQueue.main.asyncAfter(deadline: .now() + inertiaFrameInterval, execute: workItem)
        }

        private func cancelScrollInertia() {
            inertiaWorkItem?.cancel()
            inertiaWorkItem = nil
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
    @Binding var position: CGPoint?
    let containerSize: CGSize
    let isKeyboardActive: Bool
    let toggleKeyboard: () -> Void
    let openDisplayPicker: () -> Void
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
    @GestureState private var dragTranslation: CGSize = .zero
    @State private var showsMoreActions = false

    var body: some View {
        ZStack(alignment: .topLeading) {
            if isExpanded {
                expandedMenu
                    .transition(.move(edge: directionX > 0 ? .leading : .trailing).combined(with: .opacity))
            }
            mainButton
        }
        .frame(width: containerSize.width, height: containerSize.height, alignment: .topLeading)
        .onAppear {
            initializePositionIfNeeded()
        }
        .onChange(of: containerSize) { _ in
            clampPositionIfNeeded()
        }
        .onChange(of: isExpanded) { expanded in
            if !expanded {
                showsMoreActions = false
            }
        }
    }

    private var expandedMenu: some View {
        VStack(alignment: directionX > 0 ? .leading : .trailing, spacing: 10) {
            if showsMoreActions {
                secondaryStrip
            }

            HStack(spacing: 10) {
                if directionX < 0 {
                    primaryStrip
                    zoomBadge
                } else {
                    zoomBadge
                    primaryStrip
                }
            }
        }
        .position(x: menuCenterX, y: currentPosition.y - (showsMoreActions ? 28 : 0))
    }

    private var mainButton: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .fill(.ultraThinMaterial)
                .overlay(
                    RoundedRectangle(cornerRadius: 18, style: .continuous)
                        .strokeBorder(Color.white.opacity(0.18))
                )
                .shadow(color: Color.black.opacity(0.22), radius: 12, y: 6)

            Image(systemName: isExpanded ? "xmark" : "slider.horizontal.3")
                .font(.system(size: 18, weight: .bold))
                .foregroundStyle(.primary)
        }
        .frame(width: controlSize.width, height: controlSize.height)
        .position(
            x: currentPosition.x + dragTranslation.width,
            y: currentPosition.y + dragTranslation.height
        )
        .gesture(
            DragGesture(minimumDistance: 0)
                .updating($dragTranslation) { value, state, _ in
                    state = value.translation
                }
                .onEnded { value in
                    let distance = hypot(value.translation.width, value.translation.height)
                    if distance < 8 {
                        withAnimation(.spring(response: 0.28, dampingFraction: 0.82)) {
                            let nextExpanded = !isExpanded
                            isExpanded = nextExpanded
                            if !nextExpanded {
                                showsMoreActions = false
                            }
                        }
                    } else {
                        position = clampedPosition(
                            CGPoint(
                                x: currentPosition.x + value.translation.width,
                                y: currentPosition.y + value.translation.height
                            )
                        )
                    }
                }
        )
        .accessibilityLabel(isExpanded ? "收起控制菜单" : "展开控制菜单")
    }

    private var primaryItems: [LinearMenuItem] {
        [
            LinearMenuItem(
                id: "keyboard",
                systemName: isKeyboardActive ? "keyboard.fill" : "keyboard",
                label: "键盘",
                isActive: isKeyboardActive,
                isEnabled: true,
                action: toggleKeyboard
            ),
            LinearMenuItem(
                id: "display",
                systemName: "display.2",
                label: "显示器",
                isActive: false,
                isEnabled: true,
                action: openDisplayPicker
            ),
            LinearMenuItem(
                id: "zoomOut",
                systemName: "minus.magnifyingglass",
                label: "缩小",
                isActive: false,
                isEnabled: zoomScale > 1.01,
                action: {
                    setZoom(max(1.0, (zoomScale - 0.25).rounded(to: 2)))
                }
            ),
            LinearMenuItem(
                id: "zoomIn",
                systemName: "plus.magnifyingglass",
                label: "放大",
                isActive: false,
                isEnabled: zoomScale < 3.99,
                action: {
                    setZoom(min(4.0, (zoomScale + 0.25).rounded(to: 2)))
                }
            ),
            LinearMenuItem(
                id: "more",
                systemName: showsMoreActions ? "ellipsis.circle.fill" : "ellipsis.circle",
                label: "更多",
                isActive: showsMoreActions,
                isEnabled: true,
                action: {
                    withAnimation(.spring(response: 0.28, dampingFraction: 0.82)) {
                        showsMoreActions.toggle()
                    }
                }
            )
        ]
    }

    private var secondaryItems: [LinearMenuItem] {
        [
            LinearMenuItem(
                id: "trackpad",
                systemName: isTrackpadModeEnabled ? "rectangle.and.hand.point.up.left.fill" : "rectangle.and.hand.point.up.left",
                label: "触控板",
                isActive: isTrackpadModeEnabled,
                isEnabled: true,
                action: toggleTrackpadMode
            ),
            LinearMenuItem(
                id: "hold",
                systemName: isPointerHoldEnabled ? "hand.tap.fill" : "hand.tap",
                label: "拖拽锁定",
                isActive: isPointerHoldEnabled,
                isEnabled: isTrackpadModeEnabled,
                action: togglePointerHold
            ),
            LinearMenuItem(
                id: "pan",
                systemName: isPanModeEnabled ? "hand.draw.fill" : "hand.draw",
                label: "浏览",
                isActive: isPanModeEnabled,
                isEnabled: canPan,
                action: togglePanMode
            ),
            LinearMenuItem(
                id: "clipboard",
                systemName: "doc.on.doc",
                label: "剪贴板",
                isActive: false,
                isEnabled: true,
                action: syncClipboard
            )
        ]
    }

    private var currentPosition: CGPoint {
        position ?? defaultPosition
    }

    private var defaultPosition: CGPoint {
        CGPoint(x: 54, y: max(54, containerSize.height - 86))
    }

    private var directionX: CGFloat {
        currentPosition.x < containerSize.width / 2 ? 1 : -1
    }

    private var controlSize: CGSize {
        CGSize(width: 56, height: 56)
    }

    private var badgeWidth: CGFloat {
        64
    }

    private var itemWidth: CGFloat {
        44
    }

    private func stripWidth(for count: Int) -> CGFloat {
        CGFloat(count) * itemWidth + CGFloat(max(0, count - 1)) * 10 + 20
    }

    private var primaryStripWidth: CGFloat {
        stripWidth(for: primaryItems.count)
    }

    private var secondaryStripWidth: CGFloat {
        stripWidth(for: secondaryItems.count)
    }

    private var primaryRowWidth: CGFloat {
        primaryStripWidth + 10 + badgeWidth
    }

    private var expandedMenuWidth: CGFloat {
        max(primaryRowWidth, showsMoreActions ? secondaryStripWidth : 0)
    }

    private var menuCenterX: CGFloat {
        let spacing: CGFloat = 12
        let halfControl = controlSize.width / 2
        let totalHalf = expandedMenuWidth / 2
        let desired = currentPosition.x + directionX * (halfControl + spacing + totalHalf)
        let minX = totalHalf + 12
        let maxX = max(minX, containerSize.width - totalHalf - 12)
        return min(max(desired, minX), maxX)
    }

    private func initializePositionIfNeeded() {
        guard position == nil else { return }
        position = defaultPosition
    }

    private func clampPositionIfNeeded() {
        guard let position else {
            self.position = defaultPosition
            return
        }
        self.position = clampedPosition(position)
    }

    private func clampedPosition(_ point: CGPoint) -> CGPoint {
        let inset: CGFloat = controlSize.width / 2 + 10
        return CGPoint(
            x: min(max(point.x, inset), max(inset, containerSize.width - inset)),
            y: min(max(point.y, inset + 4), max(inset + 4, containerSize.height - inset - 18))
        )
    }

    private var primaryStrip: some View {
        strip(for: primaryItems)
    }

    private var secondaryStrip: some View {
        strip(for: secondaryItems)
    }

    private func strip(for items: [LinearMenuItem]) -> some View {
        HStack(spacing: 10) {
            ForEach(items) { item in
                linearActionButton(for: item)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(.ultraThinMaterial, in: Capsule())
        .overlay(
            Capsule()
                .strokeBorder(Color.white.opacity(0.18))
        )
        .shadow(color: Color.black.opacity(0.18), radius: 10, y: 6)
    }

    private var zoomBadge: some View {
        Text("\(zoomScale, specifier: "%.2f")x")
            .font(.caption.monospacedDigit())
            .frame(width: badgeWidth)
            .padding(.vertical, 8)
            .background(.ultraThinMaterial, in: Capsule())
            .overlay(
                Capsule()
                    .strokeBorder(Color.white.opacity(0.18))
            )
            .shadow(color: Color.black.opacity(0.18), radius: 8, y: 4)
    }

    private func linearActionButton(for item: LinearMenuItem) -> some View {
        Button(action: item.action) {
            Image(systemName: item.systemName)
                .font(.system(size: 18, weight: .semibold))
                .foregroundStyle(item.isEnabled ? .primary : .secondary)
                .frame(width: itemWidth, height: itemWidth)
                .background(
                    Circle()
                        .fill(item.isActive ? Color.accentColor.opacity(0.22) : Color(.systemBackground).opacity(0.82))
                        .overlay(
                            Circle()
                                .strokeBorder(Color.white.opacity(0.14))
                        )
                )
        }
        .buttonStyle(.plain)
        .disabled(!item.isEnabled)
        .opacity(item.isEnabled ? 1.0 : 0.45)
        .accessibilityLabel(item.label)
        .accessibilityValue(item.isActive ? "已开启" : "未开启")
    }

    private struct LinearMenuItem: Identifiable {
        let id: String
        let systemName: String
        let label: String
        let isActive: Bool
        let isEnabled: Bool
        let action: () -> Void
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
    let resolutionDescription: String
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
            rows.append(InfoRow(id: "display", icon: "rectangle.on.rectangle", text: displayDescription))
            rows.append(InfoRow(id: "resolution", icon: "display", text: "分辨率 \(resolutionDescription)"))
            if let serverInfo, serverInfo.desktopName.isEmpty == false {
                rows.append(InfoRow(id: "name", icon: "text.alignleft", text: serverInfo.desktopName))
            }
            rows.append(InfoRow(id: "endpoint", icon: "network", text: "\(profile.host):\(profile.port)"))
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
