import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

private struct ACPRGB {
    let red: CGFloat
    let green: CGFloat
    let blue: CGFloat
    let alpha: CGFloat

    init(_ red: CGFloat, _ green: CGFloat, _ blue: CGFloat, _ alpha: CGFloat = 1) {
        self.red = red
        self.green = green
        self.blue = blue
        self.alpha = alpha
    }
}

private extension Color {
    static func acpAdaptive(light: ACPRGB, dark: ACPRGB) -> Color {
        #if canImport(UIKit)
        Color(uiColor: UIColor { traitCollection in
            let value = traitCollection.userInterfaceStyle == .dark ? dark : light
            return UIColor(red: value.red, green: value.green, blue: value.blue, alpha: value.alpha)
        })
        #else
        Color(red: dark.red, green: dark.green, blue: dark.blue, opacity: dark.alpha)
        #endif
    }
}

enum ACPTheme {
    static let ink = Color.acpAdaptive(
        light: ACPRGB(0.91, 0.88, 0.78),
        dark: ACPRGB(0.015, 0.018, 0.016)
    )
    static let canvas = Color.acpAdaptive(
        light: ACPRGB(0.96, 0.94, 0.86),
        dark: ACPRGB(0.035, 0.041, 0.036)
    )
    static let panel = Color.acpAdaptive(
        light: ACPRGB(0.985, 0.965, 0.89),
        dark: ACPRGB(0.071, 0.080, 0.070)
    )
    static let panelElevated = Color.acpAdaptive(
        light: ACPRGB(0.93, 0.90, 0.79),
        dark: ACPRGB(0.102, 0.114, 0.099)
    )
    static let line = Color.acpAdaptive(
        light: ACPRGB(0.08, 0.07, 0.04, 0.12),
        dark: ACPRGB(1, 1, 1, 0.085)
    )
    static let accent = Color(red: 0.92, green: 0.76, blue: 0.47)
    static let accentSoft = Color(red: 0.70, green: 0.95, blue: 0.68)
    static let good = Color(red: 0.57, green: 0.88, blue: 0.51)
    static let warn = Color(red: 1.0, green: 0.73, blue: 0.33)
    static let danger = Color(red: 1.0, green: 0.42, blue: 0.38)
    static let cyan = Color(red: 0.45, green: 0.88, blue: 0.92)
    static let text = Color.acpAdaptive(
        light: ACPRGB(0.13, 0.12, 0.08),
        dark: ACPRGB(0.96, 0.95, 0.88)
    )
    static let mutedText = text.opacity(0.68)
    static let softText = text.opacity(0.46)

    static let heroGradient = LinearGradient(
        colors: [
            Color.acpAdaptive(light: ACPRGB(1.0, 0.94, 0.74), dark: ACPRGB(0.15, 0.18, 0.13)),
            Color.acpAdaptive(light: ACPRGB(0.95, 0.91, 0.80), dark: ACPRGB(0.06, 0.075, 0.061)),
            Color.acpAdaptive(light: ACPRGB(0.87, 0.83, 0.71), dark: ACPRGB(0.025, 0.030, 0.026))
        ],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let panelGradient = LinearGradient(
        colors: [
            Color.acpAdaptive(light: ACPRGB(1, 1, 1, 0.36), dark: ACPRGB(1, 1, 1, 0.050)),
            Color.acpAdaptive(light: ACPRGB(1, 1, 1, 0.08), dark: ACPRGB(1, 1, 1, 0.018))
        ],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static func elevated(for tone: ACPEventTone) -> Color {
        color(for: tone).opacity(0.16)
    }

    static func color(for tone: ACPEventTone) -> Color {
        switch tone {
        case .status:
            return accent
        case .thinking:
            return cyan
        case .tool:
            return warn
        case .success:
            return good
        case .error:
            return danger
        }
    }
}

struct ACPPageBanner: View {
    let module: ACPModuleKind

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            ACPIconTile(icon: module.icon, tone: module.tone)

            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    Text(module.commandName)
                        .font(.caption.monospaced().weight(.bold))
                        .foregroundStyle(ACPTheme.accent)
                    Text("PAGE")
                        .font(.caption2.monospaced().weight(.bold))
                        .foregroundStyle(ACPTheme.softText)
                }

                Text(module.title)
                    .font(.system(size: 26, weight: .black, design: .rounded))
                    .foregroundStyle(ACPTheme.text)

                Text(module.summary)
                    .font(.footnote)
                    .foregroundStyle(ACPTheme.mutedText)
                    .fixedSize(horizontal: false, vertical: true)
            }

