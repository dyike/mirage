package ui

import (
	"github.com/dyike/mirage/internal/nativefield"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

type inputSwitchEditor struct {
	open              bool
	text, err, source string
	field             el.Element
	fieldScroll       focusedFieldScroll
}

func inputSwitchLabel(proto, value string) string {
	parts := connection.InputSwitchChord(value)
	for i, part := range parts {
		switch part {
		case "ctrl":
			parts[i] = "Ctrl"
		case "super":
			parts[i] = "Super"
			if proto == connection.ProtocolMac {
				parts[i] = "⌘"
			} else if proto == connection.ProtocolRDP {
				parts[i] = "Win"
			}
		case "alt":
			parts[i] = "Alt"
			if proto == connection.ProtocolMac {
				parts[i] = "Option"
			}
		case "right_alt":
			parts[i] = "Right Option"
		case "right_super":
			parts[i] = "Right Cmd"
		case "caps_lock":
			parts[i] = "Caps Lock"
		default:
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "+")
}

// Both entry points share presets, validation and custom chord editing.
func inputSwitchPicker(a *App, cx *el.Context, prefix, proto, value string, edit *inputSwitchEditor, dark, disabled bool, change func(string)) el.Element {
	height, textSize, muted, background := float32(44), float32(14), colMuted, colSurface
	if dark {
		height, textSize, muted, background = sessionControlSize, 12, colChromeDim, colChromeKey
	}
	custom := strings.HasPrefix(value, "custom:")
	if custom && edit.source != value {
		edit.open, edit.source, edit.text = true, value, inputSwitchLabel(proto, value)
	}
	button := func(id, label string, selected bool, click func()) *el.DivEl {
		name := label
		if !dark {
			name = "Input source switch: " + label
		}
		return choiceControl(selected, dark).ID(prefix + id).Name(name).MinH(el.Dp(height)).P(6).Rounded(8).
			Center().CursorPointer().Disabled(disabled).OnClick(click).Child(el.Text(label).TextSize(textSize))
	}
	options := el.Div().Grid(2).Gap(6)
	for _, option := range inputSwitchOptions(proto) {
		options.Child(button(option[0], option[1], value == option[0], func() {
			edit.open, edit.err = false, ""
			change(option[0])
		}))
	}
	customLabel := "Custom…"
	if custom {
		customLabel = "Custom: " + inputSwitchLabel(proto, value)
	}
	root := el.Div().Gap(6).Child(el.Text("Input source switch").TextSize(12).Medium().TextColor(muted), options,
		button("custom", customLabel, custom, func() {
			if !edit.open {
				edit.text, edit.err = inputSwitchLabel(proto, value), ""
			}
			edit.open = !edit.open
		}))
	if edit.open {
		edit.field = a.localField(cx, prefix+"custom-text", &edit.text, el.Input().Bg(background).Border(0, background).Rounded(7).P(8).TextSize(textSize).
			Disabled(disabled), nativefield.Style{Label: "Custom input source shortcut", Hint: "e.g. Ctrl+Alt+Space", Dark: dark, Disabled: disabled, Size: int(textSize), Padding: 8}, nil)
		root.Child(edit.field)
		root.Child(button("apply", "Apply shortcut", false, func() {
			key, err := connection.ParseInputSwitchShortcut(edit.text)
			if err != nil {
				edit.err = err.Error()
				return
			}
			edit.source, edit.err = key, ""
			change(key)
		}))
		if edit.err != "" {
			root.Child(el.Text(edit.err).TextSize(11).TextColor(muted))
		}
	} else {
		edit.field = nil
	}
	return root
}
