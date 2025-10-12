import SwiftUI
import UIKit

struct KeyboardCaptureView: UIViewRepresentable {
    typealias KeyHandler = (UInt32) -> Void

    var isEnabled: Bool
    var onKeyDown: KeyHandler
    var onKeyUp: KeyHandler

    func makeUIView(context: Context) -> KeyCaptureUIView {
        let view = KeyCaptureUIView()
        view.onKeyDown = onKeyDown
        view.onKeyUp = onKeyUp
        view.isHardwareCaptureEnabled = isEnabled
        return view
    }

    func updateUIView(_ uiView: KeyCaptureUIView, context: Context) {
        uiView.onKeyDown = onKeyDown
        uiView.onKeyUp = onKeyUp
        uiView.isHardwareCaptureEnabled = isEnabled
    }
}

final class KeyCaptureUIView: UIView {
    var onKeyDown: ((UInt32) -> Void)?
    var onKeyUp: ((UInt32) -> Void)?
    var isHardwareCaptureEnabled: Bool = true {
        didSet { updateResponder() }
    }

    override var canBecomeFirstResponder: Bool { isHardwareCaptureEnabled }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        updateResponder()
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        handle(presses: presses, isDown: true)
        super.pressesBegan(presses, with: event)
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        handle(presses: presses, isDown: false)
        super.pressesEnded(presses, with: event)
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        handle(presses: presses, isDown: false)
        super.pressesCancelled(presses, with: event)
    }

    private func handle(presses: Set<UIPress>, isDown: Bool) {
        for press in presses {
            guard let key = press.key else { continue }

            if let keysym = VNCKeyMapping.keysym(for: key) {
                if isDown {
                    onKeyDown?(keysym)
                } else {
                    onKeyUp?(keysym)
                }
            }
        }
    }

    private func updateResponder() {
        if isHardwareCaptureEnabled {
            if window != nil && !isFirstResponder {
                becomeFirstResponder()
            }
        } else if isFirstResponder {
            resignFirstResponder()
        }
    }
}