            Spacer(minLength: 0)
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            ZStack {
                ACPTheme.panel
                ACPTheme.panelGradient
            }
        )
        .clipShape(RoundedRectangle(cornerRadius: 24, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 24, style: .continuous)
                .stroke(ACPTheme.line, lineWidth: 1)
        )
        .shadow(color: Color.black.opacity(0.14), radius: 18, x: 0, y: 12)
    }
}

enum ACPModuleKind: String, CaseIterable, Identifiable {
    case gateway
    case composer
    case queue
    case workspace
    case context
    case conversation
    case actionCenter
    case trace

    var id: String { rawValue }

    var title: String {
        switch self {
        case .gateway:
            return "Home"
        case .composer:
            return "New Task"
        case .queue:
            return "Runs"
        case .workspace:
            return "Workspace"
        case .context:
            return "Context"
        case .conversation:
            return "Conversation"
        case .actionCenter:
            return "Action Center"
        case .trace:
            return "Trace"
        }
    }

    var summary: String {
        switch self {
        case .gateway:
            return "连接家里的 agent hub，同步可用助手。"
        case .composer:
            return "选择 agent、工作目录和要交给它的任务。"
        case .queue:
            return "查看近期运行状态，快速切到正在处理的任务。"
        case .workspace:
            return "阅读回答、处理审批，并观察任务推进情况。"
        case .context:
            return "Who is running, where it runs, and what was asked."
        case .conversation:
            return "Assistant answer and reasoning output."
        case .actionCenter:
            return "Human approvals and intervention points."
        case .trace:
            return "Low-level event stream for debugging."
        }
    }

    var icon: String {
        switch self {
        case .gateway:
            return "network"
        case .composer:
            return "square.and.pencil"
        case .queue:
            return "list.bullet.rectangle"
        case .workspace:
            return "sparkles.rectangle.stack"
        case .context:
            return "tray.full"
        case .conversation:
            return "bubble.left.and.bubble.right"
        case .actionCenter:
            return "shield.lefthalf.filled"
        case .trace:
            return "waveform.path.ecg.rectangle"
        }
    }

    var tone: ACPEventTone {
        switch self {
        case .gateway, .composer, .queue, .context, .trace:
            return .status
        case .workspace, .conversation:
            return .thinking
        case .actionCenter:
            return .tool
        }
    }
}

struct ACPModuleRail: View {
    let modules: [ACPModuleKind]
    @Binding var selectedModule: ACPModuleKind

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 10) {
                ForEach(modules) { module in
                    Button {
                        selectedModule = module
                    } label: {
                        VStack(alignment: .leading, spacing: 7) {
                            HStack(spacing: 7) {
                                Image(systemName: module.icon)
                                    .font(.caption.weight(.bold))
                                Text(module.shortTitle)
                            }
                            .font(.caption.weight(.bold))

                            Text(module.commandName)
                                .font(.caption2.monospaced())
                                .foregroundStyle(selectedModule == module ? Color.black.opacity(0.58) : ACPTheme.softText)
                        }
                        .foregroundStyle(selectedModule == module ? Color.black : ACPTheme.text)
                        .padding(.horizontal, 13)
                        .padding(.vertical, 10)
                        .frame(minWidth: 112, alignment: .leading)
                        .background(
                            selectedModule == module
                            ? ACPTheme.color(for: module.tone)
                            : ACPTheme.panelElevated.opacity(0.82)
                        )
                        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 16, style: .continuous)
                                .stroke(selectedModule == module ? Color.white.opacity(0.18) : ACPTheme.line, lineWidth: 1)
                        )
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 1)
        }
    }
}

