package ui

import (
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

// editor adds or edits a connection in a modal sheet. The password typed
// here is used for this connection only; it is not saved.
type editor struct {
	a        *App
	c        connection.Profile
	password string
	clip     *kit.SwitchView
	remember *kit.SwitchView
	err      string
}

func newEditor(a *App, c connection.Profile) *editor {
	if c.Proto == "" {
		prefs := a.store.Preferences()
		c.Proto, c.Quality, c.Clip = connection.ProtocolMac, prefs.Quality, prefs.Clipboard
		if c.Quality == "" {
			c.Quality = connection.QualityAuto
		}
	}
	return &editor{a: a, c: c, clip: kit.Switch("", c.Clip).Color(colOnline).FocusRing(false), remember: kit.Switch("", c.Remember).Color(colOnline).FocusRing(false)}
}

func (e *editor) Render(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	title := "新建连接"
	if e.c.ID != "" {
		title = "编辑连接"
	}
	header := el.Div().Row().H(el.Dp(60)).NoShrink().Px(12).Border(0, colLine).Child(
		el.Div().ID("ed-cancel").W(el.Dp(64)).H(el.Dp(44)).Center().TextColor(colAccent).CursorPointer().Name("取消").
			FocusStyle(noFocusOutline).OnClick(e.a.closeEditor).Child(el.Text("取消").TextSize(16)),
		el.Div().Grow().Center().Child(el.Text(title).TextSize(17).Bold()),
		el.Div().ID("ed-save").W(el.Dp(64)).H(el.Dp(44)).Center().TextColor(colAccent).CursorPointer().Name("保存").
			FocusStyle(noFocusOutline).OnClick(func() { e.save(false) }).Child(el.Text("保存").TextSize(16).Bold()),
	)
	body := el.Div().H(el.Dp(0)).Grow().ScrollY().P(24).Pt(20).Gap(22)
	body.Child(e.protocols(), e.group("服务器", e.field("名称", "可选，例如：书房 Mac", &e.c.Name, false),
		e.field("主机", e.hostHint(), &e.c.Host, false)))
	login := []el.Element{}
	if e.c.Proto != connection.ProtocolVNC {
		hint := "macOS 账户名"
		if e.c.Proto == connection.ProtocolRDP {
			hint = "Windows 用户名或邮箱"
		}
		login = append(login, e.field("用户名", hint, &e.c.User, false))
	}
	passwordHint := "只用于这次连接，不保存"
	if e.remember.Value() {
		passwordHint = "存入系统钥匙串"
		if e.c.Remember {
			passwordHint = "已保存；留空保留原密码"
		}
	}
	login = append(login, e.field("密码", passwordHint, &e.password, true))
	if e.a.vault != nil {
		login = append(login, e.row("记住密码", e.remember.Render(cx)))
	}
	body.Child(e.group("登录", login...))
	if e.c.Proto == connection.ProtocolRDP {
		body.Child(el.Text("Windows RDP 连接暂不可用，可先保存服务器配置。").TextSize(13).TextColor(colMuted))
	}
	if e.c.Proto == connection.ProtocolVNC {
		body.Child(el.Text("VNC 密码最多 8 位。服务器不加密时内容以明文传输，建议只在局域网或 VPN 内使用。").
			TextSize(12).TextColor(colMuted).Px(4).LineHeight(1.5))
	}
	if e.c.Proto != connection.ProtocolRDP {
		body.Child(e.group("显示", e.quality(), e.row("共享剪贴板", e.clip.Render(cx))))
	}
	body.Child(e.group("整理", e.field("分组", "可选，例如：家里", &e.c.Group, false)))
	if e.err != "" {
		body.Child(el.Text(e.err).TextSize(14).TextColor(theme.RGB(0xB3261E)))
	}
	footer := el.Div().NoShrink().Px(24).Pt(14).Pb(18).Border(0, colLine).Child(
		el.Div().ID("ed-connect").H(el.Dp(50)).Rounded(12).Bg(colAccent).TextColor(colSurface).Center().
			CursorPointer().Name("保存并连接").FocusStyle(noFocusOutline).OnClick(func() { e.save(true) }).
			Child(el.Text("保存并连接").TextSize(16).Medium()),
	)
	return el.Div().W(el.Dp(min(580, width-32))).H(el.Dp(min(760, height-32))).Rounded(16).Bg(theme.RGB(0xF7F6F3)).TextColor(colInk).
		Shadow(theme.ElevationLg).Child(header, body, footer)
}

func (e *editor) hostHint() string {
	switch e.c.Proto {
	case connection.ProtocolVNC:
		return "10.0.0.12 或 10.0.0.12:5901"
	case connection.ProtocolRDP:
		return "pc-name 或 192.168.1.40"
	}
	return "mac.local 或 192.168.1.10"
}

func (e *editor) protocols() el.Element {
	seg := el.Div().Grid(3).Gap(4).P(4).Rounded(12).Bg(theme.RGB(0xE6E3DC))
	for _, p := range []struct{ id, label, sub string }{
		{connection.ProtocolMac, "macOS 屏幕共享", "账户密码登录"},
		{connection.ProtocolVNC, "VNC", "Linux · 树莓派 · 其他"},
		{connection.ProtocolRDP, "Windows 远程桌面", "即将支持"},
	} {
		on := e.c.Proto == p.id
		b := el.Div().ID("proto-" + p.id).H(el.Dp(56)).Rounded(9).Center().Gap(1).Name(p.label).Selected(on)
		if on {
			b.Bg(colSurface).Shadow(theme.ElevationSm)
		}
		b.CursorPointer().FocusStyle(noFocusOutline).OnClick(func() { e.c.Proto = p.id })
		seg.Child(b.Child(el.Text(p.label).TextSize(15).Medium(), el.Text(p.sub).TextSize(11).TextColor(colMuted)))
	}
	return seg
}

func (e *editor) group(title string, rows ...el.Element) el.Element {
	box := el.Div().Rounded(12).Bg(colSurface).Border(1, theme.RGB(0xE2DFD8))
	for i, r := range rows {
		if i > 0 {
			box.Child(el.Div().H(el.Dp(1)).Ml(16).Bg(theme.RGB(0xEEEBE5)))
		}
		box.Child(r)
	}
	return el.Div().Gap(8).Child(el.Text(title).TextSize(13).Medium().TextColor(colMuted).Pl(4), box)
}

func (e *editor) row(label string, value el.Element) el.Element {
	return el.Div().Row().MinH(el.Dp(50)).Px(16).Child(el.Text(label).TextSize(16).Grow(), value)
}

func (e *editor) field(label, hint string, v *string, password bool) el.Element {
	in := el.Input().ID("ed-"+label).Name(label).Placeholder(hint).Bind(v).Grow().Border(0, colSurface).Bg(colSurface)
	if password {
		in.Password().Mono().TextSize(16)
	}
	if label == "主机" {
		in.Mono()
	}
	return el.Div().Row().MinH(el.Dp(50)).Px(16).ID("ed-row-"+label).FocusOnPress("ed-"+label).Child(
		el.Text(label).TextSize(16).W(el.Dp(92)).NoShrink(), in)
}

func (e *editor) quality() el.Element {
	seg := el.Div().Row().Gap(3).P(3).Rounded(9).Bg(theme.RGB(0xEEEBE5))
	for _, q := range []struct{ id, label string }{{connection.QualityAuto, "自动"}, {connection.QualitySmooth, "流畅"}, {connection.QualityClear, "清晰"}} {
		on := e.c.Quality == q.id
		b := el.Div().ID("q-" + q.id).Px(14).H(el.Dp(32)).Rounded(7).Center().CursorPointer().Name(q.label).Selected(on).
			FocusStyle(noFocusOutline).OnClick(func() { e.c.Quality = q.id }).Child(el.Text(q.label).TextSize(14))
		if on {
			b.Bg(colSurface).Shadow(theme.ElevationSm)
		}
		seg.Child(b)
	}
	return e.row("画质", seg)
}

func (e *editor) save(connect bool) {
	e.c.Host = strings.TrimSpace(e.c.Host)
	e.c.Name = strings.TrimSpace(e.c.Name)
	e.c.User = strings.TrimSpace(e.c.User)
	e.c.Group = strings.TrimSpace(e.c.Group)
	e.c.Clip = e.clip.Value()
	switch {
	case e.c.Host == "":
		e.err = "请输入主机地址。"
		return
	case e.c.Proto == connection.ProtocolMac && e.c.User == "":
		e.err = "macOS 屏幕共享需要账户名。"
		return
	}
	remember := e.a.vault != nil && e.remember.Value()
	if remember && e.password == "" && !e.c.Remember {
		e.err = "请输入要保存到钥匙串的密码。"
		return
	}
	if e.c.ID == "" {
		e.c.ID = connection.NewID()
	}
	if remember && e.password != "" {
		if err := e.a.vault.Set(e.c.ID, e.password); err != nil {
			e.err = err.Error()
			return
		}
	} else if !remember && e.c.Remember && e.a.vault != nil {
		if err := e.a.vault.Delete(e.c.ID); err != nil {
			e.err = err.Error()
			return
		}
	}
	e.c.Remember = remember
	c, err := e.a.store.Put(e.c)
	if err != nil {
		e.err = "保存连接失败：" + err.Error()
		return
	}
	e.a.closeEditor()
	if connect {
		if c.Remember && e.password == "" {
			e.a.connect(c)
		} else {
			e.a.dial(c, e.password)
		}
	}
}

// prompt asks for the password of a saved connection before connecting.
type prompt struct {
	a        *App
	c        connection.Profile
	password string
	focused  bool
	err      string
}

func (p *prompt) Render(cx *el.Context) el.Element {
	if !p.focused {
		cx.Focus("pw")
		p.focused = true
	}
	go1 := func() {
		if p.a.prompt != p {
			return
		}
		if p.c.Remember && p.a.vault != nil {
			if err := p.a.vault.Set(p.c.ID, p.password); err != nil {
				p.err = err.Error()
				return
			}
		}
		p.a.prompt = nil
		p.a.dial(p.c, p.password)
	}
	who := p.c.Host
	if p.c.User != "" {
		who = p.c.User + " @ " + p.c.Host
	}
	width, height := cx.ViewportSize()
	form := el.Div().W(el.Dp(min(400, width-32))).MaxH(el.Dp(height-32)).ScrollY().P(24).Gap(18).Rounded(16).Bg(colSurface).TextColor(colInk).Shadow(theme.ElevationLg).Child(
		el.Text("连接到 "+p.c.Title()).TextSize(18).Bold(),
		el.Text(who).TextSize(13).Mono().TextColor(colMuted),
		el.Div().Gap(8).Child(
			el.Text("密码").TextSize(13).Medium().TextColor(colMuted),
			el.Input().ID("pw").Name("密码").Placeholder("输入连接密码").Password().Mono().TextSize(16).
				H(el.Dp(44)).Px(14).Rounded(10).Bg(colGround).Border(1, colLine).
				FocusStyle(func(style *el.Style) { style.BorderColor(colLine) }).
				Bind(&p.password).OnSubmit(func(password string) { p.password = password; go1() }),
		),
	)
	if p.err != "" {
		form.Child(el.Text(p.err).TextSize(13).TextColor(theme.RGB(0xB3261E)))
	}
	return form.Child(
		el.Div().Row().Gap(10).Justify(el.End).Child(
			el.Div().ID("pw-cancel").H(el.Dp(44)).MinW(el.Dp(76)).Px(18).Rounded(10).Bg(colGround).Center().CursorPointer().Name("取消").
				FocusStyle(noFocusOutline).OnClick(func() { p.a.prompt = nil }).Child(el.Text("取消").TextSize(15)),
			el.Div().ID("pw-connect").H(el.Dp(44)).MinW(el.Dp(76)).Px(18).Rounded(10).Bg(colAccent).TextColor(colSurface).Center().CursorPointer().Name("连接").
				FocusStyle(noFocusOutline).OnClick(go1).Child(el.Text("连接").TextSize(15).Medium()),
		),
	)
}
