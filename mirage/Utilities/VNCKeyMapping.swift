import UIKit

enum VNCKeyMapping {
    static func keysym(for key: UIKey) -> UInt32? {
        if key.modifierFlags.contains(.command) {
            return nil
        }

        switch key.keyCode {
        case .keyboardReturnOrEnter:
            return 0xFF0D
        case .keyboardTab:
            return 0xFF09
        case .keyboardDeleteOrBackspace:
            return 0xFF08
        case .keyboardEscape:
            return 0xFF1B
        case .keyboardSpacebar:
            return 0x20
        case .keyboardUpArrow:
            return 0xFF52
        case .keyboardDownArrow:
            return 0xFF54
        case .keyboardLeftArrow:
            return 0xFF51
        case .keyboardRightArrow:
            return 0xFF53
        case .keyboardHome:
            return 0xFF50
        case .keyboardEnd:
            return 0xFF57
        case .keyboardPageUp:
            return 0xFF55
        case .keyboardPageDown:
            return 0xFF56
        case .keyboardInsert:
            return 0xFF63
        case .keyboardDeleteForward:
            return 0xFFFF
        case .keyboardCapsLock:
            return 0xFFE5
        case .keyboardF1:
            return 0xFFBE
        case .keyboardF2:
            return 0xFFBF
        case .keyboardF3:
            return 0xFFC0
        case .keyboardF4:
            return 0xFFC1
        case .keyboardF5:
            return 0xFFC2
        case .keyboardF6:
            return 0xFFC3
        case .keyboardF7:
            return 0xFFC4
        case .keyboardF8:
            return 0xFFC5
        case .keyboardF9:
            return 0xFFC6
        case .keyboardF10:
            return 0xFFC7
        case .keyboardF11:
            return 0xFFC8
        case .keyboardF12:
            return 0xFFC9
        default:
            break
        }

        let characters = key.charactersIgnoringModifiers ?? ""
        if let scalar = characters.unicodeScalars.first,
           scalar.value != 0 {
            switch scalar.value {
            case 0x0008:
                return 0xFF08
            case 0x0009:
                return 0xFF09
            case 0x000D:
                return 0xFF0D
            case 0x001B:
                return 0xFF1B
            case 0x007F:
                return 0xFFFF
            default:
                return UInt32(scalar.value)
            }
        }

        return nil
    }
}