struct ACPFilterRail: View {
    let filters: [ACPTaskQueueFilter]
    @Binding var selectedFilter: ACPTaskQueueFilter
    let countProvider: (ACPTaskQueueFilter) -> Int

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(filters) { filter in
                    Button {
                        selectedFilter = filter
                    } label: {
                        HStack(spacing: 6) {
                            Text(filter.title)
                            Text("\(countProvider(filter))")
                                .foregroundStyle(selectedFilter == filter ? Color.black.opacity(0.72) : ACPTheme.softText)
                        }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(selectedFilter == filter ? Color.black : ACPTheme.text)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(selectedFilter == filter ? ACPTheme.accent : ACPTheme.panelElevated)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct ACPWorkspaceTabRail: View {
    let tabs: [ACPWorkspaceTab]
    @Binding var selectedTab: ACPWorkspaceTab

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(tabs) { tab in
                    Button {
                        selectedTab = tab
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: tab.icon)
                            Text(tab.title)
                        }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(selectedTab == tab ? Color.black : ACPTheme.text)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(selectedTab == tab ? ACPTheme.accentSoft : ACPTheme.panelElevated)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct ACPQueueSearchField: View {
    @Binding var text: String
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding? = nil

    var body: some View {
        HStack(spacing: 8) {
            Text("/")
                .font(.footnote.monospaced().weight(.bold))
                .foregroundStyle(ACPTheme.accent)
            searchField

            if text.isEmpty == false {
                Button {
                    text = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(ACPTheme.softText)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(ACPTheme.ink.opacity(0.68))
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(ACPTheme.line, lineWidth: 1)
        )
    }

    @ViewBuilder
    private var searchField: some View {
        if let focusedField {
            TextField("搜索任务、Agent、目录或状态", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .foregroundStyle(ACPTheme.text)
                .focused(focusedField, equals: .queueSearch)
        } else {
            TextField("搜索任务、Agent、目录或状态", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .foregroundStyle(ACPTheme.text)
        }
    }
}

struct ACPModulePanel<Content: View>: View {
    let module: ACPModuleKind
    @ViewBuilder let content: Content

    var body: some View {
        ACPPanel {
            VStack(alignment: .leading, spacing: 14) {
                HStack(alignment: .top, spacing: 12) {
                    ACPIconTile(icon: module.icon, tone: module.tone)

                    VStack(alignment: .leading, spacing: 4) {
                        Text(module.title)
                            .font(.headline.weight(.bold))
                            .foregroundStyle(ACPTheme.text)
                        Text(module.summary)
                            .font(.caption)
                            .foregroundStyle(ACPTheme.softText)
                    }
                    Spacer()
                }

                content
            }
        }
    }
}

struct ACPPanel<Content: View>: View {
    var title: String?
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let title {
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(ACPTheme.softText)
                    .textCase(.uppercase)
            }

            content
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            ZStack {
                ACPTheme.panel
                ACPTheme.panelGradient
            }
        )
        .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 22, style: .continuous)
                .stroke(ACPTheme.line, lineWidth: 1)
        )
        .shadow(color: Color.black.opacity(0.22), radius: 24, x: 0, y: 18)
    }
}

struct ACPField<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.caption2.monospaced().weight(.bold))
                .foregroundStyle(ACPTheme.softText)
                .textCase(.uppercase)
            content
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .background(ACPTheme.ink.opacity(0.68))
                .foregroundStyle(ACPTheme.text)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .stroke(ACPTheme.line, lineWidth: 1)
                )
        }
    }
}

struct ACPSectionTitle: View {
    let title: String
    let subtitle: String

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(ACPTheme.text)
            Text(subtitle)
                .font(.caption)
                .foregroundStyle(ACPTheme.softText)
        }
    }
}

struct ACPConversationBubble<Content: View>: View {
    let role: String
    let icon: String
    let tone: ACPEventTone
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: icon)
                    .foregroundStyle(ACPTheme.color(for: tone))
                Text(role)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(ACPTheme.color(for: tone))
            }

            content
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.ink.opacity(0.62))
        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(ACPTheme.line, lineWidth: 1)
        )
    }
}

