package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

type settings struct {
	a     *App
	prefs store.Preferences
	clip  *kit.SwitchView
	err   string
}

func (a *App) openSettings() {
	prefs := a.store.Preferences()
	if prefs.Quality == "" {
		prefs.Quality = connection.QualityAuto
	}
	a.settings = &settings{a: a, prefs: prefs, clip: kit.Switch("", prefs.Clipboard).Color(colOnline)}
}

func (settings *settings) Render(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	form := &editor{a: settings.a, c: connection.Profile{Quality: settings.prefs.Quality}}
	return el.Div().W(el.Dp(min(580, width-32))).MaxH(el.Dp(height-32)).ScrollY().P(24).Gap(22).Rounded(16).Bg(colGround).TextColor(colInk).Child(
		el.Text("设置").TextSize(20).Bold(),
		form.group("新建连接的默认设置", settings.quality(), form.row("共享剪贴板", settings.clip.Render(cx))),
		el.Div().Gap(8).Child(el.Text("协议支持").TextSize(13).TextColor(colMuted), el.Text("macOS 屏幕共享 · VNC").TextSize(15), el.Text("Windows RDP 的协议实现尚未接入。").TextSize(13).TextColor(colMuted)),
		el.Div().Gap(8).Child(el.Text("连接数据").TextSize(13).TextColor(colMuted), el.Text(settings.a.store.Directory()).TextSize(12).Mono(), el.Text("连接记录保存在本机。开启“记住密码”后，密码存入系统钥匙串。").TextSize(13).TextColor(colMuted)),
		el.Text(settings.err).TextSize(13),
		el.Div().Row().Justify(el.End).Gap(10).Child(
			kit.Button("取消", func() { settings.a.settings = nil }).Variant(kit.ButtonSecondary).Render(cx),
			kit.Button("保存", func() {
				settings.prefs.Clipboard = settings.clip.Value()
				if err := settings.a.store.SetPreferences(settings.prefs); err != nil {
					settings.err = "保存失败：" + err.Error()
					return
				}
				settings.a.settings = nil
			}).Render(cx),
		),
	)
}

func (settings *settings) quality() el.Element {
	row := el.Div().Row().MinH(el.Dp(50)).Px(16).Child(el.Text("画质").TextSize(16).Grow())
	for _, choice := range []struct{ id, label string }{{connection.QualityAuto, "自动"}, {connection.QualitySmooth, "流畅"}, {connection.QualityClear, "清晰"}} {
		button := el.Div().ID("default-quality-" + choice.id).H(el.Dp(40)).Px(12).Rounded(8).Center().CursorPointer().Name(choice.label).Selected(settings.prefs.Quality == choice.id).OnClick(func() { settings.prefs.Quality = choice.id }).Child(el.Text(choice.label).TextSize(14))
		if settings.prefs.Quality == choice.id {
			button.Bg(colField)
		}
		row.Child(button)
	}
	return row
}

func (a *App) deleteDialog(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	profile := *a.deleting
	return el.Div().W(el.Dp(min(400, width-32))).P(24).Gap(18).Rounded(16).Bg(colSurface).TextColor(colInk).Child(
		el.Text("删除连接？").TextSize(20).Bold(),
		el.Text("将删除“"+profile.Title()+"”及其预览，不会影响远端电脑。").TextSize(15),
		el.Div().Row().Justify(el.End).Gap(10).Child(
			kit.Button("取消", func() { a.deleting = nil }).Variant(kit.ButtonSecondary).Render(cx),
			kit.Button("删除", func() {
				if profile.Remember && a.vault != nil {
					if err := a.vault.Delete(profile.ID); err != nil {
						a.status = err.Error()
						a.deleting = nil
						return
					}
				}
				if err := a.store.Delete(profile.ID); err != nil {
					a.status = "删除连接失败：" + err.Error()
				}
				a.deleting = nil
			}).Render(cx),
		),
	)
}
