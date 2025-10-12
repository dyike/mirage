import SwiftUI
import UIKit

struct TextInputCaptureView: UIViewRepresentable {
    @Binding var isFirstResponder: Bool
    var onInsertText: (String) -> Void
    var onDeleteBackward: () -> Void

    func makeUIView(context: Context) -> KeyboardTextView {
        let textView = KeyboardTextView()
        textView.backgroundColor = .clear
        textView.isHidden = true
        textView.onInsertText = onInsertText
        textView.onDeleteBackward = onDeleteBackward
        textView.autocorrectionType = .no
        textView.autocapitalizationType = .none
        textView.spellCheckingType = .no
        textView.smartDashesType = .no
        textView.smartQuotesType = .no
        textView.smartInsertDeleteType = .no
        textView.text = ""
        return textView
    }

    func updateUIView(_ uiView: KeyboardTextView, context: Context) {
        uiView.onInsertText = onInsertText
        uiView.onDeleteBackward = onDeleteBackward
        if isFirstResponder {
            if uiView.window != nil && !uiView.isFirstResponder {
                uiView.becomeFirstResponder()
            }
        } else if uiView.isFirstResponder {
            uiView.resignFirstResponder()
            uiView.text = ""
        }
    }
}

final class KeyboardTextView: UITextView {
    var onInsertText: ((String) -> Void)?
    var onDeleteBackward: (() -> Void)?

    override var canBecomeFirstResponder: Bool { true }

    override func insertText(_ text: String) {
        super.insertText(text)
        onInsertText?(text)
        self.text = ""
    }

    override func deleteBackward() {
        super.deleteBackward()
        onDeleteBackward?()
    }
}