struct ACPMetaRow: View {
    let label: String
    let value: String

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(ACPTheme.softText)
                .frame(width: 82, alignment: .leading)
            Text(value.isEmpty ? "—" : value)
                .font(.caption.monospaced())
                .foregroundStyle(ACPTheme.text)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct ACPTaskRow: View {
    let task: ACPTask
    let detail: ACPTaskDetailState
    let insight: ACPTaskInsight
    let isSelected: Bool

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            RoundedRectangle(cornerRadius: 3, style: .continuous)
                .fill(statusColor)
                .frame(width: 4)
                .padding(.vertical, 2)

            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 7) {
                            Text("$")
                                .font(.subheadline.monospaced().weight(.bold))
                                .foregroundStyle(ACPTheme.accent)
                            Text(task.agent)
                                .font(.subheadline.monospaced().weight(.bold))
                                .foregroundStyle(ACPTheme.text)
                        }
                        Text(task.prompt)
                            .font(.footnote)
                            .foregroundStyle(ACPTheme.mutedText)
                            .lineLimit(2)
                    }
                    Spacer()
                    ACPStatusPill(status: task.status)
                }

                Text(insight.headline)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(ACPTheme.text.opacity(0.92))
                    .lineLimit(1)

                Text(insight.summary)
                    .font(.caption)
                    .foregroundStyle(ACPTheme.softText)
                    .lineLimit(2)

                HStack(spacing: 8) {
                    ACPMiniChip(text: shortUpdatedAt, icon: "clock", tint: ACPTheme.softText)
                    ACPMiniChip(text: task.cwd.isEmpty ? "cwd: none" : task.cwd, icon: "folder", tint: ACPTheme.softText)
                    if detail.pendingPermissionCount > 0 {
                        ACPMiniChip(text: "approval", icon: "hand.raised", tint: ACPTheme.warn)
                    } else if detail.isStreaming {
                        ACPMiniChip(text: "live", icon: "dot.radiowaves.left.and.right", tint: ACPTheme.good)
                    }
                    Spacer(minLength: 0)
                }
            }
        }
        .padding(15)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(isSelected ? ACPTheme.accent.opacity(0.13) : ACPTheme.panelElevated.opacity(0.82))
        .clipShape(RoundedRectangle(cornerRadius: 18, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .stroke(isSelected ? ACPTheme.accent.opacity(0.58) : ACPTheme.line, lineWidth: 1)
        )
    }

    private var statusColor: Color {
        task.status.acpStatusColor
    }

    private var shortUpdatedAt: String {
        task.updatedDate?.acpShortDate ?? task.updatedAt
    }
}

struct ACPStatusPill: View {
    let status: String

    var body: some View {
        Text(status.localizedACPStatus)
            .font(.caption.monospaced().weight(.bold))
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .foregroundStyle(Color.black.opacity(0.78))
            .background(status.acpStatusColor)
            .clipShape(Capsule())
    }
}

struct ACPHealthBadge: View {
    let state: ACPHealthState

    var body: some View {
        HStack(spacing: 7) {
            Circle()
                .fill(color)
                .frame(width: 7, height: 7)
                .shadow(color: color.opacity(0.7), radius: 5)
            Text(label)
        }
        .font(.caption.monospaced().weight(.bold))
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .foregroundStyle(color)
        .background(color.opacity(0.14))
        .clipShape(Capsule())
    }

    private var label: String {
        switch state {
        case .idle:
            return "checking…"
        case .online:
            return "online"
        case .error:
            return "offline"
        }
    }

    private var color: Color {
        switch state {
        case .idle:
            return ACPTheme.warn
        case .online:
            return ACPTheme.good
        case .error:
            return ACPTheme.danger
        }
    }
}

struct ACPTerminalBackdrop: View {
    var body: some View {
        ZStack {
            ACPTheme.canvas
            RadialGradient(
                colors: [
                    ACPTheme.accent.opacity(0.20),
                    ACPTheme.accent.opacity(0.05),
                    .clear
                ],
                center: .topTrailing,
                startRadius: 12,
                endRadius: 430
            )
            RadialGradient(
                colors: [
                    ACPTheme.accentSoft.opacity(0.14),
                    .clear
                ],
                center: .bottomLeading,
                startRadius: 10,
                endRadius: 360
            )
            TerminalGrid()
                .opacity(0.26)
        }
    }
}

private struct TerminalGrid: View {
    var body: some View {
        Canvas { context, size in
            let spacing: CGFloat = 22
            var path = Path()

            for x in stride(from: CGFloat.zero, through: size.width, by: spacing) {
                path.move(to: CGPoint(x: x, y: 0))
                path.addLine(to: CGPoint(x: x, y: size.height))
            }

            for y in stride(from: CGFloat.zero, through: size.height, by: spacing) {
                path.move(to: CGPoint(x: 0, y: y))
                path.addLine(to: CGPoint(x: size.width, y: y))
            }

            context.stroke(path, with: .color(ACPTheme.line.opacity(0.58)), lineWidth: 0.7)
        }
    }
}

struct ACPIconTile: View {
    let icon: String
    let tone: ACPEventTone

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .fill(ACPTheme.color(for: tone).opacity(0.15))
            Image(systemName: icon)
                .font(.body.weight(.bold))
                .foregroundStyle(ACPTheme.color(for: tone))
        }
        .frame(width: 42, height: 42)
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(ACPTheme.color(for: tone).opacity(0.22), lineWidth: 1)
        )
    }
}

struct ACPMetricPill: View {
    let label: String
    let value: String
    let tint: Color

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label)
                .font(.caption2.monospaced().weight(.bold))
                .foregroundStyle(ACPTheme.softText)
                .textCase(.uppercase)
            Text(value)
                .font(.callout.monospaced().weight(.bold))
                .foregroundStyle(tint)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(minWidth: 86, alignment: .leading)
        .background(ACPTheme.ink.opacity(0.56))
        .clipShape(RoundedRectangle(cornerRadius: 15, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 15, style: .continuous)
                .stroke(tint.opacity(0.20), lineWidth: 1)
        )
    }
}

struct ACPMiniChip: View {
    let text: String
    let icon: String
    let tint: Color

    var body: some View {
        Label(text, systemImage: icon)
            .font(.caption2.monospaced())
            .foregroundStyle(tint)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .padding(.vertical, 5)
            .background(Color.black.opacity(0.20))
            .clipShape(Capsule())
    }
}

private extension ACPModuleKind {
    var shortTitle: String {
        switch self {
        case .gateway:
            return "Home"
        case .composer:
            return "Ask"
        case .queue:
            return "Runs"
        case .workspace:
            return "Workspace"
        case .context:
            return "Context"
        case .conversation:
            return "Chat"
        case .actionCenter:
            return "Actions"
        case .trace:
            return "Trace"
        }
    }

    var commandName: String {
        switch self {
        case .gateway:
            return "home"
        case .composer:
            return "new task"
        case .queue:
            return "running"
        case .workspace:
            return "details"
        case .context:
            return "ctx"
        case .conversation:
            return "output"
        case .actionCenter:
            return "approve"
        case .trace:
            return "tail -f"
        }
    }
}

private extension String {
    var localizedACPStatus: String {
        switch self {
        case "pending":
            return "待执行"
        case "running":
            return "运行中"
        case "completed":
            return "已完成"
        case "failed":
            return "失败"
        case "cancelled":
            return "已取消"
        default:
            return self
        }
    }

    var acpStatusColor: Color {
        switch self {
        case "pending":
            return ACPTheme.warn
        case "running":
            return ACPTheme.accent
        case "completed":
            return ACPTheme.good
        case "failed", "cancelled":
            return ACPTheme.danger
        default:
            return Color.gray
        }
    }
}

extension Date {
    var acpClock: String {
        let formatter = DateFormatter()
        formatter.dateFormat = "HH:mm:ss.SSS"
        return formatter.string(from: self)
    }

    var acpShortDate: String {
        let formatter = DateFormatter()
        formatter.dateFormat = "MM-dd HH:mm"
        return formatter.string(from: self)
    }
}
